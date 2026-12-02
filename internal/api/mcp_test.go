package api

import (
	"archive/zip"
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/holtdroid/holtdroid/internal/audit"
	"github.com/holtdroid/holtdroid/internal/auth"
	"github.com/holtdroid/holtdroid/internal/provider/fake"
	"github.com/holtdroid/holtdroid/internal/storage"
)

type bearerRT struct {
	token string
	base  http.RoundTripper
}

func (b bearerRT) RoundTrip(r *http.Request) (*http.Response, error) {
	clone := r.Clone(r.Context())
	clone.Header.Set("Authorization", "Bearer "+b.token)
	base := b.base
	if base == nil {
		base = http.DefaultTransport
	}
	return base.RoundTrip(clone)
}

func connectMCP(t *testing.T, url, token string) *mcp.ClientSession {
	t.Helper()
	hc := &http.Client{Transport: bearerRT{token: token}}
	client := mcp.NewClient(&mcp.Implementation{Name: "test-agent", Version: "1.0.0"}, nil)
	cs, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint:   url + "/api/v1/mcp",
		HTTPClient: hc,
	}, nil)
	if err != nil {
		t.Fatalf("mcp connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func mcpCallText(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) (string, bool) {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("call %s: %v", name, err)
	}
	var out []string
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			out = append(out, tc.Text)
		}
	}
	return strings.Join(out, "\n"), res.IsError
}

func TestMCPEnabledFlagAndAnonymousGuard(t *testing.T) {
	hDefault := newHarness(t, 1)
	defInfo := decode[MCPInfo](t, hDefault.do(http.MethodGet, "/api/v1/mcp/info", "otter", "", nil))
	if !defInfo.Enabled || !defInfo.AllowADB || !defInfo.AllowEval || !defInfo.AllowFrida {
		t.Fatalf("expected MCP + ADB enabled by default: %+v", defInfo)
	}

	hDisabled := newHarnessWith(t, 1, func(c *Config) { c.MCP.Enabled = false })
	if rec := hDisabled.do(http.MethodPost, "/api/v1/mcp", "otter", "", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("disabled mcp HTTP status = %d, want 404", rec.Code)
	}
	info := decode[MCPInfo](t, hDisabled.do(http.MethodGet, "/api/v1/mcp/info", "otter", "", nil))
	if info.Enabled {
		t.Fatalf("expected mcp disabled: %+v", info)
	}

	hAnon := newHarnessWith(t, 1, func(c *Config) {
		c.Auth.Mode = auth.ModeAnonymous
	})
	rec := hAnon.do(http.MethodPost, "/api/v1/mcp", "", "", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous unauthenticated /api/v1/mcp = %d, want 401", rec.Code)
	}
}

