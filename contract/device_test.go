package contract_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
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

	if _, err := c.CreateSnapshot(ctx, "phone", contract.CreateSnapshot{Label: "x"}); !errors.Is(err, contract.ErrUnsupported) {
		t.Fatalf("snapshot: %v", err)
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
