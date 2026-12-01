package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/holtdroid/holtdroid/internal/contract"
)

func TestTranslateLocator(t *testing.T) {
	for _, c := range []struct {
		inStrat, inSel, wantStrat, wantSel string
	}{
		{"id", "com.example:id/btn", "id", "com.example:id/btn"},
		{"accessibility id", "Login", "accessibility id", "Login"},
		{"xpath", "//android.widget.Button", "xpath", "//android.widget.Button"},
		{"-android uiautomator", `new UiSelector().text("Sign in")`, "-android uiautomator", `new UiSelector().text("Sign in")`},
		{"tag name", "android.widget.EditText", "class name", "android.widget.EditText"},
		{"name", "Login", "accessibility id", "Login"},
		{"css selector", `#com\.example\:id\/login_btn`, "id", "com.example:id/login_btn"},
		{"css selector", `.android\.widget\.Button`, "class name", "android.widget.Button"},
		{"css selector", `[id="login_btn"]`, "id", "login_btn"},
		{"css selector", `*[name='Sign in']`, "accessibility id", "Sign in"},
	} {
		gotStrat, gotSel := translateLocator(c.inStrat, c.inSel)
		if gotStrat != c.wantStrat || gotSel != c.wantSel {
			t.Errorf("translateLocator(%q, %q) = (%q, %q), want (%q, %q)", c.inStrat, c.inSel, gotStrat, gotSel, c.wantStrat, c.wantSel)
		}
	}
}

func TestParseFocusedComponent(t *testing.T) {
	for _, c := range []struct {
		out, wantPkg, wantAct string
	}{
		{
			"  mCurrentFocus=Window{1234 u0 com.example.app/com.example.app.ui.LoginActivity}",
			"com.example.app", ".ui.LoginActivity",
		},
		{
			"  mFocusedApp=ActivityRecord{abc u0 com.example.app/.SplashActivity t12}",
			"com.example.app", ".SplashActivity",
		},
		{
			"  topResumedActivity=ActivityRecord{def u0 com.other/org.third.AuthActivity t8}",
			"com.other", "org.third.AuthActivity",
		},
		{"no focus here", "", ""},
	} {
		pkg, act := parseFocusedComponent(c.out)
		if pkg != c.wantPkg || act != c.wantAct {
			t.Errorf("parseFocusedComponent(%q) = (%q, %q), want (%q, %q)", c.out, pkg, act, c.wantPkg, c.wantAct)
		}
	}
}

func TestExtractAppiumSetting(t *testing.T) {
	for _, c := range []struct {
		key, want string
		ok        bool
	}{
		{"appium:settings[waitForIdleTimeout]", "waitForIdleTimeout", true},
		{"settings[mapTestTagToResourceId]", "mapTestTagToResourceId", true},
		{"appium:settings[]", "", false},
		{"appium:automationName", "", false},
	} {
		got, ok := extractAppiumSetting(c.key)
		if got != c.want || ok != c.ok {
			t.Errorf("extractAppiumSetting(%q) = (%q, %v), want (%q, %v)", c.key, got, ok, c.want, c.ok)
		}
	}
}

type nativeTestDevice struct {
	mu           sync.Mutex
	installed    []string
	shells       []string
	runCmd       string
	forwardPort  int
	removedPorts []int
	shellOut     func(cmd string) string
}

func (d *nativeTestDevice) Shell(_ context.Context, cmd string) (string, error) {
	d.mu.Lock()
	d.shells = append(d.shells, cmd)
	fn := d.shellOut
	d.mu.Unlock()
	if fn != nil {
		return fn(cmd), nil
	}
	return "", nil
}

func (d *nativeTestDevice) Install(_ context.Context, apk string) error {
	d.mu.Lock()
	d.installed = append(d.installed, filepath.Base(apk))
	d.mu.Unlock()
	return nil
}

func (d *nativeTestDevice) InstallABI(ctx context.Context, apk, _ string) error {
	return d.Install(ctx, apk)
}