func TestMCPPlatformAndScopes(t *testing.T) {
	h := newHarnessWith(t, 4, func(c *Config) {
		c.PublicURL = usersOrigin
		c.Auth.Mode = auth.ModeUsers
		c.Auth.Users.AllowedDomains = []string{"example.com", "example.org"}
		c.MCP.Enabled = true
	}, func(fc *fake.Config) { fc.StepDelay = time.Millisecond })
	link, _, err := h.srv.users.Bootstrap(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ada := h.browser()
	ada.expect(ada.register("/api/v1/auth/invites/"+token(link)+"/begin", "/api/v1/auth/invites/"+token(link)+"/finish",
		map[string]string{"name": "Ada", "email": "ada@example.com"}), http.StatusOK)
	adaID := decode[AuthStatus](t, ada.do(http.MethodGet, "/api/v1/auth", nil)).Identity.User

	inv := decode[InviteCreated](t, ada.do(http.MethodPost, "/api/v1/admin/invites", map[string]any{
		"role": "user", "domains": []string{"example.org"}, "singleUse": true,
	}))
	bob := h.browser()
	bob.expect(bob.register("/api/v1/auth/invites/"+token(inv.Link)+"/begin", "/api/v1/auth/invites/"+token(inv.Link)+"/finish",
		map[string]string{"name": "Bob", "email": "bob@example.org"}), http.StatusOK)

	mcpTok := decode[AccessTokenCreated](t, ada.do(http.MethodPost, tokensPath, map[string]any{
		"name": "claude-code", "scopes": []string{"mcp"}, "expiresInDays": 30,
	})).Secret
	bobMCPTok := decode[AccessTokenCreated](t, bob.do(http.MethodPost, tokensPath, map[string]any{
		"name": "bob-mcp", "scopes": []string{"mcp"}, "expiresInDays": 30,
	})).Secret
	wdTok := decode[AccessTokenCreated](t, ada.do(http.MethodPost, tokensPath, map[string]any{
		"name": "wd-only", "scopes": []string{"webdriver"}, "expiresInDays": 30,
	})).Secret

	sessView := decode[SessionView](t, ada.do(http.MethodPost, "/api/v1/sessions", map[string]string{
		"source": "local", "artifactId": encodeID("hello.apk"), "provider": "fake",
	}))
	h.waitReady(sessView.ID)
	defer func() { _ = h.provider.Delete(context.Background(), sessView.ID) }()

	srv := httptest.NewServer(h.handler)
	t.Cleanup(srv.Close)

	for _, tc := range []struct {
		name, method, path, tok string
		want                    int
	}{
		{"mcp cannot call /api/v1/sessions", http.MethodGet, "/api/v1/sessions", mcpTok, http.StatusForbidden},
		{"mcp cannot call /api/v1/account", http.MethodGet, "/api/v1/account", mcpTok, http.StatusForbidden},
		{"mcp cannot call adb", http.MethodGet, "/s/fake/" + sessView.ID + "/adb", mcpTok, http.StatusForbidden},
		{"mcp cannot read stranger devtools", http.MethodGet, "/s/fake/" + sessView.ID + "/v1/devtools/targets", bobMCPTok, http.StatusForbidden},
		{"mcp can read own devtools targets", http.MethodGet, "/s/fake/" + sessView.ID + "/v1/devtools/targets", mcpTok, http.StatusOK},
		{"webdriver cannot hit mcp", http.MethodPost, "/api/v1/mcp", wdTok, http.StatusForbidden},
	} {
		r, _ := http.NewRequest(tc.method, srv.URL+tc.path, nil)
		r.Header.Set("Authorization", "Bearer "+tc.tok)
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != tc.want {
			t.Errorf("%s: got %d, want %d", tc.name, resp.StatusCode, tc.want)
		}
	}

	csAda := connectMCP(t, srv.URL, mcpTok)
	csBob := connectMCP(t, srv.URL, bobMCPTok)

	tools, err := csAda.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(tools.Tools) != 3 {
		t.Fatalf("expected 3 progressive discovery tools, got %d", len(tools.Tools))
	}

	disc, isErr := mcpCallText(t, csAda, "holtdroid_discover", map[string]any{})
	if isErr || !strings.Contains(disc, "builds.list") || !strings.Contains(disc, "investigate-for-tests") {
		t.Fatalf("unexpected discover output (err=%v): %s", isErr, disc)
	}

	pb, isErr := mcpCallText(t, csAda, "holtdroid_discover", map[string]any{"topic": "investigate-for-tests"})
	if isErr || !strings.Contains(pb, "clear-webview") {
		t.Fatalf("unexpected playbook (err=%v): %s", isErr, pb)
	}

	wrongTool, isErr := mcpCallText(t, csAda, "holtdroid_inspect", map[string]any{"action": "sessions.launch"})
	if !isErr || !strings.Contains(wrongTool, "holtdroid_act") {
		t.Fatalf("expected tool-routing hint (err=%v): %s", isErr, wrongTool)
	}

	builds, isErr := mcpCallText(t, csAda, "holtdroid_inspect", map[string]any{"action": "builds.list"})
	if isErr || !strings.Contains(builds, "local/") {
		t.Fatalf("builds.list failed (err=%v): %s", isErr, builds)
	}

	provs, isErr := mcpCallText(t, csAda, "holtdroid_inspect", map[string]any{"action": "providers.list"})
	if isErr || !strings.Contains(provs, "fake") {
		t.Fatalf("providers.list failed (err=%v): %s", isErr, provs)
	}

	if _, isErr := mcpCallText(t, csBob, "holtdroid_inspect", map[string]any{
		"action": "sessions.status", "session": "fake/" + sessView.ID,
	}); !isErr {
		t.Fatal("expected Bob to be forbidden from Ada's session status")
	}

	launched, isErr := mcpCallText(t, csAda, "holtdroid_act", map[string]any{
		"action": "sessions.launch",
		"params": map[string]any{"build": "hello.apk", "wait": true, "timeoutSec": 10},
	})
	if isErr || !strings.Contains(launched, "state=ready") || !strings.Contains(launched, "watchUrl=") {
		t.Fatalf("launch failed (err=%v): %s", isErr, launched)
	}
	handle, _, _ := strings.Cut(strings.TrimPrefix(launched, "session="), " ")

	st, isErr := mcpCallText(t, csAda, "holtdroid_inspect", map[string]any{
		"action": "sessions.status", "session": handle,
	})
	if isErr || !strings.Contains(st, "owner="+adaID) || !strings.Contains(st, "watchUrl=") {
		t.Fatalf("status failed (err=%v): %s", isErr, st)
	}
	_, watchLine, _ := strings.Cut(st, "watchUrl=")
	watchURL, _, _ := strings.Cut(watchLine, "\n")
	_, watchTok, ok := strings.Cut(watchURL, "/watch/")
	if !ok || watchTok == "" {
		t.Fatalf("unexpected watchUrl %q", watchURL)
	}
	resp, err := http.Get(srv.URL + "/api/v1/watch/" + watchTok)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("watchUrl %q failed unauthenticated: %d", watchURL, resp.StatusCode)
	}

	stopped, isErr := mcpCallText(t, csAda, "holtdroid_act", map[string]any{
		"action": "sessions.stop", "session": handle,
	})
	if isErr || !strings.Contains(stopped, "stopped "+handle) {
		t.Fatalf("stop failed (err=%v): %s", isErr, stopped)
	}

	events, _ := h.srv.audit.Store().Query(audit.Query{Actions: []string{string(audit.MCPTool)}, Actor: adaID})
	if len(events) < 3 {
		t.Fatalf("expected >= 3 mcp.tool audit events, got %d", len(events))
	}
	_ = time.Second
}

