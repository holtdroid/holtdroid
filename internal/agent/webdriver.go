package agent

import (
	"archive/zip"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/holtdroid/holtdroid/internal/contract"
)

const maxChromedriverZip = 64 << 20

// WebDriver runs chromedriver (chrome, webview, app) or UiAutomator2 (native)
// for the device's app: one W3C session at a time, commands proxied from the api.
type WebDriver struct {
	dev     Device
	pkg     string
	serial  string
	adb     string
	dir     string
	uia2Dir string
	hc      *http.Client
	log     *slog.Logger
	targets func(context.Context) ([]contract.DevToolsTarget, error)

	mu            sync.Mutex
	cmd           *exec.Cmd
	major         string
	addr          string
	alias         string
	session       string
	debugger      string
	native        bool
	activeContext string
	wvCmd         *exec.Cmd
	wvMajor       string
	wvAddr        string
	wvSession     string
	wvProcess     string
	u2Installed   bool
	u2Port        int
	u2            *u2Proc
	timeouts      wdTimeouts
	start         contract.WebDriverStart
}

func NewWebDriver(dev Device, pkg, serial, adb, cacheDir, uia2Dir string, hc *http.Client, log *slog.Logger) *WebDriver {
	return &WebDriver{
		dev: dev, pkg: pkg, serial: serial, adb: adb,
		dir: filepath.Join(cacheDir, "chromedriver"), uia2Dir: uia2Dir,
		hc: hc, log: log,
	}
}

// SetTargets supplies live DevTools WebView targets so native sessions can
// discover and switch to WEBVIEW_* contexts on demand.
func (w *WebDriver) SetTargets(fn func(context.Context) ([]contract.DevToolsTarget, error)) {
	w.mu.Lock()
	w.targets = fn
	w.mu.Unlock()
}

var (
	versionName    = regexp.MustCompile(`versionName=(\d+)\.`)
	webviewVersion = regexp.MustCompile(`Current WebView package \(name, version\): \([^,]+, (\d+)\.`)
)

// major is the Chromium milestone chromedriver must match: the browser's
// own for chrome, the WebView provider's for a WebView in an app.
func (w *WebDriver) milestone(ctx context.Context, target contract.WebDriverTarget) (string, error) {
	cmd, re, what := "dumpsys package "+w.pkg+" | grep -m1 versionName", versionName, w.pkg
	if target != contract.WebDriverChrome {
		cmd, re, what = "dumpsys webviewupdate | grep -m1 'Current WebView package'", webviewVersion, "the WebView provider"
	}
	out, err := w.dev.Shell(ctx, cmd)
	if err != nil {
		return "", err
	}
	m := re.FindStringSubmatch(out)
	if m == nil {
		return "", fmt.Errorf("%w: no version of %s on the device", contract.ErrInvalid, what)
	}
	return m[1], nil
}

// openCommand starts Holtdroid WebView on a page; every value is quoted for
// the device shell.
func openCommand(pkg string, o contract.WebViewOpen) string {
	args := []string{"am", "start", "-W", "-n", shellQuote(pkg + "/.MainActivity"), "--es", "url", shellQuote(o.URL)}
	if o.Preset != "" {
		args = append(args, "--es", "preset", shellQuote(o.Preset))
	}
	for _, k := range slices.Sorted(maps.Keys(o.Settings)) {
		args = append(args, "--es", shellQuote(k), shellQuote(o.Settings[k]))
	}
	return strings.Join(args, " ")
}

// Start opens the device's WebDriver session. Its id stays the one the
// client knows even when Reattach replaces chromedriver's session behind it.
func (w *WebDriver) Start(ctx context.Context, in contract.WebDriverStart) (contract.WebDriverSession, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.alias != "" {
		return contract.WebDriverSession{}, fmt.Errorf("%w: a WebDriver session is open on this device", contract.ErrBusy)
	}
	s, err := w.open(ctx, in)
	if err != nil {
		return s, err
	}
	w.alias, w.start = s.SessionID, in
	if w.native {
		w.log.Info("webdriver session started", "session", w.session, "driver", "uiautomator2")
	} else {
		w.log.Info("webdriver session started", "session", w.session, "chromedriver", w.major)
	}
	return s, nil
}