func (d *nativeTestDevice) Push(context.Context, string, string) error   { return nil }
func (d *nativeTestDevice) Forward(context.Context, string) (int, error) { return 0, nil }
func (d *nativeTestDevice) Reverse(context.Context, int, int) error      { return nil }
func (d *nativeTestDevice) RemoveReverse(context.Context, int) error     { return nil }
func (d *nativeTestDevice) Screencap(context.Context) ([]byte, error)    { return nil, nil }
func (d *nativeTestDevice) ForwardTo(_ context.Context, _ string) (int, error) {
	return d.forwardPort, nil
}

func (d *nativeTestDevice) RemoveForward(_ context.Context, port int) error {
	d.mu.Lock()
	d.removedPorts = append(d.removedPorts, port)
	d.mu.Unlock()
	return nil
}

func (d *nativeTestDevice) Run(ctx context.Context, cmd string) error {
	d.mu.Lock()
	d.runCmd = cmd
	d.mu.Unlock()
	<-ctx.Done()
	return nil
}

func TestNativeWebDriverFlow(t *testing.T) {
	var (
		mu             sync.Mutex
		gotSettings    map[string]any
		gotFind        []map[string]string
		gotSendKeys    map[string]any
		gotGesture     map[string]any
		gotResetCache  bool
		deletedSession bool
		findAttempts   atomic.Int32
	)
	u2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/status":
			_, _ = w.Write([]byte(`{"value":{"ready":true}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/session":
			_, _ = w.Write([]byte(`{"sessionId":"u2-1","value":{"sessionId":"u2-1","capabilities":{"platformName":"Android"}}}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/session/u2-1":
			mu.Lock()
			deletedSession = true
			mu.Unlock()
			_, _ = w.Write([]byte(`{"value":null}`))
		case r.Method == http.MethodPost && r.URL.Path == "/session/u2-1/appium/settings":
			var body struct {
				Settings map[string]any `json:"settings"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			gotSettings = body.Settings
			mu.Unlock()
			_, _ = w.Write([]byte(`{"value":null}`))
		case r.Method == http.MethodPost && r.URL.Path == "/session/u2-1/appium/reset_ax_cache":
			mu.Lock()
			gotResetCache = true
			mu.Unlock()
			_, _ = w.Write([]byte(`{"value":null}`))
		case r.Method == http.MethodPost && r.URL.Path == "/session/u2-1/element":
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			gotFind = append(gotFind, body)
			mu.Unlock()
			if body["selector"] == "delayed_btn" && findAttempts.Add(1) < 2 {
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"value":{"error":"no such element","message":"not yet"}}`))
				return
			}
			_, _ = w.Write([]byte(`{"value":{"element-6066-11e4-a52e-4f735466cecf":"elem-42","ELEMENT":"elem-42"}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/session/u2-1/element/elem-42/attribute/displayed":
			_, _ = w.Write([]byte(`{"value":"true"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/session/u2-1/element/elem-42/attribute/enabled":
			_, _ = w.Write([]byte(`{"value":"false"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/session/u2-1/element/elem-42/attribute/text":
			_, _ = w.Write([]byte(`{"value":"Sign in"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/session/u2-1/element/elem-42/value":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			gotSendKeys = body
			mu.Unlock()
			_, _ = w.Write([]byte(`{"value":null}`))
		case r.Method == http.MethodGet && r.URL.Path == "/session/u2-1/window/current/size":
			_, _ = w.Write([]byte(`{"value":{"width":1080,"height":2400}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/session/u2-1/appium/gestures/swipe":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			gotGesture = body
			mu.Unlock()
			_, _ = w.Write([]byte(`{"value":null}`))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"value":{"error":"unknown command","message":"` + r.URL.Path + `"}}`))
		}
	}))
	t.Cleanup(u2.Close)

	u, _ := url.Parse(u2.URL)
	port, _ := strconv.Atoi(u.Port())

	apkDir := t.TempDir()
	for _, f := range []string{"uiautomator2-server.apk", "uiautomator2-server-test.apk"} {
		if err := os.WriteFile(filepath.Join(apkDir, f), []byte("apk"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	dev := &nativeTestDevice{
		forwardPort: port,
		shellOut: func(cmd string) string {
			switch {
			case strings.Contains(cmd, "ro.build.version.release"):
				return "15\n"
			case strings.Contains(cmd, "mCurrentFocus"):
				return "  mCurrentFocus=Window{1 u0 com.example.app/.LoginActivity}\n"
			case strings.Contains(cmd, "mInputShown"):
				return "  mInputShown=true\n"
			case strings.Contains(cmd, "pidof"):
				return "3\n"
			default:
				return ""
			}
		},
	}

	wd := NewWebDriver(dev, "com.example.app", "127.0.0.1:5555", "adb", t.TempDir(), apkDir, http.DefaultClient, slog.New(slog.DiscardHandler))
	sess, err := wd.Start(context.Background(), contract.WebDriverStart{
		Target: contract.WebDriverNative,
		Capabilities: map[string]any{
			"appium:disableWindowAnimation":           true,
			"appium:settings[mapTestTagToResourceId]": true,
		},
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if sess.SessionID != "u2-1" || sess.Capabilities["platformName"] != "Android" || sess.Capabilities["automationName"] != "UiAutomator2" ||
		sess.Capabilities["appPackage"] != "com.example.app" || sess.Capabilities["platformVersion"] != "15" {
		t.Fatalf("session = %+v", sess)
	}
	if !slices.Equal(dev.installed, []string{"uiautomator2-server.apk", "uiautomator2-server-test.apk"}) {
		t.Fatalf("installed = %v", dev.installed)
	}
	if !strings.Contains(dev.runCmd, "--no-window-animation") || !strings.Contains(dev.runCmd, u2Runner) {
		t.Fatalf("runCmd = %q", dev.runCmd)
	}
	mu.Lock()
	if gotSettings["waitForIdleTimeout"] != float64(0) || gotSettings["waitForSelectorTimeout"] != float64(0) || gotSettings["mapTestTagToResourceId"] != true {
		t.Fatalf("settings = %+v", gotSettings)
	}
	mu.Unlock()

	do := func(method, path string, body any) *httptest.ResponseRecorder {
		var r io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			r = bytes.NewReader(b)
		}
		rec := httptest.NewRecorder()
		wd.ServeHTTP(rec, httptest.NewRequest(method, contract.AgentWebDriverPath+"/session/u2-1"+path, r))
		return rec
	}

	// W3C find element (including Selenium CSS-escaped ID and child element)
	if rec := do(http.MethodPost, "/element", map[string]string{"using": "css selector", "value": `#com\.example\.app\:id\/login_btn`}); rec.Code != http.StatusOK {
		t.Fatalf("find: %d %s", rec.Code, rec.Body)
	}
	if rec := do(http.MethodPost, "/element/elem-42/element", map[string]string{"using": "accessibility id", "value": "Submit"}); rec.Code != http.StatusOK {
		t.Fatalf("child find: %d %s", rec.Code, rec.Body)
	}
	mu.Lock()
	if len(gotFind) != 2 || gotFind[0]["strategy"] != "id" || gotFind[0]["selector"] != "com.example.app:id/login_btn" ||
		gotFind[1]["context"] != "elem-42" || gotFind[1]["strategy"] != "accessibility id" {
		t.Fatalf("find payloads = %+v", gotFind)
	}
	mu.Unlock()

	// Implicit timeout retry
	if rec := do(http.MethodPost, "/timeouts", map[string]int{"implicit": 1000}); rec.Code != http.StatusOK {
		t.Fatalf("set timeouts: %d %s", rec.Code, rec.Body)
	}
	if rec := do(http.MethodPost, "/element", map[string]string{"using": "id", "value": "delayed_btn"}); rec.Code != http.StatusOK {
		t.Fatalf("implicit wait find: %d %s", rec.Code, rec.Body)
	}
	if findAttempts.Load() != 2 {
		t.Fatalf("findAttempts = %d, want 2", findAttempts.Load())
	}

	// Element state & properties & sendKeys
	var boolResp struct{ Value bool }
	if rec := do(http.MethodGet, "/element/elem-42/displayed", nil); rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &boolResp) != nil || !boolResp.Value {
		t.Fatalf("displayed: %d %s", rec.Code, rec.Body)
	}
	if rec := do(http.MethodGet, "/element/elem-42/enabled", nil); rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &boolResp) != nil || boolResp.Value {
		t.Fatalf("enabled: %d %s", rec.Code, rec.Body)
	}
	if rec := do(http.MethodGet, "/element/elem-42/property/text", nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"Sign in"`) {
		t.Fatalf("property: %d %s", rec.Code, rec.Body)
	}
	if rec := do(http.MethodPost, "/element/elem-42/value", map[string]any{"value": []string{"hi", "!"}}); rec.Code != http.StatusOK {
		t.Fatalf("sendKeys: %d %s", rec.Code, rec.Body)
	}
	mu.Lock()
	if gotSendKeys["text"] != "hi!" {
		t.Fatalf("sendKeys = %+v", gotSendKeys)
	}
	mu.Unlock()

	// Window rect, actions release, contexts, activity/package, keyboard, app state
	if rec := do(http.MethodGet, "/window/rect", nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"width":1080`) {
		t.Fatalf("window rect: %d %s", rec.Code, rec.Body)
	}
	if rec := do(http.MethodDelete, "/actions", nil); rec.Code != http.StatusOK {
		t.Fatalf("release actions: %d", rec.Code)
	}
	if rec := do(http.MethodGet, "/appium/device/current_activity", nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `".LoginActivity"`) {
		t.Fatalf("activity: %d %s", rec.Code, rec.Body)
	}
	if rec := do(http.MethodGet, "/appium/device/current_package", nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"com.example.app"`) {
		t.Fatalf("package: %d %s", rec.Code, rec.Body)
	}
	if rec := do(http.MethodPost, "/appium/device/app_state", map[string]string{"appId": "com.example.app"}); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `:4`) {
		t.Fatalf("app_state: %d %s", rec.Code, rec.Body)
	}

	// Standard Selenium W3C execute/sync atoms (isDisplayed, getAttribute, getPageSource, scrollIntoView)
	if rec := do(http.MethodPost, "/execute/sync", map[string]any{
		"script": "/* isDisplayed */return (function isShownElement(e){}).apply(null, arguments);",
		"args":   []any{map[string]any{w3cElementKey: "elem-42"}},
	}); rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &boolResp) != nil || !boolResp.Value {
		t.Fatalf("W3C isDisplayed atom: %d %s", rec.Code, rec.Body)
	}
	if rec := do(http.MethodPost, "/execute/sync", map[string]any{
		"script": "/* getAttribute */return (function(e,a){}).apply(null, arguments);",
		"args":   []any{map[string]any{w3cElementKey: "elem-42"}, "text"},
	}); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"Sign in"`) {
		t.Fatalf("W3C getAttribute atom: %d %s", rec.Code, rec.Body)
	}

	// mobile:* execute/sync
	if rec := do(http.MethodPost, "/execute/sync", map[string]any{
		"script": "mobile: swipeGesture",
		"args":   []any{map[string]any{"elementId": "elem-42", "direction": "up", "percent": 0.5}},
	}); rec.Code != http.StatusOK {
		t.Fatalf("swipeGesture: %d %s", rec.Code, rec.Body)
	}
	mu.Lock()
	if gotGesture["direction"] != "up" || gotGesture["elementId"] != "elem-42" {
		t.Fatalf("gesture = %+v", gotGesture)
	}
	mu.Unlock()

	if rec := do(http.MethodPost, "/execute/sync", map[string]any{
		"script": "mobile: deepLink",
		"args":   []any{map[string]any{"url": "example://login"}},
	}); rec.Code != http.StatusOK {
		t.Fatalf("deepLink: %d %s", rec.Code, rec.Body)
	}

	// Reattach keeps instrumentation alive and resets accessibility cache
	if _, err := wd.Reattach(context.Background()); err != nil {
		t.Fatalf("Reattach: %v", err)
	}
	mu.Lock()
	if !gotResetCache || deletedSession {
		t.Fatalf("Reattach resetCache=%v deletedSession=%v", gotResetCache, deletedSession)
	}
	mu.Unlock()

	// Stop cleans up session and forward
	if err := wd.Stop(context.Background()); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	mu.Lock()
	if !deletedSession {
		t.Fatal("Stop did not delete upstream session")
	}
	mu.Unlock()
	if !slices.Contains(dev.removedPorts, port) {
		t.Fatalf("Stop did not remove forward %d: %v", port, dev.removedPorts)
	}
}

func TestNativeWebViewContextSwitching(t *testing.T) {
	apkDir := t.TempDir()
	for _, f := range []string{"uiautomator2-server.apk", "uiautomator2-server-test.apk"} {
		if err := os.WriteFile(filepath.Join(apkDir, f), []byte("apk"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	var (
		mu            sync.Mutex
		deletedWV     bool
		wvCreated     int
		gotChromeOpts map[string]any
		gotWVRequests []string
		gotNativeURLs int
	)
	u2Srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/status":
			_, _ = io.WriteString(w, `{"value":{"ready":true}}`)
		case r.Method == http.MethodPost && r.URL.Path == "/session":
			_, _ = io.WriteString(w, `{"sessionId":"u2-1","value":{"sessionId":"u2-1","capabilities":{"platformName":"Android"}}}`)
		case r.Method == http.MethodPost && r.URL.Path == "/session/u2-1/appium/settings":
			_, _ = io.WriteString(w, `{"value":null}`)
		case r.Method == http.MethodPost && r.URL.Path == "/session/u2-1/appium/reset_ax_cache":
			_, _ = io.WriteString(w, `{"value":null}`)
		case r.Method == http.MethodGet && r.URL.Path == "/session/u2-1/url":
			mu.Lock()
			gotNativeURLs++
			mu.Unlock()
			_, _ = io.WriteString(w, `{"value":""}`)
		case r.Method == http.MethodDelete && r.URL.Path == "/session/u2-1":
			_, _ = io.WriteString(w, `{"value":null}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"value":{"error":"unknown command"}}`)
		}
	}))
	defer u2Srv.Close()

	wvSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/session":
			var body struct {
				Capabilities struct {
					AlwaysMatch map[string]any `json:"alwaysMatch"`
				} `json:"capabilities"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			wvCreated++
			gotChromeOpts, _ = body.Capabilities.AlwaysMatch["goog:chromeOptions"].(map[string]any)
			mu.Unlock()
			_, _ = io.WriteString(w, `{"value":{"sessionId":"cd-1","capabilities":{"browserName":"webview","goog:chromeOptions":{"debuggerAddress":"localhost:9222"}}}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/session/cd-1/title":
			mu.Lock()
			gotWVRequests = append(gotWVRequests, "GET /title")
			mu.Unlock()
			_, _ = io.WriteString(w, `{"value":"Game Page"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/session/cd-1/url":
			_, _ = io.WriteString(w, `{"value":"https://game.example.com/"}`)
		case r.Method == http.MethodPost && r.URL.Path == "/session/cd-1/timeouts":
			_, _ = io.WriteString(w, `{"value":null}`)
		case r.Method == http.MethodDelete && r.URL.Path == "/session/cd-1":
			mu.Lock()
			deletedWV = true
			mu.Unlock()
			_, _ = io.WriteString(w, `{"value":null}`)
		default:
			mu.Lock()
			gotWVRequests = append(gotWVRequests, r.Method+" "+r.URL.Path)
			mu.Unlock()
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"value":{"error":"unknown command"}}`)
		}
	}))
	defer wvSrv.Close()

	u, _ := url.Parse(u2Srv.URL)
	_, ps, _ := net.SplitHostPort(u.Host)
	port, _ := strconv.Atoi(ps)

	dev := &nativeTestDevice{
		forwardPort: port,
		shellOut: func(cmd string) string {
			switch {
			case strings.Contains(cmd, "dumpsys webviewupdate"):
				return "  Current WebView package (name, version): (com.google.android.webview, 159.0.8154.33)\n"
			case strings.Contains(cmd, "mCurrentFocus"):
				return "  mCurrentFocus=Window{1 u0 com.example.app/.GameActivity}\n"
			case strings.Contains(cmd, "pidof"):
				return "3\n"
			default:
				return ""
			}
		},
	}

	wd := NewWebDriver(dev, "com.example.app", "127.0.0.1:5555", "adb", t.TempDir(), apkDir, http.DefaultClient, slog.New(slog.DiscardHandler))
	targets := []contract.DevToolsTarget{
		{Socket: "chrome_devtools_remote", PID: 10, Process: "org.chromium.chrome", Type: "page", URL: "https://ignored"},
		{Socket: "webview_devtools_remote_42", PID: 42, Process: "com.example.app", Type: "page", URL: "https://game.example.com/"},
	}
	wd.SetTargets(func(context.Context) ([]contract.DevToolsTarget, error) {
		return targets, nil
	})
	if _, err := wd.Start(context.Background(), contract.WebDriverStart{Target: contract.WebDriverNative}); err != nil {
		t.Fatalf("Start: %v", err)
	}
	// Pre-bind mock chromedriver endpoint for milestone 159.
	wd.mu.Lock()
	wd.wvAddr, wd.wvMajor = strings.TrimPrefix(wvSrv.URL, "http://"), "159"
	wd.mu.Unlock()

	do := func(method, path string, body any) *httptest.ResponseRecorder {
		var r io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			r = bytes.NewReader(b)
		}
		rec := httptest.NewRecorder()
		wd.ServeHTTP(rec, httptest.NewRequest(method, contract.AgentWebDriverPath+"/session/u2-1"+path, r))
		return rec
	}

	// Context discovery returns NATIVE_APP + WebView process only (not standalone Chrome).
	if rec := do(http.MethodGet, "/contexts", nil); rec.Code != http.StatusOK ||
		strings.TrimSpace(rec.Body.String()) != `{"value":["NATIVE_APP","WEBVIEW_com.example.app"]}` {
		t.Fatalf("contexts = %d %s", rec.Code, rec.Body)
	}
	if rec := do(http.MethodGet, "/context", nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"NATIVE_APP"`) {
		t.Fatalf("initial context = %d %s", rec.Code, rec.Body)
	}
	if rec := do(http.MethodPost, "/context", map[string]string{"name": "WEBVIEW_missing"}); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"no such context"`) {
		t.Fatalf("missing context = %d %s", rec.Code, rec.Body)
	}

	// Switch to WEBVIEW_com.example.app and verify W3C commands route to chromedriver while /context and /appium stay native.
	if rec := do(http.MethodPost, "/context", map[string]string{"name": "WEBVIEW_com.example.app"}); rec.Code != http.StatusOK {
		t.Fatalf("switch to webview = %d %s", rec.Code, rec.Body)
	}
	if rec := do(http.MethodGet, "/context", nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"WEBVIEW_com.example.app"`) {
		t.Fatalf("webview context = %d %s", rec.Code, rec.Body)
	}
	if rec := do(http.MethodGet, "/title", nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"Game Page"`) {
		t.Fatalf("webview title = %d %s", rec.Code, rec.Body)
	}
	if rec := do(http.MethodGet, "/appium/device/current_package", nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"com.example.app"`) {
		t.Fatalf("appium current_package in webview = %d %s", rec.Code, rec.Body)
	}

	// Switch back to NATIVE_APP and then back again reuses existing cd-1 session.
	if rec := do(http.MethodPost, "/context", map[string]string{"name": "NATIVE_APP"}); rec.Code != http.StatusOK {
		t.Fatalf("switch to NATIVE_APP = %d %s", rec.Code, rec.Body)
	}
	if rec := do(http.MethodGet, "/url", nil); rec.Code != http.StatusOK {
		t.Fatalf("native /url = %d %s", rec.Code, rec.Body)
	}
	if rec := do(http.MethodPost, "/context", map[string]string{"name": "WEBVIEW_com.example.app"}); rec.Code != http.StatusOK {
		t.Fatalf("re-switch to webview = %d %s", rec.Code, rec.Body)
	}

	mu.Lock()
	if wvCreated != 1 || gotChromeOpts["androidProcess"] != "com.example.app" || gotChromeOpts["androidUseRunningApp"] != true {
		t.Fatalf("wvCreated=%d chromeOpts=%+v", wvCreated, gotChromeOpts)
	}
	if !slices.Contains(gotWVRequests, "GET /title") || gotNativeURLs != 1 {
		t.Fatalf("wvRequests=%v nativeURLs=%d", gotWVRequests, gotNativeURLs)
	}
	mu.Unlock()

	// Reattach tears down WebView chromedriver and resets active context to NATIVE_APP.
	if _, err := wd.Reattach(context.Background()); err != nil {
		t.Fatalf("Reattach: %v", err)
	}
	if rec := do(http.MethodGet, "/context", nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"NATIVE_APP"`) {
		t.Fatalf("context after Reattach = %d %s", rec.Code, rec.Body)
	}
	mu.Lock()
	if !deletedWV {
		t.Fatal("Reattach did not close WebView chromedriver session")
	}
	mu.Unlock()
	_ = wd.Stop(context.Background())
}
