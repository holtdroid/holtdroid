package docker_test

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"
	"github.com/klauspost/compress/zstd"

	"github.com/holtdroid/holtdroid/contract"
	"github.com/holtdroid/holtdroid/provider/docker"
	"github.com/holtdroid/holtdroid/session"
)

func TestDockerDevicesRoundTrip(t *testing.T) {
	fd := newFakeDocker()
	agentState := contract.StateBooting
	agentHC := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		rec := httptest.NewRecorder()
		_ = json.NewEncoder(rec).Encode(contract.StatusEvent{State: agentState})
		return rec.Result(), nil
	})}
	stateFile := filepath.Join(t.TempDir(), "state.json")
	client := func(p *docker.Provider) *contract.ProviderClient {
		mux := http.NewServeMux()
		contract.RegisterProvider(humago.New(mux, huma.DefaultConfig("docker", "v1")), p)
		srv := httptest.NewServer(mux)
		t.Cleanup(srv.Close)
		return contract.NewProviderClient(srv.URL, nil)
	}
	mutate := func(c *docker.Config) {
		c.StateFile = stateFile
		c.Resources.Limits = map[string]string{"memory": "3Gi", "swap": "1Gi"}
	}
	c := client(newTestProvider(t, fd, mutate, docker.WithHTTPClient(agentHC)))
	ctx := t.Context()
	volume := func() map[string]string {
		fd.mu.Lock()
		defer fd.mu.Unlock()
		return fd.volumes["holtdroid-device-pixel"]
	}

	caps, err := c.Capabilities(ctx)
	if err != nil || !caps.Devices || caps.ContractVersion != contract.Version {
		t.Fatalf("capabilities = %+v, %v", caps, err)
	}

	spec := contract.DeviceSpec{
		Name: "Phone", Owner: "owner", Mode: contract.DeviceOnDemand, Quota: "8Gi",
		Resources: &contract.DeviceResources{Memory: "2Gi", CPU: "2"},
	}
	d, err := c.PutDevice(ctx, "pixel", spec)
	if err != nil || d.State != contract.DeviceStopped || d.Name != "Phone" || d.Snapshots == nil || volume() == nil {
		t.Fatalf("put = %+v, %v", d, err)
	}

	d, err = c.StartDevice(ctx, "pixel")
	if err != nil || d.State != contract.DeviceStarting || d.RunID == "" || d.Run == nil || d.Run.Package != "" {
		t.Fatalf("start = %+v, %v", d, err)
	}
	firstRun := d.RunID
	android, agent := fd.byRole(session.ContainerAndroid), fd.byRole(session.ContainerAgent)
	hc := android.spec.HostConfig
	if len(hc.Mounts) != 1 || hc.Mounts[0].Source != "holtdroid-device-pixel" || hc.Memory != 2<<30 || hc.MemorySwap != 3<<30 || hc.NanoCPUs != 2e9 {
		t.Fatalf("android host config = %+v", hc)
	}
	if ah := agent.spec.HostConfig; ah.MemorySwap != ah.Memory {
		t.Fatalf("agent swap %d, memory %d", ah.MemorySwap, ah.Memory)
	}
	if android.spec.Labels["holtdroid.device"] != "pixel" || agent.spec.Labels["holtdroid.device"] != "pixel" {
		t.Fatalf("labels = %v / %v", android.spec.Labels, agent.spec.Labels)
	}
	for _, env := range []string{"HOLTDROID_PACKAGE=", "HOLTDROID_ARTIFACTURL=", "HOLTDROID_DATALIMIT=8589934592"} {
		if !slices.Contains(agent.spec.Env, env) {
			t.Fatalf("agent env %v misses %s", agent.spec.Env, env)
		}
	}

	agentState = contract.StateReady
	if d, err = c.StartDevice(ctx, "pixel"); err != nil || d.State != contract.DeviceRunning || d.RunID != firstRun {
		t.Fatalf("second start = %+v, %v", d, err)
	}
	if s, err := c.Get(ctx, firstRun); err != nil || s.State != contract.StateReady {
		t.Fatalf("run as a session = %+v, %v", s, err)
	}

	if d, err = c.StopDevice(ctx, "pixel"); err != nil || d.State != contract.DeviceStopped || d.RunID != "" {
		t.Fatalf("stop = %+v, %v", d, err)
	}
	if fd.byRole(session.ContainerAndroid) != nil || volume() == nil {
		t.Fatal("stop must remove the containers and keep the data volume")
	}

	spec.Name = "Renamed"
	if _, err := c.PutDevice(ctx, "pixel", spec); err != nil {
		t.Fatal(err)
	}
	c = client(newTestProvider(t, fd, mutate, docker.WithHTTPClient(agentHC)))
	list, err := c.ListDevices(ctx)
	if err != nil || len(list) != 1 || list[0].Name != "Renamed" || list[0].State != contract.DeviceStopped {
		t.Fatalf("list after restart = %+v, %v", list, err)
	}

	d, err = c.StartDevice(ctx, "pixel")
	if err != nil || d.RunID == "" || d.RunID == firstRun {
		t.Fatalf("restart = %+v, %v", d, err)
	}
	if err := c.Delete(ctx, d.RunID); err != nil {
		t.Fatal(err)
	}
	if d, err = c.GetDevice(ctx, "pixel"); err != nil || d.State != contract.DeviceStopped || volume() == nil {
		t.Fatalf("after deleting the run = %+v, %v", d, err)
	}

	data := func(vol string, set ...string) string {
		fd.mu.Lock()
		defer fd.mu.Unlock()
		if len(set) > 0 {
			fd.volumeData[vol] = set[0]
		}
		return fd.volumeData[vol]
	}
	data("holtdroid-device-pixel", "v1")
	snap, err := c.CreateSnapshot(ctx, "pixel", contract.CreateSnapshot{Label: "before update"})
	if err != nil || snap.ID == "" || snap.Label != "before update" || snap.CreatedAt.IsZero() {
		t.Fatalf("snapshot = %+v, %v", snap, err)
	}
	snapVol := "holtdroid-snapshot-pixel-" + snap.ID
	helper := fd.byRole("snapshot-helper")
	fd.mu.Lock()
	labels := fd.volumes[snapVol]
	fd.mu.Unlock()
	if labels["holtdroid.snapshot-of"] != "pixel" || labels["holtdroid.device"] != "" || data(snapVol) != "v1" || helper != nil {
		t.Fatalf("snapshot volume labels %v, data %q, helper left %v", labels, data(snapVol), helper != nil)
	}
	if list, err := c.ListDevices(ctx); err != nil || len(list) != 1 || len(list[0].Snapshots) != 1 || list[0].Snapshots[0] != snap {
		t.Fatalf("list with a snapshot = %+v, %v", list, err)
	}

	data("holtdroid-device-pixel", "v2")
	d, err = c.RestoreSnapshot(ctx, "pixel", snap.ID)
	if err != nil || d.State != contract.DeviceStopped || len(d.Snapshots) != 1 || data("holtdroid-device-pixel") != "v1" {
		t.Fatalf("restore = %+v, %v, data %q", d, err, data("holtdroid-device-pixel"))
	}
	if _, err := c.RestoreSnapshot(ctx, "pixel", "nope"); !errors.Is(err, contract.ErrNotFound) {
		t.Fatalf("restore unknown = %v, want ErrNotFound", err)
	}

	fd.mu.Lock()
	fd.containers["leftover"] = &fakeContainer{id: "leftover", state: "running", spec: docker.ContainerCreate{Labels: map[string]string{
		"holtdroid.managed-by": "holtdroid-provider-docker", "holtdroid.role": "snapshot-helper", "holtdroid.snapshot-of": "pixel",
	}}}
	fd.mu.Unlock()
	for name, call := range map[string]func() error{
		"start":           func() error { _, err := c.StartDevice(ctx, "pixel"); return err },
		"snapshot":        func() error { _, err := c.CreateSnapshot(ctx, "pixel", contract.CreateSnapshot{}); return err },
		"restore":         func() error { _, err := c.RestoreSnapshot(ctx, "pixel", snap.ID); return err },
		"delete snapshot": func() error { return c.DeleteSnapshot(ctx, "pixel", snap.ID) },
		"delete device":   func() error { return c.DeleteDevice(ctx, "pixel") },
	} {
		if err := call(); !errors.Is(err, contract.ErrBusy) {
			t.Fatalf("%s during a copy left by a previous provider = %v, want ErrBusy", name, err)
		}
	}
	fd.mu.Lock()
	fd.containers["leftover"].state = "exited"
	fd.mu.Unlock()
	if _, err := c.RestoreSnapshot(ctx, "pixel", snap.ID); err != nil {
		t.Fatalf("restore after the leftover copy finished = %v", err)
	}
	fd.mu.Lock()
	_, leftover := fd.containers["leftover"]
	fd.mu.Unlock()
	if leftover {
		t.Fatal("a finished leftover helper must be removed")
	}

	fd.mu.Lock()
	fd.helperExit = 1
	fd.mu.Unlock()
	if _, err := c.CreateSnapshot(ctx, "pixel", contract.CreateSnapshot{}); err == nil {
		t.Fatal("a failed copy must fail the snapshot")
	}
	fd.mu.Lock()
	fd.helperExit = 0
	vols := len(fd.volumes)
	fd.mu.Unlock()
	if vols != 2 {
		t.Fatalf("a failed snapshot must remove its volume: %d volumes", vols)
	}

	second, err := c.CreateSnapshot(ctx, "pixel", contract.CreateSnapshot{})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteSnapshot(ctx, "pixel", second.ID); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteSnapshot(ctx, "pixel", second.ID); !errors.Is(err, contract.ErrNotFound) {
		t.Fatalf("second delete = %v, want ErrNotFound", err)
	}

	if _, err := c.StartDevice(ctx, "pixel"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.CreateSnapshot(ctx, "pixel", contract.CreateSnapshot{}); !errors.Is(err, contract.ErrBusy) {
		t.Fatalf("snapshot of a running device = %v, want ErrBusy", err)
	}
	if _, err := c.RestoreSnapshot(ctx, "pixel", snap.ID); !errors.Is(err, contract.ErrBusy) {
		t.Fatalf("restore of a running device = %v, want ErrBusy", err)
	}
	if err := c.DeleteDevice(ctx, "pixel"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetDevice(ctx, "pixel"); !errors.Is(err, contract.ErrNotFound) {
		t.Fatalf("get after delete = %v, want ErrNotFound", err)
	}
	fd.mu.Lock()
	left, vols := len(fd.containers), len(fd.volumes)
	fd.mu.Unlock()
	if left != 0 || vols != 0 {
		t.Fatalf("leaked containers=%d volumes=%d", left, vols)
	}
}

func TestDockerDeviceSpecValidation(t *testing.T) {
	p := newTestProvider(t, newFakeDocker(), nil)
	for _, tc := range []struct {
		name string
		id   string
		spec contract.DeviceSpec
		ok   bool
	}{
		{"minimal", "a1", contract.DeviceSpec{Owner: "o"}, true},
		{"no owner", "a2", contract.DeviceSpec{}, false},
		{"bad id", "Bad_ID", contract.DeviceSpec{Owner: "o"}, false},
		{"unknown screen", "a3", contract.DeviceSpec{Owner: "o", Screen: "nope"}, false},
		{"unknown android", "a4", contract.DeviceSpec{Owner: "o", Android: "1"}, false},
		{"unknown mode", "a5", contract.DeviceSpec{Owner: "o", Mode: "sometimes"}, false},
		{"bad quota", "a6", contract.DeviceSpec{Owner: "o", Quota: "lots"}, false},
		{"zero memory", "a7", contract.DeviceSpec{Owner: "o", Resources: &contract.DeviceResources{Memory: "0"}}, false},
		{"location without vpn", "a8", contract.DeviceSpec{Owner: "o", Location: "pl"}, false},
		{"zero swap", "a9", contract.DeviceSpec{Owner: "o", Resources: &contract.DeviceResources{Swap: "0"}}, true},
		{"negative swap", "a10", contract.DeviceSpec{Owner: "o", Resources: &contract.DeviceResources{Swap: "-1Gi"}}, false},
		{"bad swap", "a11", contract.DeviceSpec{Owner: "o", Resources: &contract.DeviceResources{Swap: "lots"}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := p.PutDevice(t.Context(), tc.id, tc.spec)
			if tc.ok != (err == nil) || (err != nil && !errors.Is(err, contract.ErrInvalid)) {
				t.Fatalf("err = %v, ok %v", err, tc.ok)
			}
		})
	}
}

func TestDockerDeviceSwap(t *testing.T) {
	for _, tc := range []struct {
		name    string
		limits  map[string]string
		res     *contract.DeviceResources
		mem     int64
		memSwap int64
	}{
		{"provider default", map[string]string{"memory": "3Gi", "swap": "1Gi"}, nil, 3 << 30, 4 << 30},
		{"empty swap keeps the default", map[string]string{"memory": "3Gi", "swap": "1Gi"}, &contract.DeviceResources{Memory: "2Gi"}, 2 << 30, 3 << 30},
		{"device swap overrides", map[string]string{"memory": "3Gi", "swap": "1Gi"}, &contract.DeviceResources{Swap: "2Gi"}, 3 << 30, 5 << 30},
		{"zero turns swap off", map[string]string{"memory": "3Gi", "swap": "1Gi"}, &contract.DeviceResources{Swap: "0"}, 3 << 30, 3 << 30},
		{"device swap without a provider default", map[string]string{"memory": "3Gi"}, &contract.DeviceResources{Swap: "1Gi"}, 3 << 30, 4 << 30},
		{"device memory with device swap", map[string]string{}, &contract.DeviceResources{Memory: "2Gi", Swap: "0"}, 2 << 30, 2 << 30},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fd := newFakeDocker()
			agentHC := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				rec := httptest.NewRecorder()
				_ = json.NewEncoder(rec).Encode(contract.StatusEvent{State: contract.StateBooting})
				return rec.Result(), nil
			})}
			p := newTestProvider(t, fd, func(c *docker.Config) { c.Resources.Limits = tc.limits }, docker.WithHTTPClient(agentHC))
			if _, err := p.PutDevice(t.Context(), "pixel", contract.DeviceSpec{Owner: "o", Resources: tc.res}); err != nil {
				t.Fatal(err)
			}
			if _, err := p.StartDevice(t.Context(), "pixel"); err != nil {
				t.Fatal(err)
			}
			hc := fd.byRole(session.ContainerAndroid).spec.HostConfig
			if hc.Memory != tc.mem || hc.MemorySwap != tc.memSwap {
				t.Fatalf("memory %d swap %d, want %d %d", hc.Memory, hc.MemorySwap, tc.mem, tc.memSwap)
			}
		})
	}
}

