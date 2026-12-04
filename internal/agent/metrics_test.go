package agent

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/holtdroid/holtdroid/contract"
)

func deviceOutput(cpu, idle, rx, tx, appTicks, frames, janky int) string {
	return fmt.Sprintf(`#stat
cpu  %d 0 0 %d 0 0 0 0 0 0
#cores
4
#mem
MemTotal:        4000000 kB
MemAvailable:    1000000 kB
#df
/dev/block/dm-5 6000000 2500000 3500000 42%% /data
#net
Inter-|   Receive                                                |  Transmit
 face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed
    lo: 999999 1 0 0 0 0 0 0 999999 1 0 0 0 0 0 0
 wlan0: %d 10 0 0 0 0 0 0 %d 10 0 0 0 0 0 0
#procs
4242 com.example.app 200000 4242 (example app) S 1 0 0 0 -1 0 0 0 0 0 %d 0 0 0
4300 com.google.android.webview:sandboxed_process0:org.chromium.content.app.SandboxedProcessService0:0 100000 4300 (ocessService0:0) S 1 0 0 0 -1 0 0 0 0 0 0 0 0 0
#gfx
** Graphics info for pid 4242 [com.example.app] **
Total frames rendered: %d
Janky frames: %d (1.00%%)
Janky frames (legacy): 3 (0.10%%)
#thermal
Cached temperatures:
	Temperature{mValue=30.0, mType=0, mName=cpu0, mStatus=0}
Current temperatures from HAL:
	Temperature{mValue=50.25, mType=0, mName=cpu0, mStatus=0}
	Temperature{mValue=NaN, mType=3, mName=skin, mStatus=0}
	Temperature{mValue=35.0, mType=2, mName=battery, mStatus=0}
	Temperature{mValue=5.0, mType=8, mName=bcl, mStatus=0}
`, cpu, idle, rx, tx, appTicks, frames, janky)
}

func TestMetricsDiff(t *testing.T) {
	at := time.Unix(1_760_000_000, 0)
	prev := parseDeviceSample(deviceOutput(1000, 3000, 1000, 500, 100, 1000, 10))
	prev.at = at
	cur := parseDeviceSample(deviceOutput(1300, 3500, 5000, 1500, 180, 1120, 16))
	cur.at = at.Add(2 * time.Second)

	m := diff(prev, cur)
	if got := m.Device; got.CPU != 37.5 || got.Cores != 4 || got.MemoryUsed != 3_000_000<<10 || got.MemoryTotal != 4_000_000<<10 ||
		got.StorageUsed != 2_500_000<<10 || got.StorageTotal != 6_000_000<<10 || got.RxRate != 2000 || got.TxRate != 500 {
		t.Errorf("device = %+v", got)
	}
	if m.App == nil {
		t.Fatal("no app load")
	}
	if len(m.App.Processes) != 2 || m.App.Processes[0] != (contract.ProcessLoad{PID: 4242, Name: "com.example.app", CPU: 10, Memory: 200000 << 10}) ||
		m.App.Processes[1].Memory != 100000<<10 || m.App.Processes[1].CPU != 0 {
		t.Errorf("processes = %+v", m.App.Processes)
	}
	if m.App.FPS != 60 || m.App.Jank != 5 {
		t.Errorf("fps %v jank %v", m.App.FPS, m.App.Jank)
	}
	if m.Host != nil {
		t.Errorf("host without a cgroup = %+v", m.Host)
	}
	want := []contract.Temperature{
		{Source: contract.TemperatureDevice, Type: "cpu", Name: "cpu0", Celsius: 50.3},
		{Source: contract.TemperatureDevice, Type: "battery", Name: "battery", Celsius: 35},
	}
	if fmt.Sprint(m.Thermal) != fmt.Sprint(want) {
		t.Errorf("thermal = %+v", m.Thermal)
	}

	prev.host = &hostSample{usage: 1_000_000, throttled: 0, limit: 2, working: 3 << 30, memMax: 7 << 30}
	cur.host = &hostSample{usage: 4_000_000, throttled: 500_000, limit: 2, working: 3 << 30, memMax: 7 << 30, swap: 1 << 30, swapMax: 2 << 30}
	m = diff(prev, cur)
	if m.Host == nil || *m.Host != (contract.HostLoad{CPU: 1.5, CPULimit: 2, Throttled: 25, MemoryUsed: 3 << 30, MemoryLimit: 7 << 30, SwapUsed: 1 << 30, SwapLimit: 2 << 30}) {
		t.Errorf("host = %+v", m.Host)
	}
	if got := m.Device; got.CPU != 75 || got.Cores != 2 || got.MemoryUsed != 3<<30 || got.MemoryTotal != 7<<30 ||
		got.StorageTotal != 6_000_000<<10 || got.RxRate != 2000 {
		t.Errorf("device in a pod = %+v", got)
	}
	if p := m.App.Processes[0]; p.CPU != 20 {
		t.Errorf("app cpu in a pod = %v, want 20", p.CPU)
	}
}

