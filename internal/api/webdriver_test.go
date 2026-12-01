package api

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/holtdroid/holtdroid/internal/auth"
	"github.com/holtdroid/holtdroid/internal/contract"
	"github.com/holtdroid/holtdroid/internal/provider/fake"
	"github.com/holtdroid/holtdroid/internal/source"
	"github.com/holtdroid/holtdroid/internal/storage"
)

func newWebDriverHarness(t *testing.T, index string, configure ...func(*Config)) *harness {
	t.Setenv("TEST_WD_SESSION_KEY", strings.Repeat("w", 40))
	return newHarnessWith(t, 4, func(c *Config) {
		for _, f := range configure {
			f(c)
		}
		c.Auth.SessionKey = "env:TEST_WD_SESSION_KEY"
		c.WebDriver.Enabled = true
		c.WebDriver.StartTimeout = 10 * time.Second
		c.WebDriver.Chromedriver = index
		chromium := t.TempDir()
		for _, b := range []struct{ file, milestone, channel, abis string }{
			{"chromium-157.apk", "157", "", "x86_64"},
			{"chromium-158.apk", "158", "stable", "x86_64"},
			{"chromium-158-arm64.apk", "158", "stable", "arm64-v8a"},
			{"chromium-159.apk", "159", "beta", "x86_64"},
			{"chromium-160-riscv.apk", "160", "", "riscv64"},
		} {
			copyFile(t, "../apk/testdata/helloworld.apk", filepath.Join(chromium, b.file))
			tags := map[string]string{"milestone": b.milestone, "abis": b.abis}
			if b.channel != "" {
				tags["channel"] = b.channel
			}
			raw, _ := json.Marshal(source.Meta{Tags: tags})
			if err := os.WriteFile(filepath.Join(chromium, b.file+source.MetaSuffix), raw, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		c.Sources = append(c.Sources, source.Config{Name: "chromium", Type: "filesystem", Filesystem: storage.FilesystemConfig{Dir: chromium}})
		github := t.TempDir()
		for _, f := range []string{"holtdroid-webview-0.5.9.apk", "holtdroid-webview-0.5.10.apk", "holtdroid-webview-gecko-0.6.0-x86_64.apk"} {
			copyFile(t, "../apk/testdata/helloworld.apk", filepath.Join(github, f))
		}
		c.Sources = append(c.Sources, source.Config{Name: "github", Type: "filesystem", Filesystem: storage.FilesystemConfig{Dir: github}})
	}, func(fc *fake.Config) {
		fc.StepDelay = time.Millisecond
	})
}

func TestWebDriverBuild(t *testing.T) {
	h := newWebDriverHarness(t, "")
	ctx := context.Background()
	for build, want := range map[string]string{"": "chromium-158.apk", "beta": "chromium-159.apk", "157": "chromium-157.apk", "latest": "chromium-159.apk"} {
		_, got, err := h.srv.chromeBuild(ctx, auth.Identity{User: "ada"}, wdOptions{Build: build}, []string{"fake"})
		if err != nil || got != want {
			t.Errorf("build %q = %q, %v; want %q", build, got, err, want)
		}
	}
	if _, _, err := h.srv.chromeBuild(ctx, auth.Identity{User: "ada"}, wdOptions{Build: "160"}, []string{"fake"}); err == nil {
		t.Error("a build no device runs was picked")
	}
}

func TestWebDriverGateway(t *testing.T) {
	zipped := new(bytes.Buffer)
	zw := zip.NewWriter(zipped)
	f, _ := zw.Create("chromedriver-linux64/chromedriver")
	_, _ = f.Write([]byte("#!/bin/sh\n"))
	_ = zw.Close()
	var downloads int
	cft := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/index.json":
			_ = json.NewEncoder(w).Encode(map[string]any{"milestones": map[string]any{
				"158": map[string]any{"version": "158.0.8127.93", "downloads": map[string]any{"chromedriver": []map[string]string{
					{"platform": "mac-arm64", "url": "http://" + r.Host + "/mac.zip"},
					{"platform": "linux64", "url": "http://" + r.Host + "/linux64.zip"},
				}}},
			}})
		case "/linux64.zip":
			downloads++
			_, _ = w.Write(zipped.Bytes())
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(cft.Close)
	h := newWebDriverHarness(t, cft.URL+"/index.json")

	wd := func(method, path, user string, body any) *httptest.ResponseRecorder {
		return h.do(method, "/wd/hub"+path, user, "", body)
	}
	var created struct {
		Value struct {
			SessionID    string         `json:"sessionId"`
			Capabilities map[string]any `json:"capabilities"`
		} `json:"value"`
	}
	rec := wd(http.MethodPost, "/session", "ada", map[string]any{"capabilities": map[string]any{
		"alwaysMatch": map[string]any{"browserName": "chrome", "holtdroid:options": map[string]any{"build": "stable"}},
		"firstMatch":  []any{map[string]any{"goog:chromeOptions": map[string]any{"args": []string{"--incognito"}}}},
	}})
	if rec.Code != http.StatusOK {
		t.Fatalf("new session: %d %s", rec.Code, rec.Body)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	sid := created.Value.SessionID
	id, ok := parseWDID(sid)
	if !ok || id.provider != "fake" || created.Value.Capabilities["browserName"] != "chrome" || created.Value.Capabilities["holtdroid:session"] == nil {
		t.Fatalf("created = %+v", created.Value)
	}
	opts, _ := created.Value.Capabilities["goog:chromeOptions"].(map[string]any)
	if opts["args"] == nil || created.Value.Capabilities["holtdroid:options"] != nil {
		t.Fatalf("capabilities sent to the device = %+v", created.Value.Capabilities)
	}

	cdp, _ := created.Value.Capabilities["se:cdp"].(string)
	_, token, ok := strings.Cut(cdp, "/wd/cdp/")
	if !ok || created.Value.Capabilities["se:cdpVersion"] != "158.0.8127.93" {
		t.Fatalf("se:cdp = %q, version %v", cdp, created.Value.Capabilities["se:cdpVersion"])
	}
	portal := httptest.NewServer(h.handler)
	t.Cleanup(portal.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(portal.URL, "http")+"/wd/cdp/"+token, nil)
	if err != nil {
		t.Fatalf("se:cdp: %v", err)
	}
	if err := ws.Write(ctx, websocket.MessageText, []byte(`{"id":7,"method":"Browser.getVersion"}`)); err != nil {
		t.Fatal(err)
	}
	if _, msg, err := ws.Read(ctx); err != nil || !strings.Contains(string(msg), `"id":7`) {
		t.Fatalf("se:cdp answer %s, %v", msg, err)
	}
	_ = ws.Close(websocket.StatusNormalClosure, "")
	if rec := h.do(http.MethodGet, "/wd/cdp/"+token+"x", "", "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("tampered se:cdp: %d", rec.Code)
	}

	if rec := wd(http.MethodPost, "/session/"+sid+"/url", "ada", map[string]string{"url": "https://example.com/"}); rec.Code != http.StatusOK {
		t.Fatalf("navigate: %d %s", rec.Code, rec.Body)
	}
	if got := decode[struct{ Value string }](t, wd(http.MethodGet, "/session/"+sid+"/url", "ada", nil)).Value; got != "https://example.com/" {
		t.Fatalf("url = %q", got)
	}
	if rec := wd(http.MethodGet, "/session/"+sid+"/url", "bob", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("someone else's session: %d", rec.Code)
	}
	if rec := h.do(http.MethodGet, "/s/fake/"+id.id+"/webdriver/session/"+id.driver+"/url", "ada", "", nil); rec.Code != http.StatusForbidden {
		t.Fatalf("WebDriver through the session proxy: %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	h.internal.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/internal/chromedriver/158", nil))
	if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), zipped.Bytes()) {
		t.Fatalf("chromedriver: %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.internal.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/internal/chromedriver/158", nil))
	if rec.Code != http.StatusOK || downloads != 1 {
		t.Fatalf("chromedriver again: %d, %d downloads", rec.Code, downloads)
	}
	rec = httptest.NewRecorder()
	h.internal.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/internal/chromedriver/99", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown milestone: %d", rec.Code)
	}

	if rec := wd(http.MethodDelete, "/session/"+sid, "ada", nil); rec.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	if _, err := h.provider.Get(context.Background(), id.id); err == nil {
		t.Fatal("the device is still there after quit")
	}
	if rec := h.do(http.MethodGet, "/wd/cdp/"+token, "", "", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("se:cdp after quit: %d", rec.Code)
	}
	if rec := wd(http.MethodGet, "/session/"+sid+"/url", "ada", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("after quit: %d", rec.Code)
	}
	if ev := h.events(id.id); len(ev) != 2 || !strings.HasPrefix(ev[0], "session.launch|ok|ada|chromium/chromium-158.apk") || !strings.HasPrefix(ev[1], "session.stop|ok") {
		t.Fatalf("session events = %v", ev)
	}

	rec = wd(http.MethodPost, "/session", "ada", map[string]any{"capabilities": map[string]any{"alwaysMatch": map[string]any{"browserName": "firefox"}}})
	var bad struct{ Value struct{ Error string } }
	_ = json.NewDecoder(io.Reader(rec.Body)).Decode(&bad)
	if rec.Code != http.StatusInternalServerError || bad.Value.Error != "session not created" {
		t.Fatalf("firefox: %d %+v", rec.Code, bad)
	}
	if rec := wd(http.MethodGet, "/status", "ada", nil); rec.Code != http.StatusOK {
		t.Fatalf("status: %d", rec.Code)
	}
}