// Current is what the open WebDriver session was started with.
func (w *WebDriver) Current() (contract.WebDriverStart, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.start, w.alias != ""
}

// Reattach opens a new driver session for the same WebDriver session,
// after the app was restarted or cleared.
func (w *WebDriver) Reattach(ctx context.Context) (contract.WebDriverSession, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.alias == "" {
		return contract.WebDriverSession{}, fmt.Errorf("%w: no WebDriver session is open on this device", contract.ErrInvalid)
	}
	if w.native {
		w.stopWebViewDriver()
		w.activeContext = "NATIVE_APP"
		if w.nativeReady(ctx) {
			_ = w.call(ctx, http.MethodPost, "/session/"+w.session+"/appium/reset_ax_cache", map[string]any{}, nil)
			return contract.WebDriverSession{SessionID: w.alias, Capabilities: map[string]any{"platformName": "Android", "automationName": "UiAutomator2", "appPackage": w.pkg}}, nil
		}
		w.stopNative()
	} else {
		_ = w.call(ctx, http.MethodDelete, "/session/"+w.session, nil, nil)
	}
	s, err := w.open(ctx, w.start)
	if err != nil {
		w.alias, w.session, w.debugger, w.native, w.activeContext = "", "", "", false, ""
		w.stopWebViewDriver()
		w.stopNative()
		return s, err
	}
	w.log.Info("webdriver session reattached", "session", w.alias, "driver", w.session)
	s.SessionID = w.alias
	return s, nil
}

func (w *WebDriver) open(ctx context.Context, in contract.WebDriverStart) (contract.WebDriverSession, error) {
	target := cmp.Or(in.Target, contract.WebDriverChrome)
	if target == contract.WebDriverNative {
		return w.openNative(ctx, in)
	}
	w.stopNative()
	w.native = false
	major, err := w.milestone(ctx, target)
	if err != nil {
		return contract.WebDriverSession{}, err
	}
	if err := w.ensure(ctx, major, in.ChromedriverURL); err != nil {
		return contract.WebDriverSession{}, err
	}
	if in.Open != nil {
		if _, err := w.dev.Shell(ctx, openCommand(w.pkg, *in.Open)); err != nil {
			return contract.WebDriverSession{}, err
		}
	}
	caps := maps.Clone(in.Capabilities)
	if caps == nil {
		caps = map[string]any{}
	}
	opts, _ := caps["goog:chromeOptions"].(map[string]any)
	opts = maps.Clone(opts)
	if opts == nil {
		opts = map[string]any{}
	}
	opts["androidPackage"], opts["androidDeviceSerial"] = w.pkg, w.serial
	if target != contract.WebDriverChrome {
		opts["androidUseRunningApp"], opts["androidProcess"] = true, cmp.Or(in.Process, w.pkg)
	}
	caps["goog:chromeOptions"] = opts
	var resp struct {
		Value struct {
			SessionID    string         `json:"sessionId"`
			Capabilities map[string]any `json:"capabilities"`
			Error        string         `json:"error"`
			Message      string         `json:"message"`
		} `json:"value"`
	}
	body := map[string]any{"capabilities": map[string]any{"alwaysMatch": caps, "firstMatch": []any{map[string]any{}}}}
	for attempt := range 3 {
		if err := w.call(ctx, http.MethodPost, "/session", body, &resp); err != nil {
			return contract.WebDriverSession{}, err
		}
		if resp.Value.SessionID != "" || !strings.Contains(resp.Value.Message, "chrome not reachable") {
			break
		}
		w.log.Info("webdriver: chrome not reachable, trying again", "attempt", attempt+1)
	}
	if resp.Value.SessionID == "" {
		return contract.WebDriverSession{}, fmt.Errorf("%w: chromedriver: %s", contract.ErrInvalid, strings.ReplaceAll(resp.Value.Message[:min(len(resp.Value.Message), 600)], "\n", " "))
	}
	w.session, w.debugger = resp.Value.SessionID, ""
	if o, ok := resp.Value.Capabilities["goog:chromeOptions"].(map[string]any); ok {
		w.debugger, _ = o["debuggerAddress"].(string)
	}
	return contract.WebDriverSession{SessionID: resp.Value.SessionID, Capabilities: resp.Value.Capabilities}, nil
}

