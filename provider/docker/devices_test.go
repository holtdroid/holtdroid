package docker_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"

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
	mutate := func(c *docker.Config) { c.StateFile = stateFile }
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
	if len(hc.Mounts) != 1 || hc.Mounts[0].Source != "holtdroid-device-pixel" || hc.Memory != 2<<30 || hc.NanoCPUs != 2e9 {
		t.Fatalf("android host config = %+v", hc)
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
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := p.PutDevice(t.Context(), tc.id, tc.spec)
			if tc.ok != (err == nil) || (err != nil && !errors.Is(err, contract.ErrInvalid)) {
				t.Fatalf("err = %v, ok %v", err, tc.ok)
			}
		})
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