func TestMetricsRedroidData(t *testing.T) {
	s := parseDeviceSample("#du\n278320\t/data\n" + deviceOutput(0, 0, 0, 0, 0, 0, 0))
	if s.dataUsed != 278320<<10 || s.dataTotal != 6_000_000<<10 {
		t.Errorf("data %d of %d", s.dataUsed, s.dataTotal)
	}
}

func TestMetricsRestartedApp(t *testing.T) {
	prev := parseDeviceSample(deviceOutput(1000, 3000, 9000, 9000, 500, 5000, 50))
	cur := parseDeviceSample(deviceOutput(1300, 3500, 100, 100, 20, 30, 1))
	cur.at = prev.at.Add(time.Second)
	m := diff(prev, cur)
	if m.App.FPS != 0 || m.App.Processes[0].CPU != 0 || m.Device.RxRate != 0 {
		t.Errorf("counters that went back produced %+v %+v", m.App, m.Device)
	}

	empty := parseDeviceSample("#procs\n#gfx\n#thermal\n")
	if m := diff(empty, empty); m.App != nil || m.Thermal == nil {
		t.Errorf("no app: %+v", m)
	}
}

func TestReadHost(t *testing.T) {
	tests := []struct {
		name string
		fs   fstest.MapFS
		want *hostSample
	}{
		{"no cgroup", fstest.MapFS{}, nil},
		{"limits", fstest.MapFS{
			"kubepods.slice/kubepods-burstable.slice/kubepods-burstable-pod0a_1b.slice/cpu.stat":            {Data: []byte("usage_usec 1500\nnr_throttled 2\nthrottled_usec 300\n")},
			"kubepods.slice/kubepods-burstable.slice/kubepods-burstable-pod0a_1b.slice/cpu.max":             {Data: []byte("400000 100000\n")},
			"kubepods.slice/kubepods-burstable.slice/kubepods-burstable-pod0a_1b.slice/memory.current":      {Data: []byte("5000\n")},
			"kubepods.slice/kubepods-burstable.slice/kubepods-burstable-pod0a_1b.slice/memory.stat":         {Data: []byte("anon 3000\ninactive_file 1000\n")},
			"kubepods.slice/kubepods-burstable.slice/kubepods-burstable-pod0a_1b.slice/memory.max":          {Data: []byte("7000\n")},
			"kubepods.slice/kubepods-burstable.slice/kubepods-burstable-pod0a_1b.slice/memory.swap.current": {Data: []byte("100\n")},
			"kubepods.slice/kubepods-burstable.slice/kubepods-burstable-pod0a_1b.slice/memory.swap.max":     {Data: []byte("4000\n")},
		}, &hostSample{dir: "kubepods.slice/kubepods-burstable.slice/kubepods-burstable-pod0a_1b.slice", usage: 1500, throttled: 300, limit: 4, working: 4000, memMax: 7000, swap: 100, swapMax: 4000}},
		{"cgroupfs driver", fstest.MapFS{
			"cpu.stat":                                   {Data: []byte("usage_usec 999999\n")},
			"kubepods/burstable/pod0a-1b/cpu.stat":       {Data: []byte("usage_usec 1500\nthrottled_usec 0\n")},
			"kubepods/burstable/pod0a-1b/cpu.max":        {Data: []byte("200000 100000\n")},
			"kubepods/burstable/pod0a-1b/memory.current": {Data: []byte("5000\n")},
			"kubepods/burstable/pod0a-1b/memory.max":     {Data: []byte("7000\n")},
		}, &hostSample{dir: "kubepods/burstable/pod0a-1b", usage: 1500, limit: 2, working: 5000, memMax: 7000}},
		{"android container", fstest.MapFS{
			"kubepods/burstable/pod0a-1b/memory.current":         {Data: []byte("9000\n")},
			"kubepods/burstable/pod0a-1b/memory.max":             {Data: []byte("max\n")},
			"kubepods/burstable/pod0a-1b/pause/memory.current":   {Data: []byte("10\n")},
			"kubepods/burstable/pod0a-1b/agent/memory.current":   {Data: []byte("2000\n")},
			"kubepods/burstable/pod0a-1b/agent/cpu.stat":         {Data: []byte("usage_usec 100\n")},
			"kubepods/burstable/pod0a-1b/android/cpu.stat":       {Data: []byte("usage_usec 1400\n")},
			"kubepods/burstable/pod0a-1b/android/cpu.max":        {Data: []byte("max 100000\n")},
			"kubepods/burstable/pod0a-1b/android/memory.current": {Data: []byte("6000\n")},
			"kubepods/burstable/pod0a-1b/android/memory.stat":    {Data: []byte("inactive_file 1000\n")},
			"kubepods/burstable/pod0a-1b/android/memory.max":     {Data: []byte("8000\n")},
		}, &hostSample{dir: "kubepods/burstable/pod0a-1b/android", usage: 1400, limit: -1, working: 5000, memMax: 8000}},
		{"unlimited", fstest.MapFS{
			"kubepods.slice/pod0a_1b.slice/cpu.stat":       {Data: []byte("usage_usec 1500\n")},
			"kubepods.slice/pod0a_1b.slice/cpu.max":        {Data: []byte("max 100000\n")},
			"kubepods.slice/pod0a_1b.slice/memory.current": {Data: []byte("5000\n")},
			"kubepods.slice/pod0a_1b.slice/memory.max":     {Data: []byte("max\n")},
		}, &hostSample{dir: "kubepods.slice/pod0a_1b.slice", usage: 1500, limit: -1, working: 5000, memMax: 32000 << 10}},
	}
	host := fstest.MapFS{"proc/meminfo": {Data: []byte("MemTotal:       32000 kB\nMemFree: 1 kB\nSwapTotal: 8 kB\n")}}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := readHost(tt.fs, containerCgroup(tt.fs, podCgroup(tt.fs, "0a-1b")), host)
			if got != nil && tt.want != nil && tt.want.limit == -1 {
				tt.want.limit = got.limit
				if got.limit < 1 {
					t.Errorf("limit without cpu.max = %v", got.limit)
				}
			}
			if fmt.Sprint(got) != fmt.Sprint(tt.want) {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
	t.Run("docker container", func(t *testing.T) {
		const cid = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
		tree := fstest.MapFS{
			"system.slice/docker-" + cid + ".scope/cpu.stat":       {Data: []byte("usage_usec 2500\nthrottled_usec 50\n")},
			"system.slice/docker-" + cid + ".scope/cpu.max":        {Data: []byte("200000 100000\n")},
			"system.slice/docker-" + cid + ".scope/memory.current": {Data: []byte("6000\n")},
			"system.slice/docker-" + cid + ".scope/memory.stat":    {Data: []byte("inactive_file 500\n")},
			"system.slice/docker-" + cid + ".scope/memory.max":     {Data: []byte("9000\n")},
		}
		m := NewMetrics(nil, "com.example.app", host, tree, "", cid, 0, slog.New(slog.NewTextHandler(io.Discard, nil)))
		got := readHost(tree, m.targetCgroup(), host)
		want := &hostSample{dir: "system.slice/docker-" + cid + ".scope", usage: 2500, throttled: 50, limit: 2, working: 5500, memMax: 9000}
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("got %+v, want %+v", got, want)
		}
	})
}