func TestWebDriverTargets(t *testing.T) {
	h := newWebDriverHarness(t, "")
	newSession := func(opts map[string]any) (*httptest.ResponseRecorder, wdID) {
		rec := h.do(http.MethodPost, "/wd/hub/session", "ada", "", map[string]any{"capabilities": map[string]any{
			"alwaysMatch": map[string]any{"holtdroid:options": opts},
		}})
		var v struct{ Value struct{ SessionID string } }
		_ = json.Unmarshal(rec.Body.Bytes(), &v)
		id, _ := parseWDID(v.Value.SessionID)
		return rec, id
	}

	rec, id := newSession(map[string]any{
		"target": "webview", "url": "https://example.com/", "preset": "unlocked", "webviewSettings": map[string]any{"ssl": "ignore", "keepScreenOn": true},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("webview: %d %s", rec.Code, rec.Body)
	}
	start, _ := h.provider.LastWebDriverStart(id.id)
	sess, _ := h.provider.Get(context.Background(), id.id)
	if start.Target != contract.WebDriverWebView || start.Open == nil || start.Open.URL != "https://example.com/" || start.Open.Preset != "unlocked" ||
		start.Open.Settings["keepScreenOn"] != "true" || !strings.Contains(sess.ArtifactRef, "holtdroid-webview-0.5.10.apk") {
		t.Fatalf("webview start = %+v %+v, artifact %s", start, start.Open, sess.ArtifactRef)
	}

	if rec, _ := newSession(map[string]any{"target": "app"}); rec.Code != http.StatusBadRequest {
		t.Fatalf("app without an artifact: %d %s", rec.Code, rec.Body)
	}
	rec, id = newSession(map[string]any{"target": "app", "source": "local", "artifact": encodeID("hello.apk"), "process": "com.example:web", "url": "example://open"})
	if rec.Code != http.StatusOK {
		t.Fatalf("app: %d %s", rec.Code, rec.Body)
	}
	if start, _ := h.provider.LastWebDriverStart(id.id); start.Target != contract.WebDriverApp || start.Process != "com.example:web" || start.Open != nil || start.Link != "example://open" {
		t.Fatalf("app start = %+v", start)
	}
	if rec, _ := newSession(map[string]any{"target": "firefox"}); rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown target: %d", rec.Code)
	}
}

