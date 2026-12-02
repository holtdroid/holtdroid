package fake

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/holtdroid/holtdroid/internal/agent"
	"github.com/holtdroid/holtdroid/internal/contract"
)

func (d *device) ADBRun(ctx context.Context, req contract.ADBRunRequest) (contract.ADBRunResult, error) {
	cmd, err := contract.SanitizeADBShellCmd(req.Cmd)
	if err != nil {
		return contract.ADBRunResult{}, err
	}
	timeout := time.Duration(req.TimeoutMS) * time.Millisecond
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	tctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var buf bytes.Buffer
	code := d.runShell(tctx, cmd, nil, &buf, &buf)
	out := buf.String()
	trunc := false
	if len(out) > 64<<10 {
		out = out[:64<<10]
		trunc = true
	}
	return contract.ADBRunResult{Output: out, ExitCode: code, Truncated: trunc}, nil
}

func (d *device) ScreenshotScaled(ctx context.Context, opts contract.ScreenshotOptions) ([]byte, float64, string, error) {
	png, err := d.Screenshot(ctx)
	if err != nil {
		return nil, 0, "", err
	}
	return contract.EncodeScreenshot(png, opts)
}

func (d *device) OpenURL(_ context.Context, link string) error {
	if strings.TrimSpace(link) == "" {
		return fmt.Errorf("%w: empty URL", contract.ErrInvalid)
	}
	d.mu.Lock()
	d.uiStage = "webview"
	d.webURL = link
	d.mu.Unlock()
	return nil
}

func (d *device) scriptedUI() contract.UIHierarchy {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.uiGen++
	pkg := d.s.Package
	stage := cmp.Or(d.uiStage, "login")
	switch stage {
	case "home":
		return contract.UIHierarchy{
			Generation: d.uiGen,
			Package:    pkg,
			Activity:   ".HomeActivity",
			Nodes: []contract.UINode{
				{Parent: -1, Class: "android.widget.FrameLayout", Package: pkg, Enabled: true, W: 360, H: 780},
				{Parent: 0, Class: "android.widget.LinearLayout", ResourceID: pkg + ":id/home_root", Package: pkg, Enabled: true, Y: 24, W: 360, H: 756},
				{Parent: 1, Index: 0, Class: "android.widget.TextView", ResourceID: pkg + ":id/balance", Text: "Balance: 100.00", Package: pkg, Enabled: true, X: 24, Y: 80, W: 312, H: 40},
				{Parent: 1, Index: 1, Class: "android.widget.Button", ResourceID: pkg + ":id/open_webview", Text: "Open Game", Description: "Open Game", Package: pkg, Clickable: true, Enabled: true, X: 24, Y: 180, W: 312, H: 48},
				{Parent: 1, Index: 2, Class: "android.widget.Button", ResourceID: pkg + ":id/logout", Text: "Log out", Description: "Log out", Package: pkg, Clickable: true, Enabled: true, X: 24, Y: 250, W: 312, H: 48},
			},
		}
	case "webview":
		return contract.UIHierarchy{
			Generation: d.uiGen,
			Package:    pkg,
			Activity:   ".GameActivity",
			Nodes: []contract.UINode{
				{Parent: -1, Class: "android.widget.FrameLayout", Package: pkg, Enabled: true, W: 360, H: 780},
				{Parent: 0, Index: 0, Class: "android.webkit.WebView", ResourceID: pkg + ":id/webview", Description: cmp.Or(d.webURL, "https://example.com/checkout"), Package: pkg, Clickable: true, Enabled: true, X: 0, Y: 24, W: 360, H: 756},
			},
		}
	default:
		emailText := d.uiEmail
		return contract.UIHierarchy{
			Generation: d.uiGen,
			Package:    pkg,
			Activity:   ".LoginActivity",
			Nodes: []contract.UINode{
				{Parent: -1, Class: "android.widget.FrameLayout", Package: pkg, Enabled: true, W: 360, H: 780},
				{Parent: 0, Class: "android.widget.LinearLayout", ResourceID: pkg + ":id/content", Package: pkg, Enabled: true, Y: 24, W: 360, H: 756},
				{Parent: 1, Index: 0, Class: "android.widget.TextView", ResourceID: pkg + ":id/title", Text: "Welcome back", Package: pkg, Enabled: true, X: 24, Y: 80, W: 312, H: 40},
				{Parent: 1, Index: 1, Class: "android.widget.EditText", ResourceID: pkg + ":id/email", Text: emailText, Description: "Email address", Package: pkg, Clickable: true, Enabled: true, Focused: true, X: 24, Y: 160, W: 312, H: 48},
				{Parent: 1, Index: 2, Class: "android.widget.EditText", ResourceID: pkg + ":id/password", Description: "Password", Package: pkg, Clickable: true, Enabled: true, Password: true, X: 24, Y: 224, W: 312, H: 48},
				{Parent: 1, Index: 3, Class: "android.widget.Button", ResourceID: pkg + ":id/sign_in", Text: "Sign in", Description: "Sign in", Package: pkg, Clickable: true, Enabled: true, X: 24, Y: 296, W: 312, H: 48},
				{Parent: 1, Index: 4, Class: "android.view.View", ResourceID: pkg + ":id/dot", Description: "Status dot", Package: pkg, Enabled: true, X: 170, Y: 380, W: 20, H: 20},
			},
		}
	}
}

