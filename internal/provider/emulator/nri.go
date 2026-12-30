package emulator

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strconv"
	"time"

	"github.com/containerd/nri/pkg/api"
	"github.com/containerd/nri/pkg/stub"

	"github.com/holtdroid/holtdroid/session"
)

// annotationDevices asks the session-devices NRI plugin for the Android
// container's devices; only unprivileged session Pods carry it.
const annotationDevices = "holtdroid/devices"

const readyBeat = 3 * time.Second

// DevicesConfig configures the session-devices NRI plugin.
type DevicesConfig struct {
	// Namespace is where session Pods run; Pods elsewhere get nothing.
	Namespace string
	// GPU is the node's DRI render node, the same as redroid.gpu.
	GPU string
	// Loops is how many /dev/loopN nodes Android sees: APEX activation takes
	// about 36 per session, numbered across the node.
	Loops int
	// Socket is the runtime's NRI socket.
	Socket string
	// ReadyFile is touched every readyBeat while the plugin serves the
	// runtime: elastic session Pods wait for a fresh one. Empty: none.
	ReadyFile string
}

func DefaultDevicesConfig() DevicesConfig {
	return DevicesConfig{Namespace: "holtdroid", GPU: "/dev/dri/renderD128", Loops: 512, Socket: "/var/run/nri/nri.sock"}
}

type devicePlugin struct {
	namespace string
	devices   []*api.LinuxDevice
	rules     []*api.LinuxDeviceCgroup
	seccomp   *api.LinuxSeccomp
	readyFile string
}

func newDevicePlugin(cfg DevicesConfig, procDevices io.Reader, stat func(string) (int64, int64, error)) (*devicePlugin, error) {
	binder, err := session.CharMajor(procDevices, "binder")
	if err != nil {
		return nil, err
	}
	ociSeccomp, err := session.AndroidSeccomp()
	if err != nil {
		return nil, fmt.Errorf("seccomp: %w", err)
	}
	var sp *api.LinuxSeccomp
	if ociSeccomp != nil {
		sp = api.FromOCILinuxSeccomp(ociSeccomp)
	}
	p := &devicePlugin{namespace: cfg.Namespace, seccomp: sp, readyFile: cfg.ReadyFile}
	add := func(path, typ string, major, minor int64) {
		p.devices = append(p.devices, &api.LinuxDevice{
			Path: path, Type: typ, Major: major, Minor: minor,
			FileMode: &api.OptionalFileMode{Value: 0o666}, Uid: &api.OptionalUInt32{}, Gid: &api.OptionalUInt32{},
		})
		p.rules = append(p.rules, deviceRule(typ, major, minor))
	}
	add("/dev/kmsg", "c", 1, 3)
	add("/dev/fuse", "c", 10, 229)
	add("/dev/net/tun", "c", 10, 200)
	add("/dev/loop-control", "c", 10, 237)
	if cfg.GPU != "" {
		major, minor, err := stat(cfg.GPU)
		if err != nil {
			return nil, fmt.Errorf("gpu %s: %w", cfg.GPU, err)
		}
		add(cfg.GPU, "c", major, minor)
	}
	if major, minor, err := stat(session.DMAHeap); err == nil {
		add(session.DMAHeap, "c", major, minor)
	}
	for i := range cfg.Loops {
		p.devices = append(p.devices, &api.LinuxDevice{
			Path: "/dev/loop" + strconv.Itoa(i), Type: "b", Major: 7, Minor: int64(i),
			FileMode: &api.OptionalFileMode{Value: 0o660}, Uid: &api.OptionalUInt32{}, Gid: &api.OptionalUInt32{},
		})
	}
	p.rules = append(p.rules, deviceRule("b", 7, -1), deviceRule("c", binder, -1))
	return p, nil
}

func deviceRule(typ string, major, minor int64) *api.LinuxDeviceCgroup {
	r := &api.LinuxDeviceCgroup{Allow: true, Type: typ, Major: &api.OptionalInt64{Value: major}, Access: "rwm"}
	if minor >= 0 {
		r.Minor = &api.OptionalInt64{Value: minor}
	}
	return r
}

func (p *devicePlugin) CreateContainer(_ context.Context, pod *api.PodSandbox, ctr *api.Container) (*api.ContainerAdjustment, []*api.ContainerUpdate, error) {
	if pod.Namespace != p.namespace || ctr.Name != containerAndroid || pod.Annotations[annotationDevices] == "" ||
		pod.Labels["app.kubernetes.io/managed-by"] != podSelector["app.kubernetes.io/managed-by"] {
		return nil, nil, nil
	}
	adj := &api.ContainerAdjustment{}
	for _, d := range p.devices {
		adj.AddDevice(d)
	}
	adj.Linux.Resources = &api.LinuxResources{Devices: p.rules}
	if p.seccomp != nil {
		adj.SetLinuxSeccompPolicy(p.seccomp)
	}
	slog.Info("devices added", "pod", pod.Name)
	return adj, nil, nil
}

// Synchronize is the runtime's first call once the plugin is registered.
func (p *devicePlugin) Synchronize(context.Context, []*api.PodSandbox, []*api.Container) ([]*api.ContainerUpdate, error) {
	if p.readyFile == "" {
		return nil, nil
	}
	return nil, os.WriteFile(p.readyFile, nil, 0o644)
}

func (p *devicePlugin) unready() error {
	if p.readyFile == "" {
		return nil
	}
	if err := os.Remove(p.readyFile); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// keepReady ages out the ready file of a plugin that was killed: it only
// touches a file that Synchronize wrote.
func (p *devicePlugin) keepReady(ctx context.Context) {
	if p.readyFile == "" {
		return
	}
	tick := time.NewTicker(readyBeat)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			if err := os.Chtimes(p.readyFile, now, now); err != nil && !errors.Is(err, os.ErrNotExist) {
				slog.Warn("touch the ready file", "error", err)
			}
		}
	}
}

// RunDevicePlugin serves the session-devices NRI plugin until the runtime
// closes the connection.
func RunDevicePlugin(ctx context.Context, cfg DevicesConfig) error {
	if err := (&devicePlugin{readyFile: cfg.ReadyFile}).unready(); err != nil {
		return err
	}
	f, err := os.Open("/proc/devices")
	if err != nil {
		return err
	}
	p, err := newDevicePlugin(cfg, f, session.StatCharDevice)
	_ = f.Close()
	if err != nil {
		return err
	}
	defer func() { _ = p.unready() }()
	beat, stop := context.WithCancel(ctx)
	defer stop()
	go p.keepReady(beat)
	s, err := stub.New(p, stub.WithPluginName("holtdroid-session-devices"), stub.WithPluginIdx("10"), stub.WithSocketPath(cfg.Socket))
	if err != nil {
		return err
	}
	err = s.Run(ctx)
	switch {
	case ctx.Err() != nil:
		return nil //nolint:nilerr // stopping is not a failure
	case err != nil:
		return err
	default:
		return errors.New("the runtime closed the NRI connection")
	}
}
