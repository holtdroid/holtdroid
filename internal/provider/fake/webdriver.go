package fake

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"

	"github.com/coder/websocket"

	"github.com/holtdroid/holtdroid/internal/contract"
)

// webDriver answers the handful of W3C commands the api's tests need, the
// way chromedriver would for a browser that opens every page instantly.
type webDriver struct {
	mu      sync.Mutex
	n       int
	session string
	url     string
	last    contract.WebDriverStart
	resets  []contract.AppAction
}

func (d *device) StartWebDriver(_ context.Context, in contract.WebDriverStart) (contract.WebDriverSession, error) {
	if d.Status(context.Background()).State != contract.StateReady {
		return contract.WebDriverSession{}, fmt.Errorf("%w: the device is not ready", contract.ErrInvalid)
	}
	w := &d.wd
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.session != "" {
		return contract.WebDriverSession{}, fmt.Errorf("%w: a WebDriver session is open on this device", contract.ErrBusy)
	}
	w.n++
	w.last = in
	w.session, w.url = fmt.Sprintf("fake%04d", w.n), "about:blank"
	var caps map[string]any
	if in.Target == contract.WebDriverNative {
		caps = map[string]any{"platformName": "Android", "automationName": "UiAutomator2", "appPackage": d.session().Package}
	} else {
		caps = map[string]any{"browserName": "chrome", "browserVersion": "158.0.8127.93", "platformName": "android"}
	}
	for k, v := range in.Capabilities {
		if _, ok := caps[k]; !ok {
			caps[k] = v
		}
	}
	return contract.WebDriverSession{SessionID: w.session, Capabilities: caps}, nil
}

func (d *device) ResetWebDriverApp(_ context.Context, action contract.AppAction) (contract.WebDriverSession, error) {
	w := &d.wd
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.session == "" {
		return contract.WebDriverSession{}, fmt.Errorf("%w: no WebDriver session is open on this device", contract.ErrInvalid)
	}
	w.resets = append(w.resets, action)
	w.url = "about:blank"
	return contract.WebDriverSession{SessionID: w.session, Capabilities: map[string]any{"browserName": "chrome"}}, nil
}

func (d *device) StopWebDriver(context.Context) error {
	d.wd.mu.Lock()
	d.wd.session = ""
	d.wd.mu.Unlock()
	return nil
}

func (d *device) serveWebDriver(rw http.ResponseWriter, r *http.Request) {
	w := &d.wd
	w.mu.Lock()
	if cdp, ok := strings.CutPrefix(r.URL.Path, contract.AgentWebDriverPath+"/cdp/"); ok {
		open := w.session != "" && cdp == w.session
		w.mu.Unlock()
		if !open {
			http.NotFound(rw, r)
			return
		}
		serveCDPEcho(rw, r)
		return
	}
	defer w.mu.Unlock()
	rest := strings.TrimPrefix(r.URL.Path, contract.AgentWebDriverPath+"/session/")
	id, cmd, _ := strings.Cut(rest, "/")
	rw.Header().Set("Content-Type", "application/json")
	reply := func(v any) { _ = json.NewEncoder(rw).Encode(map[string]any{"value": v}) }
	if w.session == "" || id != w.session {
		rw.WriteHeader(http.StatusNotFound)
		reply(map[string]string{"error": "invalid session id", "message": "no such WebDriver session on this device", "stacktrace": ""})
		return
	}
	switch {
	case cmd == "" && r.Method == http.MethodDelete:
		w.session = ""
		reply(nil)
	case cmd == "url" && r.Method == http.MethodPost:
		var in struct {
			URL string `json:"url"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		w.url = in.URL
		reply(nil)
	case cmd == "url":
		reply(w.url)
	case cmd == "title":
		reply("Fake page")
	case cmd == "source":
		pkg := d.session().Package
		reply(`<hierarchy rotation="0"><node package="` + pkg + `" resource-id="` + pkg + `:id/login_btn" text="Sign in"/></hierarchy>`)
	case cmd == "appium/device/current_activity":
		reply(".MainActivity")
	case cmd == "appium/device/current_package":
		reply(d.session().Package)
	case cmd == "element" && r.Method == http.MethodPost:
		reply(map[string]string{"element-6066-11e4-a52e-4f735466cecf": "el-1", "ELEMENT": "el-1"})
	case strings.HasPrefix(cmd, "element/") && strings.HasSuffix(cmd, "/displayed"):
		reply(true)
	default:
		reply(nil)
	}
}

// serveCDPEcho answers every CDP command with an empty result, which is
// enough for a client to see its connection reach the browser.
func serveCDPEcho(rw http.ResponseWriter, r *http.Request) {
	ws, err := websocket.Accept(rw, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	defer func() { _ = ws.CloseNow() }()
	for {
		_, msg, err := ws.Read(r.Context())
		if err != nil {
			return
		}
		var cmd struct {
			ID int `json:"id"`
		}
		_ = json.Unmarshal(msg, &cmd)
		out, _ := json.Marshal(map[string]any{"id": cmd.ID, "result": map[string]any{}})
		if err := ws.Write(r.Context(), websocket.MessageText, out); err != nil {
			return
		}
	}
}

// LastWebDriverStart is what the api last asked a session's agent to start.
func (p *Provider) LastWebDriverStart(id string) (contract.WebDriverStart, bool) {
	d, err := p.device(id)
	if err != nil {
		return contract.WebDriverStart{}, false
	}
	d.wd.mu.Lock()
	defer d.wd.mu.Unlock()
	return d.wd.last, d.wd.n > 0
}

// ScriptsURL is the script list a session was launched with.
func (p *Provider) ScriptsURL(id string) string {
	d, err := p.device(id)
	if err != nil {
		return ""
	}
	return d.scripts
}

// WebDriverAppResets are the app actions run under a session's WebDriver
// session, in order.
func (p *Provider) WebDriverAppResets(id string) []contract.AppAction {
	d, err := p.device(id)
	if err != nil {
		return nil
	}
	d.wd.mu.Lock()
	defer d.wd.mu.Unlock()
	return slices.Clone(d.wd.resets)
}