func (w *WebDriver) Stop(ctx context.Context) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.alias == "" {
		return nil
	}
	w.stopWebViewDriver()
	err := w.call(ctx, http.MethodDelete, "/session/"+w.session, nil, nil)
	if w.native {
		w.stopNative()
	}
	w.alias, w.session, w.debugger, w.native, w.activeContext = "", "", "", false, ""
	return err
}

func (w *WebDriver) stopWebViewDriver() {
	if w.wvAddr != "" && w.wvSession != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = w.callAddr(ctx, w.wvAddr, http.MethodDelete, "/session/"+w.wvSession, nil, nil)
		cancel()
	}
	if w.wvCmd != nil && w.wvCmd.Process != nil {
		_ = w.wvCmd.Process.Kill()
	}
	w.wvCmd, w.wvMajor, w.wvAddr, w.wvSession, w.wvProcess = nil, "", "", "", ""
	if w.native {
		w.debugger = ""
	}
}

// ServeHTTP proxies /webdriver/… to chromedriver or UiAutomator2; a DELETE of
// the session frees the device for the next one.
func (w *WebDriver) ServeHTTP(rw http.ResponseWriter, r *http.Request) {
	w.mu.Lock()
	addr, alias, session, debugger, native := w.addr, w.alias, w.session, w.debugger, w.native
	w.mu.Unlock()
	rest := strings.TrimPrefix(r.URL.Path, contract.AgentWebDriverPath)
	if alias != "" && debugger != "" && rest == "/cdp/"+alias {
		w.serveCDP(rw, r, debugger)
		return
	}
	tail, ok := strings.CutPrefix(rest, "/session/"+alias)
	if addr == "" || alias == "" || !ok || (tail != "" && !strings.HasPrefix(tail, "/")) {
		rw.Header().Set("Content-Type", "application/json")
		rw.WriteHeader(http.StatusNotFound)
		_, _ = rw.Write([]byte(`{"value":{"error":"invalid session id","message":"no such WebDriver session on this device","stacktrace":""}}`))
		return
	}
	if r.Method == http.MethodDelete && tail == "" {
		_ = w.Stop(r.Context())
		rw.Header().Set("Content-Type", "application/json")
		_, _ = rw.Write([]byte(`{"value":null}`))
		return
	}
	if native {
		w.serveNative(rw, r, addr, session, tail)
		return
	}
	rp := &httputil.ReverseProxy{Rewrite: func(pr *httputil.ProxyRequest) {
		pr.SetURL(&url.URL{Scheme: "http", Host: addr})
		pr.Out.URL.Path, pr.Out.URL.RawPath = "/session/"+session+tail, ""
		pr.Out.Host = addr
	}}
	rp.ServeHTTP(rw, r)
}

// serveCDP connects a WebSocket to the browser target of the session's
// browser, the endpoint Selenium DevTools (se:cdp) speaks to.
func (w *WebDriver) serveCDP(rw http.ResponseWriter, r *http.Request, debugger string) {
	host := strings.Replace(debugger, "localhost:", "127.0.0.1:", 1)
	var version struct {
		WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, "http://"+host+"/json/version", nil)
	if err == nil {
		var resp *http.Response
		if resp, err = http.DefaultClient.Do(req); err == nil {
			err = json.NewDecoder(resp.Body).Decode(&version)
			_ = resp.Body.Close()
		}
	}
	u, perr := url.Parse(version.WebSocketDebuggerURL)
	if err != nil || perr != nil || u.Path == "" {
		http.Error(rw, "the browser has no browser-level DevTools target", http.StatusBadGateway)
		return
	}
	rp := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(&url.URL{Scheme: "http", Host: host})
			pr.Out.URL.Path, pr.Out.URL.RawPath, pr.Out.URL.RawQuery = u.Path, "", ""
			pr.Out.Host = "localhost"
			pr.Out.Header.Del("Origin")
		},
		ErrorHandler: func(rw http.ResponseWriter, _ *http.Request, err error) {
			w.log.Warn("webdriver cdp proxy", "err", err)
			http.Error(rw, "browser DevTools unavailable", http.StatusBadGateway)
		},
	}
	rp.ServeHTTP(rw, r)
}