func (d *device) applyFakeInput(in contract.DeviceInput) {
	d.mu.Lock()
	defer d.mu.Unlock()
	stage := cmp.Or(d.uiStage, "login")
	switch in.Kind {
	case contract.InputText:
		if stage == "login" && in.Text != "" {
			d.uiEmail = in.Text
		}
	case contract.InputTap:
		switch stage {
		case "login":
			if in.Y >= 290 && in.Y <= 350 {
				d.uiStage = "home"
			}
		case "home":
			if in.Y >= 175 && in.Y <= 235 {
				d.uiStage = "webview"
				if d.webURL == "" {
					d.webURL = "https://example.com/checkout"
				}
			} else if in.Y >= 245 && in.Y <= 305 {
				d.uiStage = "login"
			}
		}
	}
}

func (d *device) DeviceAct(ctx context.Context, req contract.DeviceActRequest) (contract.DeviceActResult, error) {
	res := contract.DeviceActResult{OK: true}
	if len(req.Steps) == 0 {
		return res, fmt.Errorf("%w: steps must not be empty", contract.ErrInvalid)
	}
	before := d.scriptedUI()
	res.Before = &before
	cur := before

	for i, step := range req.Steps {
		if reason := d.runFakeStep(ctx, &cur, step); reason != "" {
			res.OK = false
			res.FailedStep = i + 1
			res.Error = reason
			return res, nil
		}
		res.Completed++
	}

	switch cmp.Or(req.Observe, "diff") {
	case "none":
	case "shot":
		data, scale, _, err := d.ScreenshotScaled(ctx, contract.ScreenshotOptions{MaxSize: 1024, Format: "jpeg", Quality: 70})
		if err != nil {
			return res, err
		}
		res.Screenshot, res.Scale = data, scale
	case "tree+shot", "diff+shot":
		after := d.scriptedUI()
		res.After = &after
		data, scale, _, err := d.ScreenshotScaled(ctx, contract.ScreenshotOptions{MaxSize: 1024, Format: "jpeg", Quality: 70})
		if err != nil {
			return res, err
		}
		res.Screenshot, res.Scale = data, scale
	default:
		after := d.scriptedUI()
		res.After = &after
	}
	return res, nil
}

func (d *device) runFakeStep(ctx context.Context, cur *contract.UIHierarchy, step contract.DeviceActStep) string {
	if err := d.execFakeStep(ctx, cur, step); err != nil {
		return err.Error()
	}
	return ""
}

