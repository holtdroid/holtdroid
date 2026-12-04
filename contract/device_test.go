package contract_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/holtdroid/holtdroid/contract"
	"github.com/holtdroid/holtdroid/provider/fake"
)

func TestCreateSessionValidate(t *testing.T) {
	for _, tc := range []struct {
		name   string
		req    contract.CreateSession
		device bool
		ok     bool
	}{
		{"app", contract.CreateSession{ArtifactURL: "http://api/x", ArtifactRef: "src/x", Package: "com.x"}, false, true},
		{"device mode", contract.CreateSession{}, true, true},
		{"no url", contract.CreateSession{ArtifactRef: "src/x", Package: "com.x"}, false, false},
		{"no package", contract.CreateSession{ArtifactURL: "http://api/x", ArtifactRef: "src/x"}, false, false},
		{"ref only", contract.CreateSession{ArtifactRef: "src/x"}, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.req.Validate()
			if tc.req.DeviceMode() != tc.device || (err == nil) != tc.ok || (err != nil && !errors.Is(err, contract.ErrInvalid)) {
				t.Fatalf("device mode %v, err %v", tc.req.DeviceMode(), err)
			}
		})
	}
}

type sessionsOnly struct{ contract.Provider }

func TestDevicesUnsupported(t *testing.T) {
	p := sessionsOnly{fake.New(fake.Config{Slots: 1, StepDelay: time.Hour})}
	c := contract.NewProviderClient(serve(t, func(api huma.API) { contract.RegisterProvider(api, p) }), nil)
	ctx := context.Background()
	caps, err := c.Capabilities(ctx)
	if err != nil || caps.Devices || caps.ContractVersion != contract.Version {
		t.Fatalf("capabilities %+v, %v", caps, err)
	}
	for _, tc := range []struct {
		name string
		call func() error
	}{
		{"put", func() error { _, err := c.PutDevice(ctx, "d1", contract.DeviceSpec{Owner: "o"}); return err }},
		{"list", func() error { _, err := c.ListDevices(ctx); return err }},
		{"get", func() error { _, err := c.GetDevice(ctx, "d1"); return err }},
		{"start", func() error { _, err := c.StartDevice(ctx, "d1"); return err }},
		{"stop", func() error { _, err := c.StopDevice(ctx, "d1"); return err }},
		{"delete", func() error { return c.DeleteDevice(ctx, "d1") }},
		{"snapshot", func() error { _, err := c.CreateSnapshot(ctx, "d1", contract.CreateSnapshot{}); return err }},
		{"restore", func() error { _, err := c.RestoreSnapshot(ctx, "d1", "s1"); return err }},
		{"delete snapshot", func() error { return c.DeleteSnapshot(ctx, "d1", "s1") }},
		{"export", func() error { _, err := c.ExportSnapshot(ctx, "d1", "s1"); return err }},
		{"import", func() error {
			_, err := c.ImportSnapshot(ctx, "d1", contract.ImportSnapshot{}, strings.NewReader("x"))
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.call(); !errors.Is(err, contract.ErrUnsupported) {
				t.Fatalf("%v, want ErrUnsupported", err)
			}
		})
	}
}