func (w *WebDriver) ensure(ctx context.Context, major, source string) error {
	if w.cmd != nil && w.major == major {
		return nil
	}
	if w.cmd != nil {
		_ = w.cmd.Process.Kill()
		w.cmd, w.addr = nil, ""
	}
	cmd, addr, err := w.startChromedriver(ctx, major, source)
	if err != nil {
		return err
	}
	w.cmd, w.major, w.addr = cmd, major, addr
	return nil
}

func (w *WebDriver) startChromedriver(ctx context.Context, major, source string) (*exec.Cmd, string, error) {
	bin := filepath.Join(w.dir, major, "chromedriver")
	if _, err := os.Stat(bin); err != nil {
		if source == "" {
			return nil, "", fmt.Errorf("%w: chromedriver %s not configured", contract.ErrInvalid, major)
		}
		if err := w.download(ctx, strings.ReplaceAll(source, "{major}", major), bin); err != nil {
			return nil, "", fmt.Errorf("chromedriver %s: %w", major, err)
		}
	}
	if err := os.MkdirAll(w.dir, 0o755); err != nil {
		return nil, "", err
	}
	l, err := (&net.ListenConfig{}).Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		return nil, "", err
	}
	port := l.Addr().(*net.TCPAddr).Port
	_ = l.Close()
	logPath := filepath.Join(w.dir, "chromedriver.log")
	logFile, err := os.Create(logPath)
	if err != nil {
		return nil, "", err
	}
	defer logFile.Close()
	cmd := exec.CommandContext(context.WithoutCancel(ctx), bin, "--port="+strconv.Itoa(port), "--adb-port="+cmp.Or(os.Getenv("ANDROID_ADB_SERVER_PORT"), "5037"))
	cmd.Env = append(os.Environ(), "PATH="+filepath.Dir(w.adbPath())+string(os.PathListSeparator)+os.Getenv("PATH"))
	cmd.Stdout, cmd.Stderr = logFile, logFile
	if err := cmd.Start(); err != nil {
		return nil, "", err
	}
	go func() { _ = cmd.Wait() }()
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	deadline := time.Now().Add(15 * time.Second)
	for {
		var st struct {
			Value struct {
				Ready bool `json:"ready"`
			} `json:"value"`
		}
		if err := w.callAddr(ctx, addr, http.MethodGet, "/status", nil, &st); err == nil && st.Value.Ready {
			return cmd, addr, nil
		}
		if time.Now().After(deadline) {
			_ = cmd.Process.Kill()
			out, _ := os.ReadFile(logPath)
			return nil, "", fmt.Errorf("chromedriver did not start: %s", bytes.TrimSpace(out[max(0, len(out)-500):]))
		}
		select {
		case <-ctx.Done():
			_ = cmd.Process.Kill()
			return nil, "", ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
}

func (w *WebDriver) adbPath() string {
	if p, err := exec.LookPath(w.adb); err == nil {
		return p
	}
	return w.adb
}

func (w *WebDriver) download(ctx context.Context, src, bin string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, src, nil)
	if err != nil {
		return err
	}
	resp, err := w.hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		if resp.StatusCode == http.StatusNotFound {
			return fmt.Errorf("%w: %s", contract.ErrInvalid, bytes.TrimSpace(msg))
		}
		return fmt.Errorf("download: %s", resp.Status)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxChromedriverZip+1))
	if err != nil {
		return err
	}
	if len(raw) > maxChromedriverZip {
		return errors.New("download: too large")
	}
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return err
	}
	for _, f := range zr.File {
		if path.Base(f.Name) != "chromedriver" || f.FileInfo().IsDir() {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		defer rc.Close()
		if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
			return err
		}
		tmp := bin + ".tmp"
		out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, io.LimitReader(rc, maxChromedriverZip*4)); err != nil {
			_ = out.Close()
			return err
		}
		if err := out.Close(); err != nil {
			return err
		}
		return os.Rename(tmp, bin)
	}
	return errors.New("no chromedriver in the archive")
}

func (w *WebDriver) call(ctx context.Context, method, p string, in, out any) error {
	return w.callAddr(ctx, w.addr, method, p, in, out)
}

func (w *WebDriver) callAddr(ctx context.Context, addr, method, p string, in, out any) error {
	var body io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://"+addr+p, body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if out == nil {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}
