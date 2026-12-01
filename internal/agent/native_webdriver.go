package agent

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/holtdroid/holtdroid/internal/contract"
)

const (
	u2ServerPkg     = "io.appium.uiautomator2.server"
	u2TestPkg       = "io.appium.uiautomator2.server.test"
	u2Runner        = u2TestPkg + "/androidx.test.runner.AndroidJUnitRunner"
	u2DevicePort    = 6790
	u2StartTimeout  = 30 * time.Second
	u2RetryInterval = 200 * time.Millisecond
	w3cElementKey   = "element-6066-11e4-a52e-4f735466cecf"
)

type u2Proc struct {
	cancel context.CancelFunc
	done   chan struct{}
	err    error
}

type wdTimeouts struct {
	Implicit int64 `json:"implicit"`
	PageLoad int64 `json:"pageLoad"`
	Script   int64 `json:"script"`
}

func defaultWDTimeouts() wdTimeouts {
	return wdTimeouts{PageLoad: 300_000, Script: 30_000}
}

func (w *WebDriver) openNative(ctx context.Context, in contract.WebDriverStart) (contract.WebDriverSession, error) {
	if err := w.ensureNative(ctx, in.Capabilities); err != nil {
		return contract.WebDriverSession{}, err
	}
	caps := maps.Clone(in.Capabilities)
	if caps == nil {
		caps = map[string]any{}
	}
	caps["platformName"] = "Android"
	caps["automationName"] = "UiAutomator2"
	caps["appPackage"] = w.pkg
	var resp struct {
		SessionID string `json:"sessionId"`
		Value     struct {
			SessionID    string         `json:"sessionId"`
			Capabilities map[string]any `json:"capabilities"`
			Error        string         `json:"error"`
			Message      string         `json:"message"`
		} `json:"value"`
	}
	body := map[string]any{"capabilities": map[string]any{"alwaysMatch": map[string]any{}, "firstMatch": []any{caps}}}
	if err := w.call(ctx, http.MethodPost, "/session", body, &resp); err != nil {
		return contract.WebDriverSession{}, err
	}
	sid := cmp.Or(resp.Value.SessionID, resp.SessionID)
	if sid == "" {
		msg := cmp.Or(resp.Value.Message, resp.Value.Error, "empty session id")
		return contract.WebDriverSession{}, fmt.Errorf("%w: uiautomator2: %s", contract.ErrInvalid, strings.ReplaceAll(msg[:min(len(msg), 600)], "\n", " "))
	}

	settings := map[string]any{
		"waitForIdleTimeout":     0,
		"waitForSelectorTimeout": 0,
	}
	for k, v := range in.Capabilities {
		if name, ok := extractAppiumSetting(k); ok {
			settings[name] = v
		}
	}
	if err := w.call(ctx, http.MethodPost, "/session/"+sid+"/appium/settings", map[string]any{"settings": settings}, nil); err != nil {
		w.log.Warn("uiautomator2 default settings", "err", err)
	}

	w.native, w.session, w.debugger, w.activeContext = true, sid, "", "NATIVE_APP"
	w.stopWebViewDriver()
	w.timeouts = defaultWDTimeouts()

	out := maps.Clone(in.Capabilities)
	if out == nil {
		out = map[string]any{}
	}
	maps.Copy(out, resp.Value.Capabilities)
	out["platformName"] = "Android"
	out["automationName"] = "UiAutomator2"
	out["appPackage"] = w.pkg
	out["deviceName"] = w.serial
	out["deviceUDID"] = w.serial
	if rel, err := w.dev.Shell(ctx, "getprop ro.build.version.release"); err == nil {
		if v := strings.TrimSpace(rel); v != "" {
			out["platformVersion"] = v
		}
	}
	return contract.WebDriverSession{SessionID: sid, Capabilities: out}, nil
}