func TestReadSwap(t *testing.T) {
	withSwap := fstest.MapFS{"proc/meminfo": {Data: []byte("MemTotal: 32000 kB\nSwapTotal: 8 kB\n")}}
	noSwap := fstest.MapFS{"proc/meminfo": {Data: []byte("MemTotal: 32000 kB\nSwapTotal: 0 kB\n")}}
	tests := []struct {
		name              string
		cg, host          fstest.MapFS
		wantUsed, wantMax int64
	}{
		{"limit", fstest.MapFS{"c/memory.swap.current": {Data: []byte("1024\n")}, "c/memory.swap.max": {Data: []byte("4096\n")}}, withSwap, 1024, 4096},
		{"limit above the node's swap", fstest.MapFS{"c/memory.swap.current": {Data: []byte("0\n")}, "c/memory.swap.max": {Data: []byte("1000000\n")}}, withSwap, 0, 8 << 10},
		{"max", fstest.MapFS{"c/memory.swap.current": {Data: []byte("2048\n")}, "c/memory.swap.max": {Data: []byte("max\n")}}, withSwap, 2048, 8 << 10},
		{"max without node swap", fstest.MapFS{"c/memory.swap.current": {Data: []byte("0\n")}, "c/memory.swap.max": {Data: []byte("max\n")}}, noSwap, 0, 0},
		{"max without meminfo", fstest.MapFS{"c/memory.swap.max": {Data: []byte("max\n")}}, fstest.MapFS{}, 0, 0},
		{"no swap allowed", fstest.MapFS{"c/memory.swap.current": {Data: []byte("0\n")}, "c/memory.swap.max": {Data: []byte("0\n")}}, withSwap, 0, 0},
		{"no swap accounting", fstest.MapFS{}, withSwap, 0, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			used, limit := readSwap(tt.cg, "c/", tt.host)
			if used != tt.wantUsed || limit != tt.wantMax {
				t.Errorf("got %d of %d, want %d of %d", used, limit, tt.wantUsed, tt.wantMax)
			}
		})
	}
}