func (d *device) execFakeStep(ctx context.Context, cur *contract.UIHierarchy, step contract.DeviceActStep) error {
	switch {
	case step.Tap != nil:
		x, y, err := resolveFakePoint(*cur, *step.Tap)
		if err != nil {
			return err
		}
		if err := d.DeviceInput(ctx, contract.DeviceInput{Kind: contract.InputTap, X: x, Y: y}); err != nil {
			return err
		}
		*cur = d.scriptedUI()
		return nil
	case step.LongPress != nil:
		x, y, err := resolveFakePoint(*cur, *step.LongPress)
		if err != nil {
			return err
		}
		return d.DeviceInput(ctx, contract.DeviceInput{Kind: contract.InputLongPress, X: x, Y: y})
	case step.Swipe != nil:
		return d.DeviceInput(ctx, contract.DeviceInput{Kind: contract.InputSwipe, X: 180, Y: 500, X2: 180, Y2: 200})
	case step.Type != nil:
		if step.Type.Ref != "" {
			x, y, err := resolveFakePoint(*cur, contract.ActTarget{Ref: step.Type.Ref})
			if err != nil {
				return err
			}
			_ = d.DeviceInput(ctx, contract.DeviceInput{Kind: contract.InputTap, X: x, Y: y})
		}
		if err := d.DeviceInput(ctx, contract.DeviceInput{Kind: contract.InputText, Text: step.Type.Text}); err != nil {
			return err
		}
		*cur = d.scriptedUI()
		return nil
	case step.Key != "":
		return d.DeviceInput(ctx, contract.DeviceInput{Kind: contract.InputKey, Key: step.Key})
	case step.App != "":
		if err := d.App(ctx, step.App); err != nil {
			return err
		}
		*cur = d.scriptedUI()
		return nil
	case step.Open != "":
		if err := d.OpenURL(ctx, step.Open); err != nil {
			return err
		}
		*cur = d.scriptedUI()
		return nil
	case step.Wait != nil, step.Scroll != nil, step.SleepMS > 0:
		return nil
	default:
		return fmt.Errorf("%w: empty act step", contract.ErrInvalid)
	}
}

func resolveFakePoint(h contract.UIHierarchy, t contract.ActTarget) (int, int, error) {
	if t.X != nil && t.Y != nil {
		return *t.X, *t.Y, nil
	}
	if t.ID != "" || t.Desc != "" || t.Text != "" {
		n, err := contract.ResolveUITarget(h, t)
		if err != nil {
			return 0, 0, err
		}
		x, y := contract.NodeCenter(n.Node)
		return x, y, nil
	}
	n, ok := contract.ResolveUIRef(h, t.Ref)
	if !ok {
		return 0, 0, fmt.Errorf("%w: element %s not found", contract.ErrNotFound, t.Ref)
	}
	x, y := contract.NodeCenter(n.Node)
	return x, y, nil
}

func (d *device) Logcat(_ context.Context, q contract.LogcatQuery) (contract.LogcatResult, error) {
	d.log.mu.Lock()
	entries := append([]logEntry(nil), d.log.entries...)
	d.log.mu.Unlock()
	prioChar := map[byte]string{
		prioVerbose: "V", prioDebug: "D", prioInfo: "I", prioWarn: "W", prioError: "E", prioFatal: "F",
	}
	lines := make([]string, 0, len(entries)+2)
	for _, e := range entries {
		if q.Crashes && e.buffer != logCrash {
			continue
		}
		ch := cmp.Or(prioChar[e.prio], "I")
		lines = append(lines, fmt.Sprintf("%s %5d %5d %s %-12s: %s",
			e.at.Format("01-02 15:04:05.000"), e.pid, e.tid, ch, e.tag, e.msg))
	}
	if len(lines) == 0 {
		now := d.clock().Format("01-02 15:04:05.000")
		if q.Crashes {
			lines = append(lines, now+"  4201  4201 E AndroidRuntime: FATAL EXCEPTION: main")
		} else {
			lines = append(lines,
				now+"  4201  4201 I "+d.session().Package+": Ready on "+cmp.Or(d.uiStage, "login"),
				now+"  4201  4218 W chromium    : [WARNING:console(1)] Third-party cookie blocked",
			)
		}
	}
	limit := q.Limit
	if limit <= 0 {
		limit = 50
	}
	return agent.FilterLogcatLines(lines, q, nil, limit), nil
}