func (w *WebDriver) ensureNative(ctx context.Context, caps map[string]any) error {
	if w.u2 != nil {
		select {
		case <-w.u2.done:
		default:
			if w.nativeReady(ctx) {
				return nil
			}
		}
	}
	w.stopNative()
	if w.cmd != nil {
		_ = w.cmd.Process.Kill()
		w.cmd, w.major, w.addr = nil, "", ""
	}
	serverAPK := filepath.Join(w.uia2Dir, "uiautomator2-server.apk")
	testAPK := filepath.Join(w.uia2Dir, "uiautomator2-server-test.apk")
	for _, p := range []string{serverAPK, testAPK} {
		if _, err := os.Stat(p); err != nil {
			return fmt.Errorf("%w: native WebDriver needs %s", contract.ErrInvalid, filepath.Base(p))
		}
	}
	if !w.u2Installed {
		if err := w.dev.Install(ctx, serverAPK); err != nil {
			return fmt.Errorf("install uiautomator2-server: %w", err)
		}
		if err := w.dev.Install(ctx, testAPK); err != nil {
			return fmt.Errorf("install uiautomator2-server-test: %w", err)
		}
		w.u2Installed = true
	}
	_, _ = w.dev.Shell(ctx, "am force-stop "+u2ServerPkg+"; am force-stop "+u2TestPkg+"; true")

	port, err := w.dev.ForwardTo(ctx, "tcp:"+strconv.Itoa(u2DevicePort))
	if err != nil {
		return fmt.Errorf("forward uiautomator2: %w", err)
	}
	cmd := "am instrument -w"
	if capBool(caps, "appium:disableWindowAnimation", "disableWindowAnimation") {
		cmd += " --no-window-animation"
	}
	cmd += " -e disableAnalytics true " + u2Runner

	instCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	proc := &u2Proc{cancel: cancel, done: make(chan struct{})}
	go func() {
		proc.err = w.dev.Run(instCtx, cmd)
		close(proc.done)
	}()
	w.u2, w.u2Port, w.addr = proc, port, net.JoinHostPort("127.0.0.1", strconv.Itoa(port))

	deadline := time.Now().Add(u2StartTimeout)
	for {
		if w.nativeReady(ctx) {
			return nil
		}
		select {
		case <-proc.done:
			w.stopNative()
			if proc.err != nil {
				return fmt.Errorf("uiautomator2 exited: %w", proc.err)
			}
			return errors.New("uiautomator2 exited before becoming ready")
		default:
		}
		if time.Now().After(deadline) {
			w.stopNative()
			return errors.New("uiautomator2 did not start in time")
		}
		select {
		case <-ctx.Done():
			w.stopNative()
			return ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
}

func (w *WebDriver) nativeReady(ctx context.Context) bool {
	if w.addr == "" {
		return false
	}
	rctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(rctx, http.MethodGet, "http://"+w.addr+"/status", nil)
	if err != nil {
		return false
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

func (w *WebDriver) stopNative() {
	if w.u2 != nil {
		w.u2.cancel()
		w.u2 = nil
	}
	if w.u2Port != 0 {
		if w.dev != nil {
			_ = w.dev.RemoveForward(context.Background(), w.u2Port)
		}
		w.u2Port = 0
	}
	if w.dev != nil && w.u2Installed {
		_, _ = w.dev.Shell(context.Background(), "am force-stop "+u2ServerPkg+"; am force-stop "+u2TestPkg+"; true")
	}
	if w.native {
		w.addr = ""
	}
}

func (w *WebDriver) serveNative(rw http.ResponseWriter, r *http.Request, addr, session, tail string) {
	parts := strings.Split(strings.TrimPrefix(tail, "/"), "/")
	if tail == "" {
		parts = nil
	}

	switch {
	case r.Method == http.MethodGet && tail == "/contexts":
		writeAgentWD(rw, http.StatusOK, w.nativeContexts(r.Context()))
		return
	case r.Method == http.MethodGet && tail == "/context":
		writeAgentWD(rw, http.StatusOK, w.currentNativeContext())
		return
	case r.Method == http.MethodPost && tail == "/context":
		var in struct {
			Name string `json:"name"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&in); err != nil {
			writeAgentWDError(rw, http.StatusBadRequest, "invalid argument", err.Error())
			return
		}
		if code, msg := w.switchNativeContext(r.Context(), in.Name); code != "" {
			status := http.StatusInternalServerError
			if code == "invalid argument" || code == "no such context" {
				status = http.StatusBadRequest
			}
			writeAgentWDError(rw, status, code, msg)
			return
		}
		writeAgentWD(rw, http.StatusOK, nil)
		return
	}

	wvAddr, wvSession, activeCtx := w.activeWebView()
	isAppium := len(parts) > 0 && parts[0] == "appium"
	if activeCtx != "NATIVE_APP" && wvAddr != "" && wvSession != "" && !isAppium {
		w.proxyNative(rw, r, wvAddr, "/session/"+wvSession+tail)
		return
	}

	switch {
	case r.Method == http.MethodPost && len(parts) == 1 && (parts[0] == "element" || parts[0] == "elements"):
		w.nativeFind(rw, r, addr, session, "", parts[0] == "elements")
		return
	case r.Method == http.MethodPost && len(parts) == 3 && parts[0] == "element" && (parts[2] == "element" || parts[2] == "elements"):
		w.nativeFind(rw, r, addr, session, parts[1], parts[2] == "elements")
		return
	case r.Method == http.MethodGet && len(parts) == 3 && parts[0] == "element" && (parts[2] == "displayed" || parts[2] == "enabled" || parts[2] == "selected"):
		w.nativeBoolAttr(rw, r, addr, session, parts[1], parts[2])
		return
	case r.Method == http.MethodGet && len(parts) == 4 && parts[0] == "element" && parts[2] == "property":
		w.proxyNative(rw, r, addr, "/session/"+session+"/element/"+parts[1]+"/attribute/"+parts[3])
		return
	case r.Method == http.MethodPost && len(parts) == 3 && parts[0] == "element" && parts[2] == "value":
		w.nativeSendKeys(rw, r, addr, session, parts[1])
		return
	case tail == "/timeouts":
		w.nativeTimeouts(rw, r)
		return
	case r.Method == http.MethodGet && tail == "/window/rect":
		w.nativeWindowRect(rw, r, addr, session)
		return
	case r.Method == http.MethodGet && tail == "/window":
		writeAgentWD(rw, http.StatusOK, "NATIVE_APP")
		return
	case r.Method == http.MethodGet && tail == "/window/handles":
		writeAgentWD(rw, http.StatusOK, []string{"NATIVE_APP"})
		return
	case r.Method == http.MethodDelete && tail == "/actions":
		writeAgentWD(rw, http.StatusOK, nil)
		return
	case r.Method == http.MethodPost && tail == "/url":
		var in struct {
			URL string `json:"url"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&in); err != nil || in.URL == "" {
			writeAgentWDError(rw, http.StatusBadRequest, "invalid argument", "url is required")
			return
		}
		if err := w.openDeepLink(r.Context(), in.URL, w.pkg); err != nil {
			writeAgentWDError(rw, http.StatusInternalServerError, "unknown error", err.Error())
			return
		}
		writeAgentWD(rw, http.StatusOK, nil)
		return
	case r.Method == http.MethodGet && tail == "/appium/device/current_activity":
		_, act, err := w.focusedComponent(r.Context())
		if err != nil {
			writeAgentWDError(rw, http.StatusInternalServerError, "unknown error", err.Error())
			return
		}
		writeAgentWD(rw, http.StatusOK, act)
		return
	case r.Method == http.MethodGet && tail == "/appium/device/current_package":
		pkg, _, err := w.focusedComponent(r.Context())
		if err != nil {
			writeAgentWDError(rw, http.StatusInternalServerError, "unknown error", err.Error())
			return
		}
		writeAgentWD(rw, http.StatusOK, pkg)
		return
	case r.Method == http.MethodGet && tail == "/appium/device/is_keyboard_shown":
		shown, err := w.isKeyboardShown(r.Context())
		if err != nil {
			writeAgentWDError(rw, http.StatusInternalServerError, "unknown error", err.Error())
			return
		}
		writeAgentWD(rw, http.StatusOK, shown)
		return
	case r.Method == http.MethodPost && tail == "/appium/device/hide_keyboard":
		if err := w.hideKeyboard(r.Context()); err != nil {
			writeAgentWDError(rw, http.StatusInternalServerError, "unknown error", err.Error())
			return
		}
		writeAgentWD(rw, http.StatusOK, nil)
		return
	case r.Method == http.MethodPost && tail == "/appium/device/activate_app":
		w.nativeAppCmd(rw, r, "activate")
		return
	case r.Method == http.MethodPost && tail == "/appium/device/terminate_app":
		w.nativeAppCmd(rw, r, "terminate")
		return
	case r.Method == http.MethodPost && tail == "/appium/device/app_state":
		w.nativeAppCmd(rw, r, "state")
		return
	case r.Method == http.MethodPost && tail == "/appium/device/app_installed":
		w.nativeAppCmd(rw, r, "installed")
		return
	case r.Method == http.MethodPost && tail == "/execute/sync":
		w.nativeExecute(rw, r, addr, session)
		return
	}

	w.proxyNative(rw, r, addr, "/session/"+session+tail)
}

func (w *WebDriver) currentNativeContext() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return cmp.Or(w.activeContext, "NATIVE_APP")
}

func (w *WebDriver) activeWebView() (addr, session, activeCtx string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.wvAddr, w.wvSession, cmp.Or(w.activeContext, "NATIVE_APP")
}

func (w *WebDriver) nativeContexts(ctx context.Context) []string {
	w.mu.Lock()
	fn := w.targets
	active := w.activeContext
	w.mu.Unlock()

	seen := map[string]struct{}{}
	if fn != nil {
		if targets, err := fn(ctx); err == nil {
			for _, t := range targets {
				if t.Process == "" {
					continue
				}
				if t.Socket == "" || strings.HasPrefix(t.Socket, "webview_devtools_remote") {
					seen["WEBVIEW_"+t.Process] = struct{}{}
				}
			}
		}
	}
	if active != "" && active != "NATIVE_APP" {
		seen[active] = struct{}{}
	}
	return append([]string{"NATIVE_APP"}, slices.Sorted(maps.Keys(seen))...)
}

func (w *WebDriver) switchNativeContext(ctx context.Context, name string) (string, string) {
	if name == "" {
		return "invalid argument", "context name is required"
	}
	if name == "NATIVE_APP" {
		w.mu.Lock()
		w.activeContext = "NATIVE_APP"
		if w.native {
			w.debugger = ""
		}
		w.mu.Unlock()
		return "", ""
	}
	proc, ok := strings.CutPrefix(name, "WEBVIEW_")
	if !ok || proc == "" {
		return "no such context", fmt.Sprintf("context %q is not available", name)
	}
	if !slices.Contains(w.nativeContexts(ctx), name) {
		return "no such context", fmt.Sprintf("context %q is not available", name)
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	if w.wvAddr != "" && w.wvSession != "" && w.wvProcess == proc {
		var probe struct {
			Value any `json:"value"`
		}
		if err := w.callAddr(ctx, w.wvAddr, http.MethodGet, "/session/"+w.wvSession+"/url", nil, &probe); err == nil {
			if m, isErr := probe.Value.(map[string]any); !isErr || m["error"] == nil {
				w.activeContext = name
				return "", ""
			}
		}
		_ = w.callAddr(ctx, w.wvAddr, http.MethodDelete, "/session/"+w.wvSession, nil, nil)
		w.wvSession, w.wvProcess = "", ""
		w.debugger = ""
	} else if w.wvAddr != "" && w.wvSession != "" {
		_ = w.callAddr(ctx, w.wvAddr, http.MethodDelete, "/session/"+w.wvSession, nil, nil)
		w.wvSession, w.wvProcess = "", ""
		w.debugger = ""
	}

	major, err := w.milestone(ctx, contract.WebDriverWebView)
	if err != nil {
		return "unknown error", err.Error()
	}
	if w.wvAddr == "" || w.wvMajor != major {
		if w.wvCmd != nil && w.wvCmd.Process != nil {
			_ = w.wvCmd.Process.Kill()
			w.wvCmd, w.wvAddr, w.wvMajor = nil, "", ""
		}
		cmd, addr, err := w.startChromedriver(ctx, major, w.start.ChromedriverURL)
		if err != nil {
			return "unknown error", err.Error()
		}
		w.wvCmd, w.wvMajor, w.wvAddr = cmd, major, addr
	}

	opts := map[string]any{
		"androidPackage":       w.pkg,
		"androidDeviceSerial":  w.serial,
		"androidUseRunningApp": true,
		"androidProcess":       proc,
	}
	if o, ok := w.start.Capabilities["goog:chromeOptions"].(map[string]any); ok {
		for k, v := range o {
			if _, reserved := opts[k]; !reserved {
				opts[k] = v
			}
		}
	}
	caps := map[string]any{
		"goog:chromeOptions": opts,
	}
	for _, k := range []string{"acceptInsecureCerts", "pageLoadStrategy"} {
		if v, ok := w.start.Capabilities[k]; ok {
			caps[k] = v
		}
	}
	var resp struct {
		Value struct {
			SessionID    string         `json:"sessionId"`
			Capabilities map[string]any `json:"capabilities"`
			Error        string         `json:"error"`
			Message      string         `json:"message"`
		} `json:"value"`
	}
	body := map[string]any{"capabilities": map[string]any{"alwaysMatch": caps, "firstMatch": []any{map[string]any{}}}}
	for range 3 {
		if err := w.callAddr(ctx, w.wvAddr, http.MethodPost, "/session", body, &resp); err != nil {
			return "unknown error", err.Error()
		}
		if resp.Value.SessionID != "" || !strings.Contains(resp.Value.Message, "chrome not reachable") {
			break
		}
	}
	if resp.Value.SessionID == "" {
		msg := cmp.Or(resp.Value.Message, resp.Value.Error, "failed to attach chromedriver to WebView")
		return "unknown error", msg[:min(len(msg), 600)]
	}
	w.wvSession = resp.Value.SessionID
	w.wvProcess = proc
	w.activeContext = name
	if o, ok := resp.Value.Capabilities["goog:chromeOptions"].(map[string]any); ok {
		w.debugger, _ = o["debuggerAddress"].(string)
	}
	_ = w.callAddr(ctx, w.wvAddr, http.MethodPost, "/session/"+w.wvSession+"/timeouts", map[string]any{
		"implicit": w.timeouts.Implicit,
		"pageLoad": w.timeouts.PageLoad,
		"script":   w.timeouts.Script,
	}, nil)
	return "", ""
}

func (w *WebDriver) proxyNative(rw http.ResponseWriter, r *http.Request, addr, outPath string) {
	rp := &httputil.ReverseProxy{Rewrite: func(pr *httputil.ProxyRequest) {
		pr.SetURL(&url.URL{Scheme: "http", Host: addr})
		pr.Out.URL.Path, pr.Out.URL.RawPath = outPath, ""
		pr.Out.Host = addr
	}}
	rp.ServeHTTP(rw, r)
}

func (w *WebDriver) nativeFind(rw http.ResponseWriter, r *http.Request, addr, session, parentID string, multiple bool) {
	var in struct {
		Using    string `json:"using"`
		Value    string `json:"value"`
		Strategy string `json:"strategy"`
		Selector string `json:"selector"`
		Context  string `json:"context"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in); err != nil {
		writeAgentWDError(rw, http.StatusBadRequest, "invalid argument", err.Error())
		return
	}
	strategy := cmp.Or(in.Strategy, in.Using)
	selector := cmp.Or(in.Selector, in.Value)
	if strategy == "" {
		writeAgentWDError(rw, http.StatusBadRequest, "invalid argument", "using is required")
		return
	}
	strategy, selector = translateLocator(strategy, selector)
	payload := map[string]string{"strategy": strategy, "selector": selector}
	if ctxID := cmp.Or(parentID, in.Context); ctxID != "" {
		payload["context"] = ctxID
	}
	rawBody, _ := json.Marshal(payload)

	targetPath := "/session/" + session + "/element"
	if multiple {
		targetPath += "s"
	}

	w.mu.Lock()
	implicit := time.Duration(w.timeouts.Implicit) * time.Millisecond
	w.mu.Unlock()
	deadline := time.Now().Add(implicit)

	for {
		status, body, err := doUpstream(r.Context(), http.MethodPost, "http://"+addr+targetPath, rawBody)
		if err != nil {
			writeAgentWDError(rw, http.StatusBadGateway, "unknown error", err.Error())
			return
		}
		retry := false
		if implicit > 0 && time.Now().Before(deadline) {
			if !multiple && status == http.StatusNotFound {
				retry = true
			} else if multiple && status == http.StatusOK && isEmptyWDList(body) {
				retry = true
			}
		}
		if !retry {
			rw.Header().Set("Content-Type", "application/json; charset=utf-8")
			rw.WriteHeader(status)
			_, _ = rw.Write(body)
			return
		}
		select {
		case <-r.Context().Done():
			writeAgentWDError(rw, http.StatusRequestTimeout, "timeout", r.Context().Err().Error())
			return
		case <-time.After(u2RetryInterval):
		}
	}
}

func isEmptyWDList(body []byte) bool {
	var v struct {
		Value []json.RawMessage `json:"value"`
	}
	return json.Unmarshal(body, &v) == nil && len(v.Value) == 0
}

func (w *WebDriver) nativeBoolAttr(rw http.ResponseWriter, r *http.Request, addr, session, elemID, attr string) {
	status, body, err := doUpstream(r.Context(), http.MethodGet, "http://"+addr+"/session/"+session+"/element/"+elemID+"/attribute/"+attr, nil)
	if err != nil {
		writeAgentWDError(rw, http.StatusBadGateway, "unknown error", err.Error())
		return
	}
	if status != http.StatusOK {
		rw.Header().Set("Content-Type", "application/json; charset=utf-8")
		rw.WriteHeader(status)
		_, _ = rw.Write(body)
		return
	}
	var out struct {
		Value any `json:"value"`
	}
	_ = json.Unmarshal(body, &out)
	var b bool
	switch v := out.Value.(type) {
	case bool:
		b = v
	case string:
		b = strings.EqualFold(v, "true")
	}
	writeAgentWD(rw, http.StatusOK, b)
}

func (w *WebDriver) nativeSendKeys(rw http.ResponseWriter, r *http.Request, addr, session, elemID string) {
	var in struct {
		Text    *string  `json:"text"`
		Value   []string `json:"value"`
		Replace bool     `json:"replace"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in); err != nil {
		writeAgentWDError(rw, http.StatusBadRequest, "invalid argument", err.Error())
		return
	}
	var text string
	switch {
	case in.Text != nil:
		text = *in.Text
	case len(in.Value) > 0:
		text = strings.Join(in.Value, "")
	}
	raw, _ := json.Marshal(map[string]any{"text": text, "replace": in.Replace})
	w.forwardUpstream(rw, r.Context(), http.MethodPost, "http://"+addr+"/session/"+session+"/element/"+elemID+"/value", raw)
}

func (w *WebDriver) nativeTimeouts(rw http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		w.mu.Lock()
		t := w.timeouts
		w.mu.Unlock()
		writeAgentWD(rw, http.StatusOK, t)
	case http.MethodPost:
		var in struct {
			Implicit *int64 `json:"implicit"`
			PageLoad *int64 `json:"pageLoad"`
			Script   *int64 `json:"script"`
			Type     string `json:"type"`
			MS       *int64 `json:"ms"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&in); err != nil {
			writeAgentWDError(rw, http.StatusBadRequest, "invalid argument", err.Error())
			return
		}
		w.mu.Lock()
		if in.Implicit != nil {
			w.timeouts.Implicit = max(0, *in.Implicit)
		}
		if in.PageLoad != nil {
			w.timeouts.PageLoad = max(0, *in.PageLoad)
		}
		if in.Script != nil {
			w.timeouts.Script = max(0, *in.Script)
		}
		if in.MS != nil && in.Type == "implicit" {
			w.timeouts.Implicit = max(0, *in.MS)
		}
		w.mu.Unlock()
		writeAgentWD(rw, http.StatusOK, nil)
	default:
		writeAgentWDError(rw, http.StatusMethodNotAllowed, "unknown command", "timeouts takes GET or POST")
	}
}

func (w *WebDriver) nativeWindowRect(rw http.ResponseWriter, r *http.Request, addr, session string) {
	status, body, err := doUpstream(r.Context(), http.MethodGet, "http://"+addr+"/session/"+session+"/window/current/size", nil)
	if err != nil {
		writeAgentWDError(rw, http.StatusBadGateway, "unknown error", err.Error())
		return
	}
	if status != http.StatusOK {
		rw.Header().Set("Content-Type", "application/json; charset=utf-8")
		rw.WriteHeader(status)
		_, _ = rw.Write(body)
		return
	}
	var out struct {
		Value struct {
			Width  int `json:"width"`
			Height int `json:"height"`
		} `json:"value"`
	}
	_ = json.Unmarshal(body, &out)
	writeAgentWD(rw, http.StatusOK, map[string]int{"x": 0, "y": 0, "width": out.Value.Width, "height": out.Value.Height})
}

func (w *WebDriver) nativeAppCmd(rw http.ResponseWriter, r *http.Request, kind string) {
	var in struct {
		AppID    string `json:"appId"`
		BundleID string `json:"bundleId"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&in)
	pkg := cmp.Or(in.AppID, in.BundleID, w.pkg)
	w.runAppOp(rw, r.Context(), kind, pkg)
}

func (w *WebDriver) runAppOp(rw http.ResponseWriter, ctx context.Context, kind, pkg string) {
	switch kind {
	case "activate":
		if _, err := w.dev.Shell(ctx, "monkey -p "+shellQuote(pkg)+" -c android.intent.category.LAUNCHER 1 >/dev/null 2>&1"); err != nil {
			writeAgentWDError(rw, http.StatusInternalServerError, "unknown error", err.Error())
			return
		}
		writeAgentWD(rw, http.StatusOK, nil)
	case "terminate":
		if _, err := w.dev.Shell(ctx, "am force-stop "+shellQuote(pkg)); err != nil {
			writeAgentWDError(rw, http.StatusInternalServerError, "unknown error", err.Error())
			return
		}
		writeAgentWD(rw, http.StatusOK, true)
	case "clear":
		if _, err := w.dev.Shell(ctx, "pm clear "+shellQuote(pkg)); err != nil {
			writeAgentWDError(rw, http.StatusInternalServerError, "unknown error", err.Error())
			return
		}
		writeAgentWD(rw, http.StatusOK, nil)
	case "installed":
		out, err := w.dev.Shell(ctx, "pm path "+shellQuote(pkg)+" 2>/dev/null; true")
		if err != nil {
			writeAgentWDError(rw, http.StatusInternalServerError, "unknown error", err.Error())
			return
		}
		writeAgentWD(rw, http.StatusOK, strings.Contains(out, "package:"))
	case "state":
		st, err := w.queryAppState(ctx, pkg)
		if err != nil {
			writeAgentWDError(rw, http.StatusInternalServerError, "unknown error", err.Error())
			return
		}
		writeAgentWD(rw, http.StatusOK, st)
	}
}

var mobileGestures = map[string]string{
	"clickGesture":       "/appium/gestures/click",
	"longClickGesture":   "/appium/gestures/long_click",
	"doubleClickGesture": "/appium/gestures/double_click",
	"dragGesture":        "/appium/gestures/drag",
	"flingGesture":       "/appium/gestures/fling",
	"pinchOpenGesture":   "/appium/gestures/pinch_open",
	"pinchCloseGesture":  "/appium/gestures/pinch_close",
	"swipeGesture":       "/appium/gestures/swipe",
	"scrollGesture":      "/appium/gestures/scroll",
	"scroll":             "/gestures/scroll_to",
}

func (w *WebDriver) nativeExecute(rw http.ResponseWriter, r *http.Request, addr, session string) {
	var in struct {
		Script string `json:"script"`
		Args   []any  `json:"args"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in); err != nil {
		writeAgentWDError(rw, http.StatusBadRequest, "invalid argument", err.Error())
		return
	}
	trimmed := strings.TrimSpace(in.Script)
	if !strings.HasPrefix(trimmed, "mobile:") {
		if w.nativeW3CAtom(rw, r, addr, session, trimmed, in.Args) {
			return
		}
		writeAgentWDError(rw, http.StatusBadRequest, "unsupported operation", "only mobile: scripts are supported in native sessions")
		return
	}
	cmd := strings.TrimSpace(strings.TrimPrefix(trimmed, "mobile:"))
	arg := map[string]any{}
	if len(in.Args) > 0 {
		if m, ok := in.Args[0].(map[string]any); ok {
			arg = maps.Clone(m)
		}
	}
	if route, ok := mobileGestures[cmd]; ok {
		if id := extractElementID(arg); id != "" {
			arg["origin"] = map[string]string{w3cElementKey: id}
			arg["elementId"] = id
		}
		raw, _ := json.Marshal(arg)
		w.forwardUpstream(rw, r.Context(), http.MethodPost, "http://"+addr+"/session/"+session+route, raw)
		return
	}
	switch cmd {
	case "replaceElementValue":
		id := extractElementID(arg)
		if id == "" {
			writeAgentWDError(rw, http.StatusBadRequest, "invalid argument", "elementId is required")
			return
		}
		text, _ := arg["text"].(string)
		raw, _ := json.Marshal(map[string]any{"text": text, "replace": true})
		w.forwardUpstream(rw, r.Context(), http.MethodPost, "http://"+addr+"/session/"+session+"/element/"+id+"/value", raw)
	case "type":
		raw, _ := json.Marshal(arg)
		w.forwardUpstream(rw, r.Context(), http.MethodPost, "http://"+addr+"/session/"+session+"/keys", raw)
	case "pressKey":
		raw, _ := json.Marshal(arg)
		w.forwardUpstream(rw, r.Context(), http.MethodPost, "http://"+addr+"/session/"+session+"/appium/device/press_keycode", raw)
	case "deepLink":
		link, _ := arg["url"].(string)
		if link == "" {
			writeAgentWDError(rw, http.StatusBadRequest, "invalid argument", "url is required")
			return
		}
		pkg, _ := arg["package"].(string)
		if err := w.openDeepLink(r.Context(), link, cmp.Or(pkg, w.pkg)); err != nil {
			writeAgentWDError(rw, http.StatusInternalServerError, "unknown error", err.Error())
			return
		}
		writeAgentWD(rw, http.StatusOK, nil)
	case "activateApp":
		w.runAppOp(rw, r.Context(), "activate", cmp.Or(strField(arg, "appId", "bundleId"), w.pkg))
	case "terminateApp":
		w.runAppOp(rw, r.Context(), "terminate", cmp.Or(strField(arg, "appId", "bundleId"), w.pkg))
	case "queryAppState":
		w.runAppOp(rw, r.Context(), "state", cmp.Or(strField(arg, "appId", "bundleId"), w.pkg))
	case "clearApp":
		w.runAppOp(rw, r.Context(), "clear", cmp.Or(strField(arg, "appId", "bundleId"), w.pkg))
	case "isAppInstalled":
		w.runAppOp(rw, r.Context(), "installed", cmp.Or(strField(arg, "appId", "bundleId"), w.pkg))
	case "getCurrentActivity":
		_, act, err := w.focusedComponent(r.Context())
		if err != nil {
			writeAgentWDError(rw, http.StatusInternalServerError, "unknown error", err.Error())
			return
		}
		writeAgentWD(rw, http.StatusOK, act)
	case "getCurrentPackage":
		pkg, _, err := w.focusedComponent(r.Context())
		if err != nil {
			writeAgentWDError(rw, http.StatusInternalServerError, "unknown error", err.Error())
			return
		}
		writeAgentWD(rw, http.StatusOK, pkg)
	case "hideKeyboard":
		if err := w.hideKeyboard(r.Context()); err != nil {
			writeAgentWDError(rw, http.StatusInternalServerError, "unknown error", err.Error())
			return
		}
		writeAgentWD(rw, http.StatusOK, nil)
	case "isKeyboardShown":
		shown, err := w.isKeyboardShown(r.Context())
		if err != nil {
			writeAgentWDError(rw, http.StatusInternalServerError, "unknown error", err.Error())
			return
		}
		writeAgentWD(rw, http.StatusOK, shown)
	case "getDeviceInfo":
		w.forwardUpstream(rw, r.Context(), http.MethodGet, "http://"+addr+"/session/"+session+"/appium/device/info", nil)
	case "getSystemBars":
		w.forwardUpstream(rw, r.Context(), http.MethodGet, "http://"+addr+"/session/"+session+"/appium/device/system_bars", nil)
	case "batteryInfo":
		w.forwardUpstream(rw, r.Context(), http.MethodGet, "http://"+addr+"/session/"+session+"/appium/device/battery_info", nil)
	case "openNotifications":
		w.forwardUpstream(rw, r.Context(), http.MethodPost, "http://"+addr+"/session/"+session+"/appium/device/open_notifications", []byte("{}"))
	case "resetAxCache":
		w.forwardUpstream(rw, r.Context(), http.MethodPost, "http://"+addr+"/session/"+session+"/appium/reset_ax_cache", []byte("{}"))
	case "getClipboard":
		raw, _ := json.Marshal(arg)
		w.forwardUpstream(rw, r.Context(), http.MethodPost, "http://"+addr+"/session/"+session+"/appium/device/get_clipboard", raw)
	case "setClipboard":
		raw, _ := json.Marshal(arg)
		w.forwardUpstream(rw, r.Context(), http.MethodPost, "http://"+addr+"/session/"+session+"/appium/device/set_clipboard", raw)
	default:
		writeAgentWDError(rw, http.StatusBadRequest, "unsupported operation", "unsupported mobile command: "+cmd)
	}
}

func (w *WebDriver) nativeW3CAtom(rw http.ResponseWriter, r *http.Request, addr, session, script string, args []any) bool {
	switch {
	case strings.HasPrefix(script, "/* isDisplayed */") || strings.Contains(script, "function isShownElement("):
		id := extractArgElementID(args)
		if id == "" {
			return false
		}
		w.nativeBoolAttr(rw, r, addr, session, id, "displayed")
		return true
	case strings.HasPrefix(script, "/* getAttribute */") || strings.Contains(script, "PROPERTY_ALIASES"):
		id := extractArgElementID(args)
		if id == "" || len(args) < 2 {
			return false
		}
		attr, ok := args[1].(string)
		if !ok || attr == "" {
			return false
		}
		w.forwardUpstream(rw, r.Context(), http.MethodGet, "http://"+addr+"/session/"+session+"/element/"+url.PathEscape(id)+"/attribute/"+url.PathEscape(attr), nil)
		return true
	case strings.Contains(script, "document.documentElement.outerHTML"):
		w.forwardUpstream(rw, r.Context(), http.MethodGet, "http://"+addr+"/session/"+session+"/source", nil)
		return true
	case strings.Contains(script, "scrollIntoView(") && strings.Contains(script, "getBoundingClientRect"):
		id := extractArgElementID(args)
		if id == "" {
			return false
		}
		w.forwardUpstream(rw, r.Context(), http.MethodGet, "http://"+addr+"/session/"+session+"/element/"+url.PathEscape(id)+"/rect", nil)
		return true
	}
	return false
}

func extractArgElementID(args []any) string {
	if len(args) == 0 {
		return ""
	}
	m, ok := args[0].(map[string]any)
	if !ok {
		return ""
	}
	return strField(m, w3cElementKey, "ELEMENT")
}

func (w *WebDriver) openDeepLink(ctx context.Context, link, pkg string) error {
	cmd := "am start -W -a android.intent.action.VIEW -d " + shellQuote(link)
	if pkg != "" {
		cmd += " -p " + shellQuote(pkg)
	}
	_, err := w.dev.Shell(ctx, cmd)
	return err
}

func (w *WebDriver) isKeyboardShown(ctx context.Context) (bool, error) {
	out, err := w.dev.Shell(ctx, "dumpsys input_method | grep -m1 mInputShown; true")
	if err != nil {
		return false, err
	}
	return strings.Contains(out, "mInputShown=true"), nil
}

func (w *WebDriver) hideKeyboard(ctx context.Context) error {
	shown, err := w.isKeyboardShown(ctx)
	if err != nil || !shown {
		return err
	}
	_, err = w.dev.Shell(ctx, "input keyevent KEYCODE_BACK")
	return err
}

var focusComponentRe = regexp.MustCompile(`\s([a-zA-Z0-9._]+)/([a-zA-Z0-9._$]+)[\s}]`)

func parseFocusedComponent(out string) (pkg, activity string) {
	for line := range strings.SplitSeq(out, "\n") {
		if m := focusComponentRe.FindStringSubmatch(line); m != nil {
			pkg, activity = m[1], m[2]
			if short, ok := strings.CutPrefix(activity, pkg); ok && strings.HasPrefix(short, ".") {
				activity = short
			}
			return pkg, activity
		}
	}
	return "", ""
}

func (w *WebDriver) focusedComponent(ctx context.Context) (string, string, error) {
	out, err := w.dev.Shell(ctx, "dumpsys window | grep -E 'mCurrentFocus|mFocusedApp'; dumpsys activity activities | grep -E 'topResumedActivity|mResumedActivity'; true")
	if err != nil {
		return "", "", err
	}
	pkg, act := parseFocusedComponent(out)
	return pkg, act, nil
}

func (w *WebDriver) queryAppState(ctx context.Context, pkg string) (int, error) {
	q := shellQuote(pkg)
	out, err := w.dev.Shell(ctx, "if [ -z \"$(pm path "+q+" 2>/dev/null)\" ]; then echo 0; elif [ -z \"$(pidof "+q+" 2>/dev/null)\" ]; then echo 1; else echo 3; fi")
	if err != nil {
		return 0, err
	}
	st, _ := strconv.Atoi(strings.TrimSpace(out))
	if st == 3 {
		if cur, _, err := w.focusedComponent(ctx); err == nil && cur == pkg {
			return 4, nil
		}
	}
	return st, nil
}

var (
	cssAttrIDRe   = regexp.MustCompile(`^\*?\[id=['"]([^'"]+)['"]\]$`)
	cssAttrNameRe = regexp.MustCompile(`^\*?\[name=['"]([^'"]+)['"]\]$`)
)

// translateLocator maps W3C / Selenium locator strategies to what
// appium-uiautomator2-server accepts. Selenium 4 rewrites By.id, By.className
// and By.name into CSS selectors with escaped punctuation.
func translateLocator(strategy, selector string) (string, string) {
	switch strategy {
	case "tag name":
		return "class name", selector
	case "name":
		return "accessibility id", selector
	case "css selector":
		s := strings.TrimSpace(selector)
		if rest, ok := strings.CutPrefix(s, "#"); ok && !strings.ContainsAny(rest, " >+~[") {
			return "id", unescapeCSS(rest)
		}
		if rest, ok := strings.CutPrefix(s, "."); ok && !strings.ContainsAny(rest, " >+~[") {
			return "class name", unescapeCSS(rest)
		}
		if m := cssAttrIDRe.FindStringSubmatch(s); m != nil {
			return "id", unescapeCSS(m[1])
		}
		if m := cssAttrNameRe.FindStringSubmatch(s); m != nil {
			return "accessibility id", unescapeCSS(m[1])
		}
	}
	return strategy, selector
}

func unescapeCSS(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func extractAppiumSetting(key string) (string, bool) {
	for _, prefix := range []string{"appium:settings[", "settings["} {
		if rest, ok := strings.CutPrefix(key, prefix); ok {
			if name, ok := strings.CutSuffix(rest, "]"); ok && name != "" {
				return name, true
			}
		}
	}
	return "", false
}

func capBool(caps map[string]any, keys ...string) bool {
	for _, k := range keys {
		if v, ok := caps[k].(bool); ok {
			return v
		}
	}
	return false
}

func strField(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k].(string); ok && v != "" {
			return v
		}
	}
	return ""
}

func extractElementID(m map[string]any) string {
	for _, k := range []string{"elementId", "element"} {
		switch v := m[k].(type) {
		case string:
			if v != "" {
				return v
			}
		case map[string]any:
			if id := strField(v, w3cElementKey, "ELEMENT"); id != "" {
				return id
			}
		}
	}
	return ""
}

func doUpstream(ctx context.Context, method, target string, body []byte) (int, []byte, error) {
	var r io.Reader
	if body != nil {
		r = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, r)
	if err != nil {
		return 0, nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(resp.Body)
	return resp.StatusCode, out, err
}

func (w *WebDriver) forwardUpstream(rw http.ResponseWriter, ctx context.Context, method, target string, body []byte) {
	status, out, err := doUpstream(ctx, method, target, body)
	if err != nil {
		writeAgentWDError(rw, http.StatusBadGateway, "unknown error", err.Error())
		return
	}
	rw.Header().Set("Content-Type", "application/json; charset=utf-8")
	rw.WriteHeader(status)
	_, _ = rw.Write(out)
}

func writeAgentWD(rw http.ResponseWriter, status int, value any) {
	rw.Header().Set("Content-Type", "application/json; charset=utf-8")
	rw.WriteHeader(status)
	_ = json.NewEncoder(rw).Encode(map[string]any{"value": value})
}

func writeAgentWDError(rw http.ResponseWriter, status int, code, msg string) {
	writeAgentWD(rw, status, map[string]string{"error": code, "message": msg, "stacktrace": ""})
}
