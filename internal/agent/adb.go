package agent

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// Device is what the agent needs from a booted Android device.
type Device interface {
	Shell(ctx context.Context, cmd string) (string, error)
	Install(ctx context.Context, apk string) error
	InstallABI(ctx context.Context, apk, abi string) error
	Forward(ctx context.Context, socket string) (int, error)
	RemoveForward(ctx context.Context, port int) error
	Reverse(ctx context.Context, port, local int) error
	RemoveReverse(ctx context.Context, port int) error
	Screencap(ctx context.Context) ([]byte, error)
	ScrcpyDevice
}

// ADB drives one device through the adb CLI.
type ADB struct {
	Bin    string
	Serial string
}

func (a ADB) run(ctx context.Context, args ...string) (string, error) {
	out, err := exec.CommandContext(ctx, a.Bin, append([]string{"-s", a.Serial}, args...)...).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("adb %s: %w: %s", strings.Join(args, " "), err, bytes.TrimSpace(out))
	}
	return string(out), nil
}

func (a ADB) Shell(ctx context.Context, cmd string) (string, error) {
	return a.run(ctx, "shell", cmd)
}

func (a ADB) Screencap(ctx context.Context) ([]byte, error) {
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, a.Bin, "-s", a.Serial, "exec-out", "screencap", "-p")
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("adb screencap: %w: %s", err, bytes.TrimSpace(stderr.Bytes()))
	}
	return out, nil
}

// ExecOut runs cmd on the device with its raw stdout copied to w.
func (a ADB) ExecOut(ctx context.Context, cmd string, w io.Writer) error {
	var stderr bytes.Buffer
	c := exec.CommandContext(ctx, a.Bin, "-s", a.Serial, "exec-out", cmd)
	c.Stdout, c.Stderr = w, &stderr
	c.WaitDelay = 5 * time.Second
	if err := c.Run(); err != nil {
		return fmt.Errorf("adb exec-out: %w: %s", err, bytes.TrimSpace(stderr.Bytes()))
	}
	return nil
}

func (a ADB) Install(ctx context.Context, apk string) error {
	_, err := a.run(ctx, "install", "-r", "-d", "-g", apk)
	return err
}

// InstallABI forces the APK's ABI: Android 15 and later refuse a multiArch
// APK without libraries for every bitness of the device otherwise.
func (a ADB) InstallABI(ctx context.Context, apk, abi string) error {
	if abi == "" {
		return a.Install(ctx, apk)
	}
	_, err := a.run(ctx, "install", "-r", "-d", "-g", "--abi", abi, apk)
	return err
}

func (a ADB) Push(ctx context.Context, local, remote string) error {
	_, err := a.run(ctx, "push", local, remote)
	return err
}

func (a ADB) Forward(ctx context.Context, socket string) (int, error) {
	return a.ForwardTo(ctx, "localabstract:"+socket)
}

// Run runs a long-lived shell command until it exits or ctx ends; closing
// the adb connection hangs the remote process up.
func (a ADB) Run(ctx context.Context, cmd string) error {
	var out bytes.Buffer
	c := exec.CommandContext(ctx, a.Bin, "-s", a.Serial, "shell", cmd)
	c.Stdout, c.Stderr = &out, &out
	c.WaitDelay = 5 * time.Second
	if err := c.Run(); err != nil && ctx.Err() == nil {
		return fmt.Errorf("%w: %s", err, bytes.TrimSpace(out.Bytes()))
	}
	return nil
}

func (a ADB) ForwardTo(ctx context.Context, remote string) (int, error) {
	out, err := a.run(ctx, "forward", "tcp:0", remote)
	if err != nil {
		return 0, err
	}
	port, err := strconv.Atoi(strings.TrimSpace(out))
	if err != nil {
		return 0, fmt.Errorf("adb forward: unexpected output %q", out)
	}
	return port, nil
}

func (a ADB) RemoveForward(ctx context.Context, port int) error {
	_, err := a.run(ctx, "forward", "--remove", "tcp:"+strconv.Itoa(port))
	return err
}