func TestWebDriverExtensions(t *testing.T) {
	h := newWebDriverHarness(t, "")
	rec := h.do(http.MethodPost, "/wd/hub/session", "ada", "", map[string]any{"capabilities": map[string]any{
		"alwaysMatch": map[string]any{"holtdroid:options": map[string]any{
			"name": "seats are taken", "network": "lte-good", "device": map[string]any{"darkMode": true},
			"dns": map[string]any{"ttlMode": "keep", "rewrites": []map[string]any{{"pattern": "api.example.com", "kind": "nxdomain", "ttl": 60, "enabled": true}}},
		}},
	}})
	if rec.Code != http.StatusOK {
		t.Fatalf("new session: %d %s", rec.Code, rec.Body)
	}
	var created struct{ Value struct{ SessionID string } }
	_ = json.Unmarshal(rec.Body.Bytes(), &created)
	ext := func(method, name string, body any) *httptest.ResponseRecorder {
		return h.do(method, "/wd/hub/session/"+created.Value.SessionID+"/holtdroid/"+name, "ada", "", body)
	}

	device := decode[contract.DeviceState](t, ext(http.MethodGet, "device", nil))
	if !device.DarkMode || device.NetworkProfile != "lte-good" {
		t.Fatalf("launch-time device settings: dark %v, network %v", device.DarkMode, device.NetworkProfile)
	}
	if dns := decode[contract.DNSState](t, ext(http.MethodGet, "dns", nil)); len(dns.Settings.Rewrites) != 1 {
		t.Fatalf("launch-time DNS = %+v", dns.Settings)
	}
	if !strings.Contains(h.audit.String(), `"name":"seats are taken"`) {
		t.Fatal("the launch audit has no name")
	}

	if rec := ext(http.MethodPut, "network/location", map[string]string{"location": "pl"}); rec.Code != http.StatusOK {
		t.Fatalf("location: %d %s", rec.Code, rec.Body)
	}
	if n := decode[contract.Network](t, ext(http.MethodGet, "network", nil)); n.Location != "pl" {
		t.Fatalf("network = %+v", n)
	}
	if !strings.Contains(h.audit.String(), `"action":"session.location"`) {
		t.Fatal("the location change was not audited")
	}
	if d := decode[contract.DeviceState](t, ext(http.MethodPatch, "device", map[string]any{"networkProfile": "subway"})); d.NetworkProfile != "subway" {
		t.Fatalf("network conditions = %v", d.NetworkProfile)
	}
	l := decode[contract.DNSLog](t, ext(http.MethodGet, "dns/log?after=1000000", nil))
	if l.Items == nil || l.Last != 1000000 {
		t.Fatalf("dns log = %+v", l)
	}
	if c := decode[WebDriverConnections](t, ext(http.MethodGet, "connections?since=2026-01-01T00:00:00Z", nil)); c.Items == nil || c.Addresses == nil {
		t.Fatalf("connections = %+v", c)
	}
	id, _ := parseWDID(created.Value.SessionID)
	for _, action := range []string{"clear-data", "clear-cache", "clear-webview", "restart"} {
		if rec := ext(http.MethodPost, "app/"+action, nil); rec.Code != http.StatusOK {
			t.Fatalf("app %s: %d %s", action, rec.Code, rec.Body)
		}
	}
	if got := h.provider.WebDriverAppResets(id.id); len(got) != 4 || got[0] != contract.AppClearData || got[1] != contract.AppClearCache || got[2] != contract.AppClearWebView {
		t.Fatalf("app actions = %v", got)
	}
	if rec := ext(http.MethodGet, "app/clear-data", nil); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET an app action: %d", rec.Code)
	}
	if rec := h.do(http.MethodGet, "/wd/hub/session/"+created.Value.SessionID+"/title", "ada", "", nil); rec.Code != http.StatusOK {
		t.Fatalf("the session after clearing the app: %d %s", rec.Code, rec.Body)
	}
	if rec := ext(http.MethodPost, "clipboard", map[string]string{"text": "hi"}); rec.Code != http.StatusNoContent {
		t.Fatalf("clipboard: %d %s", rec.Code, rec.Body)
	}
	for _, c := range []struct {
		method, name string
		want         int
	}{
		{http.MethodGet, "nope", http.StatusNotFound},
		{http.MethodDelete, "network", http.StatusMethodNotAllowed},
		{http.MethodGet, "markers", http.StatusMethodNotAllowed},
		{http.MethodGet, "connections?since=yesterday", http.StatusBadRequest},
	} {
		if rec := ext(c.method, c.name, nil); rec.Code != c.want {
			t.Errorf("%s %s = %d, want %d", c.method, c.name, rec.Code, c.want)
		}
	}
	if rec := h.do(http.MethodGet, "/wd/hub/session/"+created.Value.SessionID+"/holtdroid/network", "bob", "", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("someone else's extension: %d", rec.Code)
	}
}