func TestMCPCatalogCompleteness(t *testing.T) {
	h := newHarness(t, 1)
	mh := newMCPHandler(h.srv)
	seen := map[string]bool{}
	for _, spec := range mcpCatalog {
		seen[spec.Tool+":"+spec.Name] = true
		switch spec.Tool {
		case "inspect":
			if _, ok := mh.inspect[spec.Name]; !ok {
				t.Errorf("catalog inspect action %q not registered", spec.Name)
			}
		case "act":
			if _, ok := mh.act[spec.Name]; !ok {
				t.Errorf("catalog act action %q not registered", spec.Name)
			}
		default:
			t.Errorf("unknown catalog tool %q", spec.Tool)
		}
	}
	for name := range mh.inspect {
		if !seen["inspect:"+name] {
			t.Errorf("registered inspect action %q missing from mcpCatalog", name)
		}
	}
	for name := range mh.act {
		if !seen["act:"+name] {
			t.Errorf("registered act action %q missing from mcpCatalog", name)
		}
	}
}

func TestMCPDeviceWebDebugAndRecordings(t *testing.T) {
	h := newHarnessWith(t, 2, func(c *Config) {
		c.PublicURL = usersOrigin
		c.Auth.Mode = auth.ModeHeader
		c.MCP.Enabled = true
		c.Recordings.Enabled = true
	}, func(fc *fake.Config) { fc.StepDelay = time.Millisecond })

	// Use ModeUsers so Bearer token works cleanly over httptest.
	hu := newHarnessWith(t, 2, func(c *Config) {
		c.PublicURL = usersOrigin
		c.Auth.Mode = auth.ModeUsers
		c.Auth.Users.AllowedDomains = []string{"example.com"}
		c.MCP.Enabled = true
		c.MCP.AllowEval = false
		c.Recordings.Enabled = true
		c.Recordings.Quota = 100 << 20
	}, func(fc *fake.Config) { fc.StepDelay = time.Millisecond })
	_ = h

	link, _, err := hu.srv.users.Bootstrap(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ada := hu.browser()
	ada.expect(ada.register("/api/v1/auth/invites/"+token(link)+"/begin", "/api/v1/auth/invites/"+token(link)+"/finish",
		map[string]string{"name": "Ada", "email": "ada@example.com"}), http.StatusOK)
	mcpTok := decode[AccessTokenCreated](t, ada.do(http.MethodPost, tokensPath, map[string]any{
		"name": "debug", "scopes": []string{"mcp"}, "expiresInDays": 30,
	})).Secret

	srv := httptest.NewServer(hu.handler)
	t.Cleanup(srv.Close)
	cs := connectMCP(t, srv.URL, mcpTok)

	launched, isErr := mcpCallText(t, cs, "holtdroid_act", map[string]any{
		"action": "sessions.launch",
		"params": map[string]any{"build": "hello.apk", "wait": true, "timeoutSec": 10},
	})
	if isErr {
		t.Fatalf("launch failed: %s", launched)
	}
	handle, _, _ := strings.Cut(strings.TrimPrefix(launched, "session="), " ")
	defer func() {
		_, _ = mcpCallText(t, cs, "holtdroid_act", map[string]any{"action": "sessions.stop", "session": handle})
	}()

	// 1. UI tree + selector ranking + batched login transition -> HomeActivity -> WebView
	tree, isErr := mcpCallText(t, cs, "holtdroid_inspect", map[string]any{"action": "ui.tree", "session": handle})
	if isErr || !strings.Contains(tree, "[e5] btn id=sign_in") {
		t.Fatalf("unexpected ui.tree (err=%v):\n%s", isErr, tree)
	}
	sel, isErr := mcpCallText(t, cs, "holtdroid_inspect", map[string]any{
		"action": "ui.selectors", "session": handle, "params": map[string]any{"ref": "e5"},
	})
	if isErr || !strings.Contains(sel, "AppiumBy.id") {
		t.Fatalf("unexpected ui.selectors (err=%v):\n%s", isErr, sel)
	}
	resAct, isErr := mcpCallText(t, cs, "holtdroid_act", map[string]any{
		"action": "ui.run", "session": handle,
		"params": map[string]any{
			"steps": []any{
				map[string]any{"type": "ada@example.com", "ref": "e3"},
				map[string]any{"tap": "e5"},
			},
			"observe": "diff",
		},
	})
	if isErr || !strings.Contains(resAct, ".HomeActivity") {
		t.Fatalf("expected transition to HomeActivity (err=%v):\n%s", isErr, resAct)
	}

	// Shot returns ImageContent + text metadata.
	shotRes, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "holtdroid_inspect", Arguments: map[string]any{"action": "ui.shot", "session": handle, "params": map[string]any{"maxSize": 320}},
	})
	if err != nil || shotRes.IsError || len(shotRes.Content) < 2 {
		t.Fatalf("ui.shot failed: %+v, %v", shotRes, err)
	}
	if _, ok := shotRes.Content[0].(*mcp.ImageContent); !ok {
		t.Fatalf("expected ImageContent first, got %T", shotRes.Content[0])
	}

	// 2. Web targets, DOM, run & eval gate (allowEval=false)
	targets, isErr := mcpCallText(t, cs, "holtdroid_inspect", map[string]any{"action": "web.targets", "session": handle})
	if isErr || !strings.Contains(targets, "Checkout") {
		t.Fatalf("web.targets (err=%v): %s", isErr, targets)
	}
	dom, isErr := mcpCallText(t, cs, "holtdroid_inspect", map[string]any{"action": "web.dom", "session": handle})
	if isErr || !strings.Contains(dom, "[w202] button \"Place Bet\"") {
		t.Fatalf("web.dom (err=%v): %s", isErr, dom)
	}
	if out, isErr := mcpCallText(t, cs, "holtdroid_act", map[string]any{
		"action": "web.run", "session": handle,
		"params": map[string]any{"steps": []any{map[string]any{"eval": "document.title"}}},
	}); !isErr || !strings.Contains(out, "disabled") {
		t.Fatalf("expected allowEval=false block, got err=%v: %s", isErr, out)
	}
	if out, isErr := mcpCallText(t, cs, "holtdroid_act", map[string]any{
		"action": "app.control", "session": handle, "params": map[string]any{"op": "clear-webview"},
	}); isErr || !strings.Contains(out, "clear-webview") {
		t.Fatalf("clear-webview failed (err=%v): %s", isErr, out)
	}

	// 3. Logs, MITM, DNS, Device, Connect devtools
	for _, act := range []string{"logs.logcat", "logs.crash", "logs.console", "logs.network", "mitm.flows", "dns.log", "connections.log", "device.state"} {
		if out, isErr := mcpCallText(t, cs, "holtdroid_inspect", map[string]any{"action": act, "session": handle}); isErr {
			t.Errorf("%s failed: %s", act, out)
		}
	}
	if out, isErr := mcpCallText(t, cs, "holtdroid_act", map[string]any{
		"action": "device.set", "session": handle, "params": map[string]any{"location": "pl", "clipboard": "hello"},
	}); isErr || !strings.Contains(out, "location=pl") {
		t.Fatalf("device.set failed (err=%v): %s", isErr, out)
	}
	if out, isErr := mcpCallText(t, cs, "holtdroid_act", map[string]any{
		"action": "adb.run", "session": handle, "params": map[string]any{"cmd": "getprop ro.product.cpu.abi"},
	}); isErr || !strings.Contains(out, "x86_64") {
		t.Fatalf("adb.run failed (err=%v): %s", isErr, out)
	}
	if out, isErr := mcpCallText(t, cs, "holtdroid_act", map[string]any{
		"action": "adb.run", "session": handle, "params": map[string]any{"cmd": "reboot"},
	}); !isErr || !strings.Contains(out, "not allowed") {
		t.Fatalf("expected blocked reboot cmd, got err=%v: %s", isErr, out)
	}
	hu.srv.cfg.MCP.AllowADB = false
	if out, isErr := mcpCallText(t, cs, "holtdroid_act", map[string]any{
		"action": "adb.run", "session": handle, "params": map[string]any{"cmd": "getprop ro.product.cpu.abi"},
	}); !isErr || !strings.Contains(out, "disabled") {
		t.Fatalf("expected allowADB=false block, got err=%v: %s", isErr, out)
	}
	hu.srv.cfg.MCP.AllowADB = true
	if out, isErr := mcpCallText(t, cs, "holtdroid_act", map[string]any{
		"action": "connect.setup", "session": handle, "params": map[string]any{"need": "devtools"},
	}); isErr || !strings.Contains(out, "chrome-devtools-mcp") {
		t.Fatalf("connect.setup devtools failed (err=%v): %s", isErr, out)
	}

	// Prompts, Resources, and /api/v1/mcp/skill bundle.
	prompts, err := cs.ListPrompts(context.Background(), nil)
	if err != nil || len(prompts.Prompts) < 3 {
		t.Fatalf("prompts = %+v, %v", prompts, err)
	}
	resources, err := cs.ListResources(context.Background(), nil)
	if err != nil || len(resources.Resources) < 4 {
		t.Fatalf("resources = %+v, %v", resources, err)
	}
	skillRes, err := cs.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: "holtdroid://skill"})
	if err != nil || len(skillRes.Contents) == 0 || !strings.Contains(skillRes.Contents[0].Text, "holtdroid_discover") {
		t.Fatalf("read resource holtdroid://skill = %+v, %v", skillRes, err)
	}
	skillHTTP := ada.do(http.MethodGet, "/api/v1/mcp/skill?format=markdown", nil)
	md := skillHTTP.Body.String()
	if skillHTTP.Code != http.StatusOK || !strings.Contains(md, "investigate-for-tests") ||
		strings.Contains(md, "(references/") || !strings.Contains(md, "## Reference: debugging-recipes") || !strings.Contains(md, "## Reference: test-authoring") {
		t.Fatalf("/api/v1/mcp/skill?format=markdown = %d len=%d (broken links or missing inlined refs)", skillHTTP.Code, len(md))
	}
	skillZip := ada.do(http.MethodGet, "/api/v1/mcp/skill?format=zip", nil)
	if skillZip.Code != http.StatusOK {
		t.Fatalf("/api/v1/mcp/skill?format=zip = %d", skillZip.Code)
	}
	zr, err := zip.NewReader(bytes.NewReader(skillZip.Body.Bytes()), int64(skillZip.Body.Len()))
	if err != nil || len(zr.File) < 3 {
		t.Fatalf("skill zip = %d files, err=%v", len(zr.File), err)
	}
}