// Reverse makes the device's localhost:port reach local on this host.
func (a ADB) Reverse(ctx context.Context, port, local int) error {
	_, err := a.run(ctx, "reverse", "tcp:"+strconv.Itoa(port), "tcp:"+strconv.Itoa(local))
	return err
}

func (a ADB) RemoveReverse(ctx context.Context, port int) error {
	_, err := a.run(ctx, "reverse", "--remove", "tcp:"+strconv.Itoa(port))
	return err
}

// Connect asks the adb server to connect to a device on the network
// (Serial is host:port); devices on USB need nothing.
func (a ADB) Connect(ctx context.Context) error {
	if !a.network() {
		return nil
	}
	out, err := exec.CommandContext(ctx, a.Bin, "connect", a.Serial).CombinedOutput()
	if err != nil {
		return fmt.Errorf("adb connect %s: %w: %s", a.Serial, err, bytes.TrimSpace(out))
	}
	if !bytes.Contains(out, []byte("connected to")) {
		return fmt.Errorf("adb connect %s: %s", a.Serial, bytes.TrimSpace(out))
	}
	return nil
}

func (a ADB) network() bool {
	_, port, err := net.SplitHostPort(a.Serial)
	return err == nil && port != ""
}

// waitDevice waits for the device to show up; a network device is
// connected again first, since adbd drops the connection when it restarts.
func (a ADB) waitDevice(ctx context.Context) error {
	if a.network() {
		if err := a.Connect(ctx); err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		_, err := a.run(ctx, "wait-for-device")
		return err
	}
	_, err := a.run(ctx, "wait-for-device")
	return err
}

// bootCompleted waits on the device for sys.boot_completed, up to 30 s per
// adb shell.
const bootCompleted = `for i in $(seq 300); do [ "$(getprop sys.boot_completed)" = 1 ] && echo 1 && exit; sleep 0.1; done`

// WaitBoot blocks until the device reports sys.boot_completed. Each wait runs
// as one adb shell; when it fails or runs out, the device is looked up (and
// a network device connected) again.
func (a ADB) WaitBoot(ctx context.Context) error {
	for {
		err := a.waitDevice(ctx)
		if err == nil {
			var out string
			out, err = a.shellFor(ctx, 40*time.Second, bootCompleted)
			if err == nil && strings.TrimSpace(out) == "1" {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return errors.Join(ctx.Err(), err)
		case <-time.After(time.Second):
		}
	}
}

func (a ADB) shellFor(ctx context.Context, timeout time.Duration, cmd string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	c := exec.CommandContext(ctx, a.Bin, "-s", a.Serial, "shell", cmd)
	c.WaitDelay = time.Second
	out, err := c.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("adb shell: %w: %s", err, bytes.TrimSpace(out))
	}
	return string(out), nil
}

// Root restarts adbd as root and waits until it is back, unless it already
// runs as root.
func (a ADB) Root(ctx context.Context) error {
	if out, err := a.Shell(ctx, "id -u"); err == nil && strings.TrimSpace(out) == "0" {
		return nil
	}
	if _, err := a.run(ctx, "root"); err != nil {
		return err
	}
	for {
		_ = a.waitDevice(ctx)
		out, err := a.Shell(ctx, "id -u")
		if err == nil && strings.TrimSpace(out) == "0" {
			return nil
		}
		select {
		case <-ctx.Done():
			return errors.Join(ctx.Err(), err)
		case <-time.After(time.Second):
		}
	}
}

// State is the device's adb state: device, offline, unauthorized, …
func (a ADB) State(ctx context.Context) (string, error) {
	out, err := a.run(ctx, "get-state")
	return strings.TrimSpace(out), err
}

// RemoveAll drops every forward and reverse of this device.
func (a ADB) RemoveAll(ctx context.Context) error {
	_, ferr := a.run(ctx, "forward", "--remove-all")
	_, rerr := a.run(ctx, "reverse", "--remove-all")
	return errors.Join(ferr, rerr)
}
