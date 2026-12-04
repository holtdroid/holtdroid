package emulator

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strconv"

	"github.com/containerd/nri/pkg/api"
	"github.com/containerd/nri/pkg/stub"

	"github.com/holtdroid/holtdroid/session"
)

// annotationDevices asks the session-devices NRI plugin for the Android
// container's devices; only unprivileged session Pods carry it.
const annotationDevices = "holtdroid/devices"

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
}

func DefaultDevicesConfig() DevicesConfig {
	return DevicesConfig{Namespace: "holtdroid", GPU: "/dev/dri/renderD128", Loops: 512, Socket: "/var/run/nri/nri.sock"}
}

type devicePlugin struct {
	namespace string
	devices   []*api.LinuxDevice
	rules     []*api.LinuxDeviceCgroup
	seccomp   *api.LinuxSeccomp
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
	p := &devicePlugin{namespace: cfg.Namespace, seccomp: sp}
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

// RunDevicePlugin serves the session-devices NRI plugin until the runtime
// closes the connection.
func RunDevicePlugin(ctx context.Context, cfg DevicesConfig) error {
	f, err := os.Open("/proc/devices")
	if err != nil {
		return err
	}
	p, err := newDevicePlugin(cfg, f, session.StatCharDevice)
	_ = f.Close()
	if err != nil {
		return err
	}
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