func TestDockerDeviceSwapNeedsMemory(t *testing.T) {
	p := newTestProvider(t, newFakeDocker(), func(c *docker.Config) { c.Resources.Limits = map[string]string{} })
	for _, swap := range []string{"0", "1Gi"} {
		_, err := p.PutDevice(t.Context(), "pixel", contract.DeviceSpec{Owner: "o", Resources: &contract.DeviceResources{Swap: swap}})
		if !errors.Is(err, contract.ErrInvalid) {
			t.Fatalf("swap %s: err = %v, want ErrInvalid", swap, err)
		}
	}
}

func TestDockerSnapshotCopyLocksOnlyItsDevice(t *testing.T) {
	fd := newFakeDocker()
	agentHC := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		rec := httptest.NewRecorder()
		_ = json.NewEncoder(rec).Encode(contract.StatusEvent{State: contract.StateReady})
		return rec.Result(), nil
	})}
	p := newTestProvider(t, fd, nil, docker.WithHTTPClient(agentHC))
	ctx := t.Context()
	for _, id := range []string{"pixel", "tablet"} {
		if _, err := p.PutDevice(ctx, id, contract.DeviceSpec{Owner: "owner"}); err != nil {
			t.Fatal(err)
		}
	}

	gate, waiting := make(chan struct{}), make(chan string, 1)
	fd.mu.Lock()
	fd.helperGate, fd.helperWait = gate, waiting
	fd.mu.Unlock()
	snapped := make(chan error, 1)
	go func() {
		_, err := p.CreateSnapshot(ctx, "pixel", contract.CreateSnapshot{})
		snapped <- err
	}()
	select {
	case dev := <-waiting:
		if dev != "pixel" {
			t.Fatalf("helper copies %q, want pixel", dev)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the snapshot helper never started")
	}

	quick, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if d, err := p.StartDevice(quick, "tablet"); err != nil || d.RunID == "" {
		t.Fatalf("start another device during a copy = %+v, %v", d, err)
	}
	if d, err := p.StopDevice(quick, "tablet"); err != nil || d.State != contract.DeviceStopped {
		t.Fatalf("stop another device during a copy = %+v, %v", d, err)
	}
	if _, err := p.PutDevice(quick, "phone", contract.DeviceSpec{Owner: "owner"}); err != nil {
		t.Fatalf("create a device during a copy = %v", err)
	}
	for name, call := range map[string]func() error{
		"start":    func() error { _, err := p.StartDevice(quick, "pixel"); return err },
		"stop":     func() error { _, err := p.StopDevice(quick, "pixel"); return err },
		"put":      func() error { _, err := p.PutDevice(quick, "pixel", contract.DeviceSpec{Owner: "owner"}); return err },
		"snapshot": func() error { _, err := p.CreateSnapshot(quick, "pixel", contract.CreateSnapshot{}); return err },
		"delete":   func() error { return p.DeleteDevice(quick, "pixel") },
	} {
		if err := call(); !errors.Is(err, contract.ErrBusy) {
			t.Fatalf("%s of the copying device = %v, want ErrBusy", name, err)
		}
	}
	select {
	case err := <-snapped:
		t.Fatalf("the snapshot finished before the helper was released: %v", err)
	default:
	}

	close(gate)
	if err := <-snapped; err != nil {
		t.Fatalf("snapshot = %v", err)
	}
	if _, err := p.StartDevice(ctx, "pixel"); err != nil {
		t.Fatalf("start after the copy = %v", err)
	}
}