func (d *device) DevToolsSummary(_ context.Context, q contract.DevToolsSummaryQuery) (contract.DevToolsSummary, error) {
	now := d.clock().UnixMilli()
	console := []contract.DevToolsEntry{
		{
			Type:   contract.DevToolsConsoleEntry,
			Target: "page-0",
			Console: &contract.DevToolsConsole{
				Source: "console", Level: "warning", Kind: "warning",
				Text: "Rate limit nearing threshold", URL: "https://example.com/app.js", Line: 42, Wall: now,
			},
		},
		{
			Type:   contract.DevToolsConsoleEntry,
			Target: "page-0",
			Console: &contract.DevToolsConsole{
				Source: "exception", Level: "error", Kind: "exception",
				Text: "Uncaught ReferenceError: qaHelper is not defined", URL: "https://example.com/app.js", Line: 88, Wall: now,
			},
		},
	}
	requests := []contract.DevToolsEntry{
		{
			Type:   contract.DevToolsRequestEntry,
			Target: "page-0",
			Request: &contract.DevToolsRequest{
				ID: "req-1", Method: "GET", URL: "https://example.com/api/config", Status: 200, Size: 512, Wall: now,
				MimeType: "application/json", Body: `{"currency":"EUR"}`,
			},
		},
		{
			Type:   contract.DevToolsRequestEntry,
			Target: "page-0",
			Request: &contract.DevToolsRequest{
				ID: "req-2", Method: "POST", URL: "https://example.com/api/bet", Status: 422, Size: 128, Wall: now,
				MimeType: "application/json", PostData: `{"amount":100}`, Body: `{"error":"insufficient_balance"}`,
			},
		},
	}
	if q.RequestID != "" {
		for _, r := range requests {
			if r.Request.ID == q.RequestID {
				return contract.DevToolsSummary{Console: []contract.DevToolsEntry{}, Requests: []contract.DevToolsEntry{r}}, nil
			}
		}
		return contract.DevToolsSummary{}, fmt.Errorf("%w: request %q not found", contract.ErrNotFound, q.RequestID)
	}
	if q.OnlyErrors {
		console = console[1:]
	}
	if q.FailedOnly {
		requests = requests[1:]
	}
	if pat := strings.ToLower(cmp.Or(q.URLPattern, q.Pattern, q.Grep)); pat != "" {
		var filtered []contract.DevToolsEntry
		for _, r := range requests {
			if strings.Contains(strings.ToLower(r.Request.URL), pat) {
				filtered = append(filtered, r)
			}
		}
		requests = filtered
	}
	if !q.IncludeBody {
		for i := range requests {
			cp := *requests[i].Request
			cp.Body, cp.PostData = "", ""
			requests[i].Request = &cp
		}
	}
	switch q.Kind {
	case "console":
		requests = []contract.DevToolsEntry{}
	case "network":
		console = []contract.DevToolsEntry{}
	}
	return contract.DevToolsSummary{Console: console, Requests: requests}, nil
}