type countingDevice struct {
	fakeDevice
	mu    sync.Mutex
	calls int
}

func (d *countingDevice) Shell(context.Context, string) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.calls++
	return deviceOutput(1000*d.calls, 3000*d.calls, 0, 0, 10*d.calls, 0, 0), nil
}

func (d *countingDevice) count() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.calls
}

func TestMetricsSampleOnlyWhileWatched(t *testing.T) {
	dev := &countingDevice{}
	m := NewMetrics(dev, "com.example.app", fstest.MapFS{}, fstest.MapFS{}, "", "", 0, slog.New(slog.NewTextHandler(io.Discard, nil)))
	m.interval = 10 * time.Millisecond

	ctx, cancel := context.WithCancel(t.Context())
	got := make(chan contract.Metrics, 1)
	done := make(chan error, 1)
	go func() {
		done <- m.Watch(ctx, func(s contract.Metrics) error {
			select {
			case got <- s:
			default:
			}
			return nil
		})
	}()
	select {
	case s := <-got:
		if s.Device.CPU != 25 || s.Host != nil {
			t.Errorf("sample = %+v", s)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no sample")
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	stopped := dev.count()
	time.Sleep(50 * time.Millisecond)
	if dev.count() != stopped {
		t.Errorf("still sampling after the last watcher left: %d → %d", stopped, dev.count())
	}
}