func snapshotArchive(t *testing.T, m contract.SnapshotManifest, entries ...tar.Header) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	zw, err := zstd.NewWriter(&buf)
	if err != nil {
		t.Fatal(err)
	}
	tw := tar.NewWriter(zw)
	if err := contract.WriteSnapshotManifest(tw, m, time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, h := range entries {
		data := make([]byte, h.Size)
		if err := tw.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(tw.Close(), zw.Close()); err != nil {
		t.Fatal(err)
	}
	return &buf
}

func TestDockerSnapshotExportImport(t *testing.T) {
	fd := newFakeDocker()
	p := newTestProvider(t, fd, nil)
	mux := http.NewServeMux()
	contract.RegisterProvider(humago.New(mux, huma.DefaultConfig("docker", "v1")), p)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	c := contract.NewProviderClient(srv.URL, nil)
	ctx := t.Context()
	if _, err := c.PutDevice(ctx, "pixel", contract.DeviceSpec{Owner: "owner"}); err != nil {
		t.Fatal(err)
	}
	fd.mu.Lock()
	fd.volumeData["holtdroid-device-pixel"] = "settings v1"
	fd.mu.Unlock()

	snap, err := c.CreateSnapshot(ctx, "pixel", contract.CreateSnapshot{Label: "first"})
	if err != nil || snap.Size != int64(len("settings v1")) {
		t.Fatalf("snapshot = %+v, %v", snap, err)
	}
	if d, err := c.GetDevice(ctx, "pixel"); err != nil || len(d.Snapshots) != 1 || d.Snapshots[0] != snap {
		t.Fatalf("device after snapshot = %+v, %v", d, err)
	}

	rc, err := c.ExportSnapshot(ctx, "pixel", snap.ID)
	if err != nil {
		t.Fatal(err)
	}
	exported, err := io.ReadAll(rc)
	_ = rc.Close()
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zstd.NewReader(bytes.NewReader(exported))
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(zr)
	m, err := contract.ReadSnapshotManifest(tr)
	if err != nil || m.Size != snap.Size || m.Label != "first" || !m.CreatedAt.Equal(snap.CreatedAt) {
		t.Fatalf("manifest = %+v, %v", m, err)
	}
	var names []string
	for {
		h, err := tr.Next()
		if err != nil {
			break
		}
		names = append(names, fmt.Sprintf("%s %c %d:%d %o %s", h.Name, h.Typeflag, h.Uid, h.Gid, h.Mode, h.Linkname))
	}
	zr.Close()
	want := []string{"./ 5 1000:1000 771 ", "data 0 10123:10123 600 ", "link 2 0:0 777 /data/data", "hard 1 0:0 600 data"}
	if !slices.Equal(names, want) {
		t.Fatalf("exported entries %q, want %q", names, want)
	}
	if fd.byRole("snapshot-helper") != nil {
		t.Fatal("export left its helper")
	}
	if _, err := c.ExportSnapshot(ctx, "pixel", "nope"); !errors.Is(err, contract.ErrNotFound) {
		t.Fatalf("export unknown = %v, want ErrNotFound", err)
	}

	imported, err := c.ImportSnapshot(ctx, "pixel", contract.ImportSnapshot{Label: "copy"}, bytes.NewReader(exported))
	if err != nil || imported.ID == snap.ID || imported.Label != "copy" || imported.Size != snap.Size || !imported.CreatedAt.Equal(snap.CreatedAt) {
		t.Fatalf("import = %+v, %v", imported, err)
	}
	vol := "holtdroid-snapshot-pixel-" + imported.ID
	fd.mu.Lock()
	data, complete, unpacked := fd.volumeData[vol], fd.complete[vol], fd.unpacked[vol]
	fd.mu.Unlock()
	if data != "settings v1" || !complete || len(unpacked) != 3 || unpacked[0].Uid != 10123 || unpacked[0].Mode != 0o600 {
		t.Fatalf("imported volume data %q, complete %v, entries %+v", data, complete, unpacked)
	}
	fd.mu.Lock()
	last := fd.scripts[len(fd.scripts)-1]
	fd.mu.Unlock()
	if !strings.HasPrefix(last, "chown 1000:1000 /to && chmod 771 /to && ") || !strings.Contains(last, "printf %d 11 > /to/.holtdroid-snapshot") {
		t.Fatalf("the import's last helper ran %q", last)
	}
	fd.mu.Lock()
	fd.volumeData["holtdroid-device-pixel"] = "changed"
	fd.mu.Unlock()
	if _, err := c.RestoreSnapshot(ctx, "pixel", imported.ID); err != nil {
		t.Fatal(err)
	}
	fd.mu.Lock()
	restored := fd.volumeData["holtdroid-device-pixel"]
	fd.mu.Unlock()
	if restored != "settings v1" {
		t.Fatalf("restored %q from the import", restored)
	}

	fd.mu.Lock()
	fd.diskAvail = 6 << 30
	fd.mu.Unlock()
	if _, err := c.CreateSnapshot(ctx, "pixel", contract.CreateSnapshot{}); !errors.Is(err, contract.ErrNoSpace) {
		t.Fatalf("snapshot with little free disk = %v, want ErrNoSpace", err)
	}
	if _, err := c.ImportSnapshot(ctx, "pixel", contract.ImportSnapshot{}, bytes.NewReader(exported)); !errors.Is(err, contract.ErrNoSpace) {
		t.Fatalf("import with little free disk = %v, want ErrNoSpace", err)
	}
	fd.mu.Lock()
	fd.diskAvail = 100 << 30
	vols := len(fd.volumes)
	fd.mu.Unlock()
	if vols != 3 {
		t.Fatalf("refused writes must leave no volume: %d volumes", vols)
	}

	m = contract.SnapshotManifest{Size: 100, CreatedAt: time.Now()}
	reg := func(name string, size int64) tar.Header {
		return tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: 0o600, Size: size}
	}
	for _, tc := range []struct {
		name    string
		archive *bytes.Buffer
		err     error
	}{
		{"too large", snapshotArchive(t, contract.SnapshotManifest{Size: 65 << 30}), contract.ErrTooLarge},
		{"no manifest", bytes.NewBufferString("not zstd"), contract.ErrInvalid},
		{"absolute path", snapshotArchive(t, m, reg("/etc/passwd", 1)), contract.ErrInvalid},
		{"parent path", snapshotArchive(t, m, reg("a/../../x", 1)), contract.ErrInvalid},
		{"device node", snapshotArchive(t, m, tar.Header{Name: "null", Typeflag: tar.TypeChar, Mode: 0o666, Devmajor: 1, Devminor: 3}), contract.ErrInvalid},
		{"fifo", snapshotArchive(t, m, tar.Header{Name: "pipe", Typeflag: tar.TypeFifo, Mode: 0o666}), contract.ErrInvalid},
		{"setuid", snapshotArchive(t, m, tar.Header{Name: "su", Typeflag: tar.TypeReg, Mode: 0o4755, Size: 1}), contract.ErrInvalid},
		{"symlink out", snapshotArchive(t, m, tar.Header{Name: "a/l", Typeflag: tar.TypeSymlink, Linkname: "../../etc"}), contract.ErrInvalid},
		{"through a symlink", snapshotArchive(t, m, tar.Header{Name: "l", Typeflag: tar.TypeSymlink, Linkname: "/etc"}, reg("l/passwd", 1)), contract.ErrInvalid},
		{"through a hard link to a symlink", snapshotArchive(t, m, tar.Header{Name: "l", Typeflag: tar.TypeSymlink, Linkname: "/etc"}, tar.Header{Name: "h", Typeflag: tar.TypeLink, Linkname: "l"}, reg("h/passwd", 1)), contract.ErrInvalid},
		{"hard link out", snapshotArchive(t, m, tar.Header{Name: "h", Typeflag: tar.TypeLink, Linkname: "../etc/shadow"}), contract.ErrInvalid},
		{"more than declared", snapshotArchive(t, m, reg("a", 60), reg("b", 60)), contract.ErrInvalid},
		{"second marker", snapshotArchive(t, m, reg(".holtdroid-snapshot", 1)), contract.ErrInvalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := c.ImportSnapshot(ctx, "pixel", contract.ImportSnapshot{}, tc.archive); !errors.Is(err, tc.err) {
				t.Fatalf("import = %v, want %v", err, tc.err)
			}
			fd.mu.Lock()
			vols, helper := len(fd.volumes), fd.byRoleLocked("snapshot-helper")
			fd.mu.Unlock()
			if vols != 3 || helper {
				t.Fatalf("a refused import left %d volumes, helper %v", vols, helper)
			}
		})
	}
	ok := snapshotArchive(t, m, tar.Header{Name: "./", Typeflag: tar.TypeDir, Mode: 0o2771, Uid: 1000, Gid: 1000}, reg("app/db", 10),
		tar.Header{Name: "app/lib", Typeflag: tar.TypeSymlink, Linkname: "/data/app/lib"}, tar.Header{Name: "app/db2", Typeflag: tar.TypeLink, Linkname: "app/db"})
	if _, err := c.ImportSnapshot(ctx, "pixel", contract.ImportSnapshot{}, ok); err != nil {
		t.Fatalf("import of a valid archive = %v", err)
	}
}