func TestMCPEnhancements(t *testing.T) {
	hu := newHarnessWith(t, 2, func(c *Config) {
		c.PublicURL = usersOrigin
		c.Auth.Mode = auth.ModeUsers
		c.Auth.Users.AllowedDomains = []string{"example.com"}
		c.MCP.Enabled = true
		c.MCP.AllowEval = true
		c.MCP.AllowFrida = true
		c.Scripts.Enabled = true
		c.Scripts.Storage = storage.Config{Type: "filesystem", Filesystem: storage.FilesystemConfig{Dir: t.TempDir()}}
	}, func(fc *fake.Config) { fc.StepDelay = time.Millisecond })

	link, _, err := hu.srv.users.Bootstrap(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ada := hu.browser()
	ada.expect(ada.register("/api/v1/auth/invites/"+token(link)+"/begin", "/api/v1/auth/invites/"+token(link)+"/finish",
		map[string]string{"name": "Ada", "email": "ada@example.com"}), http.StatusOK)
	ada.expect(ada.do(http.MethodPost, scriptsPath, map[string]any{
		"name":   "URL override",
		"scope":  ScopeGlobal,
		"kind":   KindFrida,
		"source": "Java.perform(() => { console.log(params.url); })",
		"params": []map[string]any{{"name": "url", "type": "string", "required": true}},
	}), http.StatusCreated)
	mcpTok := decode[AccessTokenCreated](t, ada.do(http.MethodPost, tokensPath, map[string]any{
		"name": "e2e", "scopes": []string{"mcp"}, "expiresInDays": 30,
	})).Secret

	srv := httptest.NewServer(hu.handler)
	t.Cleanup(srv.Close)
	cs := connectMCP(t, srv.URL, mcpTok)

	// 1. discover sessions.launch includes live launch choices.
	disc, isErr := mcpCallText(t, cs, "holtdroid_discover", map[string]any{"action": "sessions.launch"})
	if isErr || !strings.Contains(disc, "Available launch options") || !strings.Contains(disc, "provider: fake") {
		t.Fatalf("discover sessions.launch unexpected (err=%v):\n%s", isErr, disc)
	}

	// 2. sessions.launch includes watchUrl and nextStep=open_watchUrl.
	launched, isErr := mcpCallText(t, cs, "holtdroid_act", map[string]any{
		"action": "sessions.launch",
		"params": map[string]any{"build": "hello.apk", "wait": true, "timeoutSec": 10},
	})
	if isErr || !strings.Contains(launched, "watchUrl=") || !strings.Contains(launched, "nextStep=open_watchUrl") {
		t.Fatalf("launch missing watchUrl/nextStep (err=%v): %s", isErr, launched)
	}
	handle, _, _ := strings.Cut(strings.TrimPrefix(launched, "session="), " ")
	defer func() {
		_, _ = mcpCallText(t, cs, "holtdroid_act", map[string]any{"action": "sessions.stop", "session": handle})
	}()

	// 3. scripts.run resolves saved library script by name without inline source.
	if out, isErr := mcpCallText(t, cs, "holtdroid_act", map[string]any{
		"action": "scripts.run", "session": handle,
		"params": map[string]any{"name": "URL override", "params": map[string]any{"url": "https://staging.example.com"}},
	}); isErr || !strings.Contains(out, `frida script "URL override" loaded`) {
		t.Fatalf("scripts.run by name failed (err=%v): %s", isErr, out)
	}

	// 4. ui.run validation reports specific field, auto-raises timeout for wait >20s, taps by {text}, and returns diff+shot image.
	if out, isErr := mcpCallText(t, cs, "holtdroid_act", map[string]any{
		"action": "ui.run", "session": handle,
		"params": map[string]any{
			"steps":     []any{map[string]any{"wait": map[string]any{"text": "Sign in", "timeoutMs": 40000}}},
			"timeoutMs": 15000,
		},
	}); !isErr || !strings.Contains(out, "timeoutMs (15000) is smaller than wait.timeoutMs (40000)") {
		t.Fatalf("expected explicit timeout mismatch error, got err=%v: %s", isErr, out)
	}

	actRes, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "holtdroid_act",
		Arguments: map[string]any{
			"action": "ui.run", "session": handle,
			"params": map[string]any{
				"steps": []any{
					map[string]any{"wait": map[string]any{"text": "Sign in", "timeoutMs": 40000}},
					map[string]any{"tap": map[string]any{"text": "Sign in"}},
				},
				"observe": "diff+shot",
			},
		},
	})
	if err != nil || actRes.IsError || len(actRes.Content) < 2 {
		t.Fatalf("ui.run text tap + diff+shot failed: %+v, %v", actRes, err)
	}
	if _, ok := actRes.Content[0].(*mcp.ImageContent); !ok {
		t.Fatalf("expected ImageContent for diff+shot, got %T", actRes.Content[0])
	}

	// 5. web.run supports wait.js, timeoutMs, eval, and dom+shot.
	webRes, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "holtdroid_act",
		Arguments: map[string]any{
			"action": "web.run", "session": handle,
			"params": map[string]any{
				"timeoutMs": 45000,
				"steps": []any{
					map[string]any{"wait": map[string]any{"js": "window.ready === true", "timeoutMs": 15000}},
					map[string]any{"eval": "document.title"},
				},
				"observe": "dom+shot",
			},
		},
	})
	if err != nil || webRes.IsError || len(webRes.Content) < 2 {
		t.Fatalf("web.run wait.js + dom+shot failed: %+v, %v", webRes, err)
	}
	if _, ok := webRes.Content[0].(*mcp.ImageContent); !ok {
		t.Fatalf("expected ImageContent for web.run dom+shot, got %T", webRes.Content[0])
	}

	// 6. web.find, web.text, web.dom (subtree + attrs), web.selectors, web.shot, web.console, web.network & new web.run steps.
	if out, isErr := mcpCallText(t, cs, "holtdroid_inspect", map[string]any{
		"action": "web.find", "session": handle, "params": map[string]any{"query": "Place Bet"},
	}); isErr || !strings.Contains(out, "[w202]") || !strings.Contains(out, "data-test-id=") {
		t.Fatalf("web.find failed (err=%v): %s", isErr, out)
	}
	if out, isErr := mcpCallText(t, cs, "holtdroid_inspect", map[string]any{
		"action": "web.text", "session": handle,
	}); isErr || !strings.Contains(out, "Place Bet") {
		t.Fatalf("web.text failed (err=%v): %s", isErr, out)
	}
	if out, isErr := mcpCallText(t, cs, "holtdroid_inspect", map[string]any{
		"action": "web.dom", "session": handle,
		"params": map[string]any{"ref": "w202", "attrs": []any{"data-test-id", "class"}},
	}); isErr || !strings.Contains(out, "[w202]") || !strings.Contains(out, `class="primary-btn"`) || strings.Contains(out, "[w201]") {
		t.Fatalf("web.dom subtree+attrs failed (err=%v): %s", isErr, out)
	}
	if out, isErr := mcpCallText(t, cs, "holtdroid_inspect", map[string]any{
		"action": "web.selectors", "session": handle, "params": map[string]any{"ref": "w202"},
	}); isErr || !strings.Contains(out, "By.cssSelector") || !strings.Contains(out, "By.xpath") {
		t.Fatalf("web.selectors failed (err=%v): %s", isErr, out)
	}
	webShotRes, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "holtdroid_inspect",
		Arguments: map[string]any{
			"action": "web.shot", "session": handle,
			"params": map[string]any{"ref": "w202", "padding": 10},
		},
	})
	if err != nil || webShotRes.IsError || len(webShotRes.Content) < 2 {
		t.Fatalf("web.shot failed: %+v, %v", webShotRes, err)
	}
	if out, isErr := mcpCallText(t, cs, "holtdroid_inspect", map[string]any{
		"action": "web.console", "session": handle, "params": map[string]any{"onlyErrors": true},
	}); isErr || !strings.Contains(out, "ReferenceError") || strings.Contains(out, "Rate limit") {
		t.Fatalf("web.console onlyErrors failed (err=%v): %s", isErr, out)
	}
	if out, isErr := mcpCallText(t, cs, "holtdroid_inspect", map[string]any{
		"action": "web.network", "session": handle, "params": map[string]any{"urlPattern": "/api/bet"},
	}); isErr || !strings.Contains(out, "req-2") || strings.Contains(out, "req-1") {
		t.Fatalf("web.network urlPattern failed (err=%v): %s", isErr, out)
	}
	if out, isErr := mcpCallText(t, cs, "holtdroid_inspect", map[string]any{
		"action": "web.network", "session": handle, "params": map[string]any{"requestId": "req-2"},
	}); isErr || !strings.Contains(out, "responseBody:") || !strings.Contains(out, "insufficient_balance") {
		t.Fatalf("web.network requestId failed (err=%v): %s", isErr, out)
	}
	if out, isErr := mcpCallText(t, cs, "holtdroid_act", map[string]any{
		"action": "web.run", "session": handle,
		"params": map[string]any{
			"steps": []any{
				map[string]any{"tap": []any{120, 340}},
				map[string]any{"scroll": "down"},
				map[string]any{"type": "50", "submit": true},
				map[string]any{"key": "Escape"},
				map[string]any{"select": map[string]any{"target": "w201", "value": "EUR"}},
				map[string]any{"wait": map[string]any{"gone": ".spinner"}},
			},
		},
	}); isErr || !strings.Contains(out, "ok 6 web step(s)") {
		t.Fatalf("web.run tap/scroll/type/key/select/gone failed (err=%v): %s", isErr, out)
	}
}