func (d *device) DevToolsCDP(ctx context.Context, req contract.CDPRequest) (contract.CDPResponse, error) {
	targets, _ := d.Targets(ctx)
	var target contract.DevToolsTarget
	for _, t := range targets {
		if (req.TargetID == "" && t.Type == "page") || t.ID == req.TargetID {
			target = t
			break
		}
	}
	if target.ID == "" && len(targets) > 0 {
		target = targets[0]
	}
	d.mu.Lock()
	urlStr := cmp.Or(d.webURL, target.URL, "https://example.com/checkout")
	val := d.webInput
	d.mu.Unlock()

	resp := contract.CDPResponse{Target: target, URL: urlStr, Title: cmp.Or(target.Title, "Checkout")}
	defaultNodes := []contract.AXNode{
		{NodeID: "1", Role: "RootWebArea", Name: resp.Title, Tag: "body", Depth: 0},
		{NodeID: "2", BackendDOMNodeID: 201, Role: "textbox", Name: "Amount", Value: val, Tag: "input", Attrs: map[string]string{"id": "amount", "data-test-id": "bet-amount", "class": "amount-input"}, Selector: `[data-test-id="bet-amount"]`, Depth: 1},
		{NodeID: "3", BackendDOMNodeID: 202, Role: "button", Name: "Place Bet", Tag: "button", Attrs: map[string]string{"data-test-id": "place-bet", "class": "primary-btn"}, Selector: `[data-test-id="place-bet"]`, Depth: 1},
	}
	switch req.Op {
	case "snapshot":
		nodes := defaultNodes
		if req.NodeID == 202 || req.Selector == `[data-test-id="place-bet"]` {
			nodes = defaultNodes[2:]
		}
		if len(req.Attrs) == 0 && !req.Selectors {
			for i := range nodes {
				nodes[i].Attrs = nil
				nodes[i].Selector = ""
				nodes[i].Tag = ""
			}
		}
		resp.AXNodes = nodes
	case "find":
		q := strings.ToLower(cmp.Or(req.Query, req.Text))
		for _, n := range defaultNodes {
			if q == "" || strings.Contains(strings.ToLower(n.Role+" "+n.Name+" "+n.Attrs["data-test-id"]), q) {
				resp.AXNodes = append(resp.AXNodes, n)
			}
		}
	case "text":
		resp.Result = "Checkout\nAmount\nPlace Bet"
	case "selectors":
		resp.Result = `{"tag":"button","text":"Place Bet","candidates":[{"strategy":"css","selector":"[data-test-id='place-bet']","matches":1},{"strategy":"xpath","selector":"//button[@data-test-id='place-bet']","matches":1}]}`
	case "shot":
		data, scale, _, err := d.ScreenshotScaled(ctx, contract.ScreenshotOptions{MaxSize: 640, Format: "jpeg", Quality: 75})
		if err != nil {
			return resp, err
		}
		resp.Screenshot, resp.Scale = data, scale
	case "click", "tap":
		if req.NodeID == 202 || strings.Contains(req.Selector, "bet") || strings.Contains(strings.ToLower(req.Text), "bet") || (req.X != nil && req.Y != nil) {
			resp.Result = "ok"
		}
	case "fill":
		d.mu.Lock()
		d.webInput = req.Value
		d.mu.Unlock()
		resp.Result = req.Value
	case "select", "scroll", "key", "type":
		resp.Result = "ok"
	case "navigate":
		d.mu.Lock()
		d.webURL = req.URL
		d.mu.Unlock()
		resp.URL = req.URL
	case "wait":
	case "eval":
		if strings.Contains(req.Expr, "title") {
			resp.Result = resp.Title
		} else {
			resp.Result = "ok"
		}
	case "clear":
		d.mu.Lock()
		d.webInput = ""
		d.mu.Unlock()
	default:
		return resp, fmt.Errorf("%w: unknown cdp op %q", contract.ErrInvalid, req.Op)
	}
	return resp, nil
}

func (d *device) serveDevToolsDiscovery(w http.ResponseWriter, r *http.Request) {
	socket := r.PathValue("socket")
	scheme := "ws"
	if r.Header.Get("X-Forwarded-Proto") == "https" || r.TLS != nil {
		scheme = "wss"
	}
	host := cmp.Or(r.Header.Get("X-Forwarded-Host"), r.Host)
	prefix := strings.TrimRight(r.Header.Get("X-Forwarded-Prefix"), "/")
	wsBase := fmt.Sprintf("%s://%s%s/devtools/%s", scheme, host, prefix, socket)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if strings.HasSuffix(r.URL.Path, "/json/version") {
		_ = json.NewEncoder(w).Encode(map[string]string{
			"Browser":              "FakeChrome/133.0.0.0",
			"Protocol-Version":     "1.3",
			"webSocketDebuggerUrl": wsBase + "/browser",
		})
		return
	}
	targets, _ := d.Targets(r.Context())
	out := make([]map[string]string, 0, len(targets))
	for _, t := range targets {
		out = append(out, map[string]string{
			"id":                   t.ID,
			"type":                 t.Type,
			"title":                t.Title,
			"url":                  t.URL,
			"webSocketDebuggerUrl": wsBase + "/page/" + t.ID,
		})
	}
	_ = json.NewEncoder(w).Encode(out)
}
