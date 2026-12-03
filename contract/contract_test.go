package contract_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"

	"github.com/holtdroid/holtdroid/contract"
	"github.com/holtdroid/holtdroid/provider/fake"
)

func serve(t *testing.T, register func(huma.API)) string {
	t.Helper()
	mux := http.NewServeMux()
	register(humago.New(mux, huma.DefaultConfig("test", "v1")))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestProviderRoundTrip(t *testing.T) {
	p := fake.New(fake.Config{Slots: 1, StepDelay: time.Hour, PublicURL: "http://agents"})
	c := contract.NewProviderClient(serve(t, func(api huma.API) { contract.RegisterProvider(api, p) }), nil)
	ctx := context.Background()

	caps, err := c.Capabilities(ctx)
	if err != nil || caps.Display != contract.DisplayScrcpy || len(caps.Locations) == 0 {
		t.Fatalf("capabilities %+v, %v", caps, err)
	}

	s, err := c.Create(ctx, contract.CreateSession{ArtifactURL: "http://api/x", ArtifactRef: "src/x", Package: "com.x", Owner: "otter", Location: "pl"})
	if err != nil || s.State != contract.StateProvisioning || s.AgentURL != "http://agents/agents/"+s.ID {
		t.Fatalf("create %+v, %v", s, err)
	}
	if _, err := c.Create(ctx, contract.CreateSession{ArtifactURL: "http://api/x", ArtifactRef: "src/x", Package: "com.x", Owner: "otter"}); !errors.Is(err, contract.ErrNoCapacity) {
		t.Fatalf("second create: %v", err)
	}
	if _, err := c.Create(ctx, contract.CreateSession{ArtifactRef: "src/x", Package: "com.x", Owner: "otter"}); !errors.Is(err, contract.ErrInvalid) {
		t.Fatalf("invalid create: %v", err)
	}

	capacity, err := c.Capacity(ctx)
	if err != nil || capacity.Free() != 0 {
		t.Fatalf("capacity %+v, %v", capacity, err)
	}

	at := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	if err := c.Touch(ctx, s.ID, at); err != nil {
		t.Fatal(err)
	}
	got, err := c.Get(ctx, s.ID)
	if err != nil || !got.LastActivity.Equal(at) {
		t.Fatalf("after touch %+v, %v", got, err)
	}

	if _, err := c.Install(ctx, s.ID, contract.Install{ArtifactURL: "http://api/y", ArtifactRef: "src/y", KeepData: true}); !errors.Is(err, contract.ErrInvalid) {
		t.Fatalf("install before ready: %v", err)
	}

	inv, err := c.Inventory(ctx)
	if err != nil || len(inv.Devices) != 1 || inv.Devices[0].Session != s.ID || inv.Devices[0].Device == nil {
		t.Fatalf("inventory %+v, %v", inv, err)
	}
	if err := c.SetMaintenance(ctx, contract.SetMaintenance{Slot: "nope", Enabled: true}); !errors.Is(err, contract.ErrInvalid) {
		t.Fatalf("maintenance of an unknown slot: %v", err)
	}
	if err := c.SetMaintenance(ctx, contract.SetMaintenance{Enabled: true, Reason: "upgrade", By: "root"}); err != nil {
		t.Fatal(err)
	}
	if capacity, err := c.Capacity(ctx); err != nil || capacity.Maintenance == nil || capacity.Slots[0].State != contract.SlotBusy || capacity.Slots[0].Maintenance.By != "root" {
		t.Fatalf("held capacity %+v, %v", capacity, err)
	}

	list, err := c.List(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("list %+v, %v", list, err)
	}
	if err := c.Delete(ctx, s.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Get(ctx, s.ID); !errors.Is(err, contract.ErrNotFound) {
		t.Fatalf("get after delete: %v", err)
	}
}

type node contract.HostInfo

func (n node) Host(context.Context) (contract.HostInfo, error) { return contract.HostInfo(n), nil }

func TestNodeRoundTrip(t *testing.T) {
	c := contract.NewNodeClient(serve(t, func(api huma.API) { contract.RegisterNode(api, node{CPU: "i5", Load1: 0.5}) }), nil)
	h, err := c.Host(context.Background())
	if err != nil || h.CPU != "i5" || h.Load1 != 0.5 || h.Thermal == nil || h.Conditions == nil {
		t.Fatalf("host %+v, %v", h, err)
	}
}

func TestAgentMCPRoundTrip(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(srv.Close)
	p := fake.New(fake.Config{Slots: 1, StepDelay: time.Millisecond, PublicURL: srv.URL})
	srv.Config.Handler = p.AgentHandler()

	ctx := context.Background()
	s, err := p.Create(ctx, contract.CreateSession{ArtifactURL: "http://api/x", ArtifactRef: "src/x", Package: "com.example.shop", Owner: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 100 && s.State != contract.StateReady; i++ {
		time.Sleep(5 * time.Millisecond)
		s, _ = p.Get(ctx, s.ID)
	}
	if s.State != contract.StateReady {
		t.Fatalf("session state = %s", s.State)
	}

	ac := contract.NewAgentClient(s.AgentURL, nil)
	ui, err := ac.UIHierarchy(ctx)
	if err != nil || ui.Activity != ".LoginActivity" || len(ui.Nodes) == 0 {
		t.Fatalf("ui = %+v, %v", ui, err)
	}
	act, err := ac.DeviceAct(ctx, contract.DeviceActRequest{
		Steps: []contract.DeviceActStep{
			{Type: &contract.ActType{Ref: "e3", Text: "alice@example.com"}},
			{Tap: &contract.ActTarget{Ref: "e5"}},
		},
		Observe: "diff",
	})
	if err != nil || !act.OK || act.After == nil || act.After.Activity != ".HomeActivity" {
		t.Fatalf("act = %+v, %v", act, err)
	}
	shot, scale, ct, err := ac.ScreenshotScaled(ctx, contract.ScreenshotOptions{MaxSize: 400, Format: "jpeg", Quality: 70})
	if err != nil || len(shot) == 0 || ct != "image/jpeg" || scale >= 1 {
		t.Fatalf("shot len=%d scale=%v ct=%s err=%v", len(shot), scale, ct, err)
	}
	lc, err := ac.Logcat(ctx, contract.LogcatQuery{Level: "I", Limit: 10})
	if err != nil || len(lc.Lines) == 0 {
		t.Fatalf("logcat = %+v, %v", lc, err)
	}
	sum, err := ac.DevToolsSummary(ctx, contract.DevToolsSummaryQuery{Kind: "all", Limit: 10})
	if err != nil || len(sum.Console) == 0 || len(sum.Requests) == 0 {
		t.Fatalf("summary = %+v, %v", sum, err)
	}
	cdp, err := ac.DevToolsCDP(ctx, contract.CDPRequest{Op: "snapshot"})
	if err != nil || len(cdp.AXNodes) == 0 {
		t.Fatalf("cdp = %+v, %v", cdp, err)
	}
	adbRes, err := ac.ADBRun(ctx, contract.ADBRunRequest{Cmd: "getprop ro.product.cpu.abi"})
	if err != nil || adbRes.ExitCode != 0 || !strings.Contains(adbRes.Output, "x86_64") {
		t.Fatalf("adb = %+v, %v", adbRes, err)
	}

	if _, err := ac.SetMITM(ctx, contract.SetMITM{InspectHTTPS: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := ac.MITMFlows(ctx, contract.MITMQuery{Status: "6xx"}); err == nil {
		t.Fatal("status 6xx accepted")
	}
	liveCtx, stopLive := context.WithCancel(ctx)
	defer stopLive()
	go func() {
		req, _ := http.NewRequestWithContext(liveCtx, http.MethodGet, s.AgentURL+"/v1/mitm/live", nil)
		if res, err := http.DefaultClient.Do(req); err == nil {
			_, _ = io.Copy(io.Discard, res.Body)
			_ = res.Body.Close()
		}
	}()
	flows, err := ac.MITMFlows(ctx, contract.MITMQuery{Host: "api.example.com", Path: "/v1/cart", Method: "GET", Status: "2xx", ContentType: "json", Wait: 10000})
	if err != nil || len(flows.Flows) != 1 || flows.Flows[0].Seq == 0 || flows.Flows[0].Body != "" || flows.Last < flows.Flows[0].Seq {
		t.Fatalf("flows = %+v, %v", flows, err)
	}
	none, err := ac.MITMFlows(ctx, contract.MITMQuery{Since: flows.Last, Host: "nowhere.example", Wait: 1})
	if err != nil || len(none.Flows) != 0 || none.Last < flows.Last {
		t.Fatalf("none = %+v, %v", none, err)
	}
}