func TestMCPScriptsCRUDAndAutomation(t *testing.T) {
	hu := newHarnessWith(t, 2, func(c *Config) {
		c.PublicURL = usersOrigin
		c.Auth.Mode = auth.ModeUsers
		c.Auth.Users.AllowedDomains = []string{"example.com"}
		c.MCP.Enabled = true
		c.MCP.AllowEval = true
		c.MCP.AllowFrida = true
		c.Scripts.Enabled = true
		c.Scripts.Storage = storage.Config{Type: "filesystem", Filesystem: storage.FilesystemConfig{Dir: t.TempDir()}}
	}, func(fc *fake.Config) { fc.StepDelay = time.Millisecond })
	link, _, err := hu.srv.users.Bootstrap(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ada := hu.browser()
	ada.expect(ada.register("/api/v1/auth/invites/"+token(link)+"/begin", "/api/v1/auth/invites/"+token(link)+"/finish",
		map[string]string{"name": "Ada", "email": "ada@example.com"}), http.StatusOK)
	mcpTok := decode[AccessTokenCreated](t, ada.do(http.MethodPost, tokensPath, map[string]any{
		"name": "e2e", "scopes": []string{"mcp"}, "expiresInDays": 30,
	})).Secret
	srv := httptest.NewServer(hu.handler)
	defer srv.Close()
	cs := connectMCP(t, srv.URL, mcpTok)
	defer func() { _ = cs.Close() }()

	// 1. Save an automation script bound to com.example.helloworld with a readable slug.
	if out, isErr := mcpCallText(t, cs, "holtdroid_act", map[string]any{
		"action": "scripts.save",
		"params": map[string]any{
			"slug":        "onboarding-helper",
			"name":        "Onboarding helper",
			"kind":        "automation",
			"description": "Auto skip intro",
			"apps":        []any{"com.example.helloworld"},
			"source":      `function onStart({ log }) { log("ok") }`,
			"params":      []any{map[string]any{"name": "USER", "type": "string", "default": "qa"}},
		},
	}); isErr || !strings.Contains(out, "script created: slug=onboarding-helper") {
		t.Fatalf("scripts.save create failed (err=%v): %s", isErr, out)
	}

	if out, isErr := mcpCallText(t, cs, "holtdroid_inspect", map[string]any{
		"action": "scripts.list",
		"params": map[string]any{"kind": "automation", "package": "com.example.helloworld"},
	}); isErr || !strings.Contains(out, "slug=onboarding-helper") {
		t.Fatalf("scripts.list package filter failed (err=%v): %s", isErr, out)
	}
	if out, isErr := mcpCallText(t, cs, "holtdroid_inspect", map[string]any{
		"action": "scripts.list",
		"params": map[string]any{"kind": "automation", "package": "com.other.unrelated"},
	}); isErr || strings.Contains(out, "onboarding-helper") {
		t.Fatalf("scripts.list should filter out com.other.unrelated (err=%v): %s", isErr, out)
	}
	if out, isErr := mcpCallText(t, cs, "holtdroid_inspect", map[string]any{
		"action": "scripts.get",
		"params": map[string]any{"slug": "onboarding-helper"},
	}); isErr || !strings.Contains(out, "kind=automation") || !strings.Contains(out, "function onStart") {
		t.Fatalf("scripts.get failed (err=%v): %s", isErr, out)
	}

	// 2. Launch a session and test running/updating/logging the automation script live.
	launched, isErr := mcpCallText(t, cs, "holtdroid_act", map[string]any{
		"action": "sessions.launch",
		"params": map[string]any{"build": "hello.apk", "wait": true, "timeoutSec": 10},
	})
	if isErr {
		t.Fatalf("launch failed: %s", launched)
	}
	handle, _, _ := strings.Cut(strings.TrimPrefix(launched, "session="), " ")
	defer func() {
		_, _ = mcpCallText(t, cs, "holtdroid_act", map[string]any{"action": "sessions.stop", "session": handle})
	}()

	if out, isErr := mcpCallText(t, cs, "holtdroid_act", map[string]any{
		"action": "scripts.run", "session": handle,
		"params": map[string]any{"slug": "onboarding-helper", "keep": true},
	}); isErr || !strings.Contains(out, `automation script "Onboarding helper" executed`) {
		t.Fatalf("scripts.run automation by slug failed (err=%v): %s", isErr, out)
	}
	if out, isErr := mcpCallText(t, cs, "holtdroid_inspect", map[string]any{
		"action": "scripts.log", "session": handle,
	}); isErr || !strings.Contains(out, "Onboarding helper") {
		t.Fatalf("scripts.log failed (err=%v): %s", isErr, out)
	}
	if out, isErr := mcpCallText(t, cs, "holtdroid_act", map[string]any{
		"action": "scripts.run", "session": handle,
		"params": map[string]any{"op": "pause-watchers"},
	}); isErr || !strings.Contains(out, "paused=true") {
		t.Fatalf("pause-watchers failed (err=%v): %s", isErr, out)
	}
	if out, isErr := mcpCallText(t, cs, "holtdroid_act", map[string]any{
		"action": "scripts.run", "session": handle,
		"params": map[string]any{"op": "resume-watchers"},
	}); isErr || !strings.Contains(out, "paused=false") {
		t.Fatalf("resume-watchers failed (err=%v): %s", isErr, out)
	}

	// 3. Save update in place by slug, then delete.
	if out, isErr := mcpCallText(t, cs, "holtdroid_act", map[string]any{
		"action": "scripts.save",
		"params": map[string]any{
			"slug":   "onboarding-helper",
			"source": `function onStart({ log }) { log("v2") }`,
		},
	}); isErr || !strings.Contains(out, "script updated: slug=onboarding-helper") {
		t.Fatalf("scripts.save update failed (err=%v): %s", isErr, out)
	}
	if out, isErr := mcpCallText(t, cs, "holtdroid_act", map[string]any{
		"action": "scripts.delete",
		"params": map[string]any{"slug": "onboarding-helper"},
	}); isErr || !strings.Contains(out, "deleted script slug=onboarding-helper") {
		t.Fatalf("scripts.delete failed (err=%v): %s", isErr, out)
	}

	// 4. Skills discovery, content fetch & sync guidance over MCP.
	if out, isErr := mcpCallText(t, cs, "holtdroid_inspect", map[string]any{
		"action": "skills.list",
	}); isErr || !strings.Contains(out, "automation-scripts") || !strings.Contains(out, "webview-devtools") || !strings.Contains(out, "version=") {
		t.Fatalf("skills.list failed (err=%v): %s", isErr, out)
	}
	if out, isErr := mcpCallText(t, cs, "holtdroid_inspect", map[string]any{
		"action": "skills.get", "params": map[string]any{"name": "automation-scripts"},
	}); isErr || !strings.Contains(out, "onStart") {
		t.Fatalf("skills.get markdown failed (err=%v): %s", isErr, out)
	}
	if out, isErr := mcpCallText(t, cs, "holtdroid_inspect", map[string]any{
		"action": "skills.get", "params": map[string]any{"format": "bundle"},
	}); isErr || !strings.Contains(out, `"version":`) || !strings.Contains(out, "holtdroid/SKILL.md") {
		t.Fatalf("skills.get bundle failed (err=%v): %s", isErr, out)
	}
	if out, isErr := mcpCallText(t, cs, "holtdroid_act", map[string]any{
		"action": "skills.sync", "params": map[string]any{"target": "agents"},
	}); isErr || !strings.Contains(out, "holtdroid skill install") {
		t.Fatalf("skills.sync failed (err=%v): %s", isErr, out)
	}
}