func TestWebDriverRecording(t *testing.T) {
	h := newWebDriverHarness(t, "", func(c *Config) {
		c.Recordings.Enabled, c.Recordings.MinDuration, c.Recordings.Share = true, 0, true
		c.PublicURL = "https://android.example.com"
	})
	rec := h.do(http.MethodPost, "/wd/hub/session", "ada", "", map[string]any{"capabilities": map[string]any{
		"alwaysMatch": map[string]any{"holtdroid:options": map[string]any{"name": "LoginTest", "record": true}},
	}})
	if rec.Code != http.StatusOK {
		t.Fatalf("new session: %d %s", rec.Code, rec.Body)
	}
	var created struct {
		Value struct {
			SessionID    string         `json:"sessionId"`
			Capabilities map[string]any `json:"capabilities"`
		} `json:"value"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &created)
	link, _ := created.Value.Capabilities["holtdroid:recording"].(map[string]any)
	id, _ := link["id"].(string)
	if id == "" || link["url"] != "https://android.example.com/recordings/"+id {
		t.Fatalf("holtdroid:recording = %v", created.Value.Capabilities["holtdroid:recording"])
	}
	ext := func(method, name string, body any) *httptest.ResponseRecorder {
		return h.do(method, "/wd/hub/session/"+created.Value.SessionID+"/holtdroid/"+name, "ada", "", body)
	}
	time.Sleep(300 * time.Millisecond)
	var failed WebDriverMarker
	for _, m := range []map[string]any{
		{"kind": "start", "label": "LoginTest.wrongPassword"},
		{"kind": "fail", "label": strings.Repeat("expected <Welcome> but was <Error> ", 10)},
		{"kind": "end", "label": "LoginTest.wrongPassword"},
	} {
		rec := ext(http.MethodPost, "markers", m)
		if rec.Code != http.StatusOK {
			t.Fatalf("marker %v: %d %s", m, rec.Code, rec.Body)
		}
		if m["kind"] == "fail" {
			failed = decode[WebDriverMarker](t, rec)
		}
	}
	if rec := ext(http.MethodPost, "markers", map[string]any{"kind": "note"}); !strings.Contains(rec.Body.String(), "&marker=") {
		t.Fatalf("marker link escaped: %s", rec.Body)
	}
	if want := "https://android.example.com/recordings/" + id + "#t="; !strings.HasPrefix(failed.URL, want) ||
		!strings.HasSuffix(failed.URL, "&marker="+failed.Marker.ID) || failed.Share != "" {
		t.Fatalf("marker links = %+v", failed)
	}
	if rec := ext(http.MethodPost, "markers", map[string]any{"kind": "boom"}); rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown kind: %d", rec.Code)
	}
	got := decode[WebDriverRecording](t, ext(http.MethodGet, "recording", nil))
	if !got.Active || got.ID != id || got.Share != "" {
		t.Fatalf("recording = %+v", got)
	}
	shared := decode[WebDriverRecording](t, ext(http.MethodPost, "recording", map[string]bool{"share": true}))
	if !strings.HasPrefix(shared.Share, "https://android.example.com/r/") {
		t.Fatalf("shared = %+v", shared)
	}
	if again := decode[WebDriverRecording](t, ext(http.MethodGet, "recording", nil)); again.Share != shared.Share {
		t.Fatalf("share link changed: %+v", again)
	}
	note := decode[WebDriverMarker](t, ext(http.MethodPost, "markers", map[string]any{"kind": "note", "label": "after sharing"}))
	if !strings.HasPrefix(note.Share, shared.Share+"#t=") || note.Marker.Icon != "star" {
		t.Fatalf("marker after sharing = %+v", note)
	}

	detail := decode[RecordingDetail](t, h.do(http.MethodGet, "/api/v1/recordings/"+id, "ada", "", nil))
	var icons []string
	for _, m := range detail.Markers {
		icons = append(icons, m.Icon+":"+m.Label[:min(len(m.Label), 12)])
	}
	if strings.Join(icons, ",") != "flag:LoginTest,flag:LoginTest.wr,bug:expected <We,pin:LoginTest.wr,star:,star:after sharin" {
		t.Fatalf("markers = %v", icons)
	}
	if l := detail.Markers[2].Label; len([]rune(l)) != 120 || !strings.HasSuffix(l, "…") {
		t.Fatalf("long label = %q", l)
	}
}

func TestWebDriverNative(t *testing.T) {
	h := newWebDriverHarness(t, "")
	wd := func(method, path string, body any) *httptest.ResponseRecorder {
		return h.do(method, "/wd/hub"+path, "ada", "", body)
	}

	if rec := wd(http.MethodPost, "/session", map[string]any{"capabilities": map[string]any{
		"alwaysMatch": map[string]any{"holtdroid:options": map[string]any{"target": "native"}},
	}}); rec.Code != http.StatusBadRequest {
		t.Fatalf("native without artifact: %d %s", rec.Code, rec.Body)
	}
	if rec := wd(http.MethodPost, "/session", map[string]any{"capabilities": map[string]any{
		"alwaysMatch": map[string]any{"browserName": "chrome", "holtdroid:options": map[string]any{"target": "native", "source": "local", "artifact": encodeID("hello.apk")}},
	}}); rec.Code != http.StatusInternalServerError {
		t.Fatalf("native with browserName: %d %s", rec.Code, rec.Body)
	}

	// Auto-detect native from appium:automationName=UiAutomator2 without target.
	rec := wd(http.MethodPost, "/session", map[string]any{"capabilities": map[string]any{
		"alwaysMatch": map[string]any{
			"platformName":          "Android",
			"appium:automationName": "UiAutomator2",
			"holtdroid:options":     map[string]any{"source": "local", "artifact": encodeID("hello.apk"), "url": "example://login"},
		},
	}})
	if rec.Code != http.StatusOK {
		t.Fatalf("native session: %d %s", rec.Code, rec.Body)
	}
	var created struct {
		Value struct {
			SessionID    string         `json:"sessionId"`
			Capabilities map[string]any `json:"capabilities"`
		} `json:"value"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	sid := created.Value.SessionID
	id, ok := parseWDID(sid)
	if !ok || created.Value.Capabilities["automationName"] != "UiAutomator2" || created.Value.Capabilities["se:cdp"] != nil || created.Value.Capabilities["holtdroid:session"] == nil {
		t.Fatalf("created = %+v", created.Value)
	}
	start, _ := h.provider.LastWebDriverStart(id.id)
	if start.Target != contract.WebDriverNative || !strings.HasSuffix(start.ChromedriverURL, chromedriverPath+"{major}") || start.Link != "example://login" {
		t.Fatalf("native start = %+v", start)
	}

	if rec := wd(http.MethodGet, "/session/"+sid+"/appium/device/current_activity", nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), ".MainActivity") {
		t.Fatalf("activity: %d %s", rec.Code, rec.Body)
	}
	if rec := wd(http.MethodPost, "/session/"+sid+"/element", map[string]string{"using": "id", "value": "login_btn"}); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "el-1") {
		t.Fatalf("find: %d %s", rec.Code, rec.Body)
	}
	if rec := wd(http.MethodGet, "/session/"+sid+"/element/el-1/displayed", nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "true") {
		t.Fatalf("displayed: %d %s", rec.Code, rec.Body)
	}
	if rec := wd(http.MethodPost, "/session/"+sid+"/holtdroid/app/clear-data", nil); rec.Code != http.StatusOK {
		t.Fatalf("clear-data: %d %s", rec.Code, rec.Body)
	}
	if rec := wd(http.MethodDelete, "/session/"+sid, nil); rec.Code != http.StatusOK {
		t.Fatalf("quit: %d %s", rec.Code, rec.Body)
	}
	if _, err := h.provider.Get(context.Background(), id.id); err == nil {
		t.Fatal("device still exists after native quit")
	}
}