func TestDevicesRoundTrip(t *testing.T) {
	agents := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(agents.Close)
	p := fake.New(fake.Config{Slots: 1, StepDelay: time.Millisecond, PublicURL: agents.URL})
	agents.Config.Handler = p.AgentHandler()
	c := contract.NewProviderClient(serve(t, func(api huma.API) { contract.RegisterProvider(api, p) }), nil)
	ctx := context.Background()

	caps, err := c.Capabilities(ctx)
	if err != nil || !caps.Devices {
		t.Fatalf("capabilities %+v, %v", caps, err)
	}
	if _, err := c.PutDevice(ctx, "Not_An_ID", contract.DeviceSpec{Owner: "o"}); !errors.Is(err, contract.ErrInvalid) {
		t.Fatalf("bad id: %v", err)
	}
	if _, err := c.PutDevice(ctx, "phone", contract.DeviceSpec{}); !errors.Is(err, contract.ErrInvalid) {
		t.Fatalf("no owner: %v", err)
	}
	d, err := c.PutDevice(ctx, "phone", contract.DeviceSpec{Name: "Phone", Owner: "otter", Mode: contract.DeviceAlwaysOn})
	if err != nil || d.State != contract.DeviceStopped || d.Snapshots == nil {
		t.Fatalf("put %+v, %v", d, err)
	}

	running := func() contract.Device {
		t.Helper()
		d, err := c.StartDevice(ctx, "phone")
		for i := 0; err == nil && i < 200 && d.State != contract.DeviceRunning; i++ {
			time.Sleep(5 * time.Millisecond)
			d, err = c.GetDevice(ctx, "phone")
		}
		if err != nil || d.State != contract.DeviceRunning || d.Run == nil || d.Run.Package != "" {
			t.Fatalf("start %+v, %v", d, err)
		}
		return d
	}
	d = running()
	ac := contract.NewAgentClient(d.Run.AgentURL, nil)
	if st, err := ac.Status(ctx); err != nil || st.AppRunning || st.ContractVersion != contract.Version {
		t.Fatalf("status %+v, %v", st, err)
	}
	if err := ac.App(ctx, contract.AppRestart); !errors.Is(err, contract.ErrUnsupported) {
		t.Fatalf("app action in device mode: %v", err)
	}
	if _, err := ac.UpdateDevice(ctx, contract.DeviceSettings{DarkMode: new(true)}); err != nil {
		t.Fatal(err)
	}
	if again, err := c.StartDevice(ctx, "phone"); err != nil || again.RunID != d.RunID {
		t.Fatalf("second start %+v, %v", again, err)
	}
	if list, err := c.List(ctx); err != nil || len(list) != 1 || list[0].ID != d.RunID {
		t.Fatalf("runs are sessions: %+v, %v", list, err)
	}

	if d, err = c.StopDevice(ctx, "phone"); err != nil || d.State != contract.DeviceStopped || d.RunID != "" {
		t.Fatalf("stop %+v, %v", d, err)
	}
	d = running()
	if st, err := contract.NewAgentClient(d.Run.AgentURL, nil).Device(ctx); err != nil || !st.DarkMode {
		t.Fatalf("settings after a restart %+v, %v", st, err)
	}

	if _, err := c.CreateSnapshot(ctx, "phone", contract.CreateSnapshot{Label: "dark"}); !errors.Is(err, contract.ErrBusy) {
		t.Fatalf("snapshot of a running device: %v", err)
	}
	if _, err := c.StopDevice(ctx, "phone"); err != nil {
		t.Fatal(err)
	}
	snap, err := c.CreateSnapshot(ctx, "phone", contract.CreateSnapshot{Label: "dark"})
	if err != nil || snap.ID == "" || snap.Label != "dark" || snap.CreatedAt.IsZero() {
		t.Fatalf("snapshot %+v, %v", snap, err)
	}
	ac = contract.NewAgentClient(running().Run.AgentURL, nil)
	if _, err := ac.UpdateDevice(ctx, contract.DeviceSettings{DarkMode: new(false)}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.RestoreSnapshot(ctx, "phone", snap.ID); !errors.Is(err, contract.ErrBusy) {
		t.Fatalf("restore of a running device: %v", err)
	}
	if _, err := c.StopDevice(ctx, "phone"); err != nil {
		t.Fatal(err)
	}
	if d, err = c.RestoreSnapshot(ctx, "phone", snap.ID); err != nil || len(d.Snapshots) != 1 || d.Snapshots[0] != snap {
		t.Fatalf("restore %+v, %v", d, err)
	}
	if _, err := c.RestoreSnapshot(ctx, "phone", "nope"); !errors.Is(err, contract.ErrNotFound) {
		t.Fatalf("restore unknown: %v", err)
	}
	d = running()
	if st, err := contract.NewAgentClient(d.Run.AgentURL, nil).Device(ctx); err != nil || !st.DarkMode {
		t.Fatalf("settings after a restore %+v, %v", st, err)
	}
	rc, err := c.ExportSnapshot(ctx, "phone", snap.ID)
	if err != nil {
		t.Fatal(err)
	}
	archive, err := io.ReadAll(rc)
	_ = rc.Close()
	if err != nil {
		t.Fatal(err)
	}
	copied, err := c.ImportSnapshot(ctx, "phone", contract.ImportSnapshot{}, bytes.NewReader(archive))
	if err != nil || copied.ID == snap.ID || copied.Label != "dark" || copied.Size != snap.Size || copied.Size == 0 {
		t.Fatalf("import %+v of %+v, %v", copied, snap, err)
	}
	if _, err := c.ImportSnapshot(ctx, "phone", contract.ImportSnapshot{}, strings.NewReader("junk")); !errors.Is(err, contract.ErrInvalid) {
		t.Fatalf("import junk: %v", err)
	}
	if _, err := c.ExportSnapshot(ctx, "phone", "nope"); !errors.Is(err, contract.ErrNotFound) {
		t.Fatalf("export unknown: %v", err)
	}
	if err := c.DeleteSnapshot(ctx, "phone", copied.ID); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteSnapshot(ctx, "phone", snap.ID); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteSnapshot(ctx, "phone", snap.ID); !errors.Is(err, contract.ErrNotFound) {
		t.Fatalf("delete snapshot twice: %v", err)
	}
	if list, err := c.ListDevices(ctx); err != nil || len(list) != 1 || list[0].Name != "Phone" {
		t.Fatalf("list %+v, %v", list, err)
	}
	if err := c.DeleteDevice(ctx, "phone"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetDevice(ctx, "phone"); !errors.Is(err, contract.ErrNotFound) {
		t.Fatalf("get after delete: %v", err)
	}
	if list, err := c.List(ctx); err != nil || len(list) != 0 {
		t.Fatalf("sessions after delete %+v, %v", list, err)
	}
}

type brokenExport struct{ *fake.Provider }

func (brokenExport) ExportSnapshot(context.Context, string, string) (io.ReadCloser, error) {
	return io.NopCloser(io.MultiReader(strings.NewReader("partial"), iotest.ErrReader(errors.New("disk gone")))), nil
}

func TestExportSnapshotAbortsOnError(t *testing.T) {
	p := brokenExport{fake.New(fake.Config{Slots: 1, StepDelay: time.Hour})}
	c := contract.NewProviderClient(serve(t, func(api huma.API) { contract.RegisterProvider(api, p) }), nil)
	rc, err := c.ExportSnapshot(context.Background(), "d1", "s1")
	if err == nil {
		defer rc.Close()
		_, err = io.ReadAll(rc)
	}
	if err == nil {
		t.Fatal("a broken export must not end like a complete one")
	}
}
