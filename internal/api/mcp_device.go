package api

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/holtdroid/holtdroid/internal/audit"
	"github.com/holtdroid/holtdroid/internal/auth"
	"github.com/holtdroid/holtdroid/internal/contract"
	"github.com/holtdroid/holtdroid/internal/mcpfmt"
)

func (m *mcpHandler) inspectUITree(ctx context.Context, prov, id string, p map[string]any) (string, error) {
	ac, err := m.s.agentClient(ctx, prov, id)
	if err != nil {
		return "", err
	}
	h, err := ac.UIHierarchy(ctx)
	if err != nil {
		return "", err
	}
	return mcpfmt.FormatUI(h, strArg(p, "find"), intArg(p, "maxNodes", 150)).Text, nil
}

func (m *mcpHandler) inspectUIShot(ctx context.Context, prov, id string, p map[string]any) (mcpOutcome, error) {
	ac, err := m.s.agentClient(ctx, prov, id)
	if err != nil {
		return mcpOutcome{}, err
	}
	maxSize := intArg(p, "maxSize", 1024)
	quality := intArg(p, "quality", 70)
	data, scale, ct, err := ac.ScreenshotScaled(ctx, contract.ScreenshotOptions{
		MaxSize: maxSize, Format: "jpeg", Quality: quality,
	})
	if err != nil {
		return mcpOutcome{}, err
	}
	info := fmt.Sprintf("screenshot %s scale=%.4f bytes=%d (scale coords before tapping, or prefer ui.tree refs)", ct, scale, len(data))
	return mcpOutcome{text: info, image: data, mime: ct}, nil
}

func (m *mcpHandler) inspectUISelectors(ctx context.Context, prov, id string, p map[string]any) (string, error) {
	ac, err := m.s.agentClient(ctx, prov, id)
	if err != nil {
		return "", err
	}
	h, err := ac.UIHierarchy(ctx)
	if err != nil {
		return "", err
	}
	return mcpfmt.EvalSelectors(h, mcpfmt.SelectorQuery{
		Ref:      strArg(p, "ref"),
		ID:       strArg(p, "id"),
		Text:     strArg(p, "text"),
		Desc:     strArg(p, "desc"),
		Strategy: strArg(p, "strategy"),
		Selector: strArg(p, "selector"),
	})
}

func (m *mcpHandler) actUIRun(ctx context.Context, prov, id string, p map[string]any) (mcpOutcome, error) {
	steps, err := parseDeviceSteps(p["steps"])
	if err != nil {
		return mcpOutcome{}, err
	}
	ac, err := m.s.agentClient(ctx, prov, id)
	if err != nil {
		return mcpOutcome{}, err
	}
	observe := cmp.Or(strArg(p, "observe"), "diff")
	res, err := ac.DeviceAct(ctx, contract.DeviceActRequest{
		Steps:     steps,
		Observe:   observe,
		TimeoutMS: intArg(p, "timeoutMs", 20000),
	})
	if err != nil {
		return mcpOutcome{}, err
	}
	if !res.OK {
		return mcpOutcome{}, fmt.Errorf("step %d failed after %d completed: %s", res.FailedStep, res.Completed, res.Error)
	}
	if observe == "shot" && len(res.Screenshot) > 0 {
		return mcpOutcome{
			text:  fmt.Sprintf("ok %d step(s) · scale=%.4f", res.Completed, cmp.Or(res.Scale, 1.0)),
			image: res.Screenshot,
			mime:  "image/jpeg",
		}, nil
	}
	if observe == "none" || res.After == nil {
		return mcpOutcome{text: fmt.Sprintf("ok %d step(s)", res.Completed)}, nil
	}
	afterFmt := mcpfmt.FormatUI(*res.After, "", 150)
	if observe == "tree" || res.Before == nil {
		return mcpOutcome{text: fmt.Sprintf("ok %d step(s)\n%s", res.Completed, afterFmt.Text)}, nil
	}
	beforeFmt := mcpfmt.FormatUI(*res.Before, "", 150)
	return mcpOutcome{text: fmt.Sprintf("ok %d step(s)\n%s", res.Completed, mcpfmt.DiffUI(beforeFmt, afterFmt))}, nil
}

func parseDeviceSteps(raw any) ([]contract.DeviceActStep, error) {
	arr, ok := raw.([]any)
	if !ok || len(arr) == 0 {
		return nil, fmt.Errorf("%w: ui.run requires non-empty steps[]", contract.ErrInvalid)
	}
	steps := make([]contract.DeviceActStep, 0, len(arr))
	for i, item := range arr {
		obj, ok := item.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("%w: step %d must be an object", contract.ErrInvalid, i+1)
		}
		var step contract.DeviceActStep
		switch {
		case obj["tap"] != nil:
			t, err := parseActTarget(obj["tap"])
			if err != nil {
				return nil, fmt.Errorf("step %d tap: %w", i+1, err)
			}
			step.Tap = &t
		case obj["long"] != nil:
			t, err := parseActTarget(obj["long"])
			if err != nil {
				return nil, fmt.Errorf("step %d long: %w", i+1, err)
			}
			step.LongPress = &t
		case obj["swipe"] != nil:
			s, err := parseActSwipe(obj["swipe"])
			if err != nil {
				return nil, fmt.Errorf("step %d swipe: %w", i+1, err)
			}
			step.Swipe = &s
		case obj["scroll"] != nil:
			b, _ := json.Marshal(obj["scroll"])
			var sc contract.ActScroll
			if json.Unmarshal(b, &sc) != nil {
				return nil, fmt.Errorf("%w: step %d invalid scroll", contract.ErrInvalid, i+1)
			}
			step.Scroll = &sc
		case obj["type"] != nil:
			switch v := obj["type"].(type) {
			case string:
				step.Type = &contract.ActType{Text: v, Ref: strArg(obj, "ref"), Submit: boolArg(obj, "submit", false)}
			case map[string]any:
				step.Type = &contract.ActType{Text: strArg(v, "text"), Ref: strArg(v, "ref"), Submit: boolArg(v, "submit", false)}
			default:
				return nil, fmt.Errorf("%w: step %d type must be string or object", contract.ErrInvalid, i+1)
			}
		case obj["key"] != nil:
			step.Key, _ = obj["key"].(string)
		case obj["wait"] != nil:
			b, _ := json.Marshal(obj["wait"])
			var w contract.ActWait
			if json.Unmarshal(b, &w) != nil {
				return nil, fmt.Errorf("%w: step %d invalid wait", contract.ErrInvalid, i+1)
			}
			step.Wait = &w
		case obj["app"] != nil:
			a, _ := obj["app"].(string)
			step.App = contract.AppAction(a)
		case obj["open"] != nil:
			step.Open, _ = obj["open"].(string)
		case obj["sleep"] != nil:
			step.SleepMS = intArg(obj, "sleep", 0)
		case obj["sleepMs"] != nil:
			step.SleepMS = intArg(obj, "sleepMs", 0)
		default:
			return nil, fmt.Errorf("%w: step %d has unknown keys", contract.ErrInvalid, i+1)
		}
		steps = append(steps, step)
	}
	return steps, nil
}

func parseActTarget(v any) (contract.ActTarget, error) {
	switch t := v.(type) {
	case string:
		return contract.ActTarget{Ref: t}, nil
	case []any:
		if len(t) == 2 {
			x, ok1 := t[0].(float64)
			y, ok2 := t[1].(float64)
			if ok1 && ok2 {
				xi, yi := int(x), int(y)
				return contract.ActTarget{X: &xi, Y: &yi}, nil
			}
		}
	case map[string]any:
		var res contract.ActTarget
		res.Ref, _ = t["ref"].(string)
		if _, hasX := t["x"]; hasX {
			x := intArg(t, "x", 0)
			y := intArg(t, "y", 0)
			res.X, res.Y = &x, &y
		}
		return res, nil
	}
	return contract.ActTarget{}, fmt.Errorf("%w: target must be ref string (\"e12\") or [x,y]", contract.ErrInvalid)
}

func parseActSwipe(v any) (contract.ActSwipe, error) {
	switch s := v.(type) {
	case string:
		return contract.ActSwipe{Direction: s}, nil
	case []any:
		if len(s) >= 4 {
			x1, y1 := int(numAt(s, 0)), int(numAt(s, 1))
			x2, y2 := int(numAt(s, 2)), int(numAt(s, 3))
			dur := 300
			if len(s) >= 5 {
				dur = int(numAt(s, 4))
			}
			return contract.ActSwipe{X1: &x1, Y1: &y1, X2: &x2, Y2: &y2, DurationMS: dur}, nil
		}
	case map[string]any:
		b, _ := json.Marshal(s)
		var sw contract.ActSwipe
		if json.Unmarshal(b, &sw) == nil {
			return sw, nil
		}
	}
	return contract.ActSwipe{}, fmt.Errorf("%w: swipe must be \"up\"|\"down\"|\"left\"|\"right\" or [x1,y1,x2,y2]", contract.ErrInvalid)
}

func numAt(s []any, i int) float64 {
	f, _ := s[i].(float64)
	return f
}

func (m *mcpHandler) actAppControl(ctx context.Context, prov, id string, p map[string]any) (string, error) {
	op := strArg(p, "op")
	ac, err := m.s.agentClient(ctx, prov, id)
	if err != nil {
		return "", err
	}
	switch op {
	case "restart", "reinstall", "clear-data", "clear-cache", "clear-webview":
		if err := ac.App(ctx, contract.AppAction(op)); err != nil {
			return "", err
		}
		return fmt.Sprintf("app %s completed on %s/%s", op, prov, id), nil
	case "open":
		u := strArg(p, "url")
		if u == "" {
			return "", fmt.Errorf("%w: app.control open requires url", contract.ErrInvalid)
		}
		if err := ac.OpenURL(ctx, u); err != nil {
			return "", err
		}
		return fmt.Sprintf("opened %s on %s/%s", u, prov, id), nil
	default:
		return "", fmt.Errorf("%w: op must be restart|reinstall|clear-data|clear-cache|clear-webview|open", contract.ErrInvalid)
	}
}

func (m *mcpHandler) inspectWebTargets(ctx context.Context, prov, id string, _ map[string]any) (string, error) {
	ac, err := m.s.agentClient(ctx, prov, id)
	if err != nil {
		return "", err
	}
	targets, err := ac.Targets(ctx)
	if err != nil {
		return "", err
	}
	if len(targets) == 0 {
		return "no open Chrome/WebView DevTools targets (navigate to a page or wait for WebView)", nil
	}
	var b strings.Builder
	for _, t := range targets {
		fmt.Fprintf(&b, "%s  type=%s  socket=%s  proc=%s  title=%q  url=%s\n",
			t.ID, t.Type, t.Socket, t.Process, trimRunes(t.Title, 40), t.URL)
	}
	return strings.TrimRight(b.String(), "\n"), nil
}

func (m *mcpHandler) inspectWebDOM(ctx context.Context, prov, id string, p map[string]any) (string, error) {
	ac, err := m.s.agentClient(ctx, prov, id)
	if err != nil {
		return "", err
	}
	resp, err := ac.DevToolsCDP(ctx, contract.CDPRequest{
		Socket:   strArg(p, "socket"),
		TargetID: strArg(p, "target"),
		Op:       "snapshot",
		MaxNodes: intArg(p, "maxNodes", 150),
	})
	if err != nil {
		return "", err
	}
	return mcpfmt.FormatAXTree(resp, strArg(p, "find"), intArg(p, "maxNodes", 150)), nil
}

func (m *mcpHandler) actWebRun(ctx context.Context, prov, id string, p map[string]any) (string, error) {
	arr, ok := p["steps"].([]any)
	if !ok || len(arr) == 0 {
		return "", fmt.Errorf("%w: web.run requires non-empty steps[]", contract.ErrInvalid)
	}
	ac, err := m.s.agentClient(ctx, prov, id)
	if err != nil {
		return "", err
	}
	socket, targetID := strArg(p, "socket"), strArg(p, "target")
	var outputs []string
	var last contract.CDPResponse
	for i, item := range arr {
		obj, ok := item.(map[string]any)
		if !ok {
			return "", fmt.Errorf("%w: web step %d must be an object", contract.ErrInvalid, i+1)
		}
		req := contract.CDPRequest{Socket: socket, TargetID: targetID}
		switch {
		case obj["click"] != nil:
			req.Op = "click"
			req.NodeID, req.Selector = parseWebRef(obj["click"])
		case obj["fill"] != nil:
			req.Op = "fill"
			fobj, ok := obj["fill"].(map[string]any)
			if !ok {
				return "", fmt.Errorf("%w: fill must be {target, value}", contract.ErrInvalid)
			}
			req.NodeID, req.Selector = parseWebRef(cmp.Or(fobj["target"], fobj["ref"], fobj["selector"]))
			req.Value, _ = fobj["value"].(string)
		case obj["navigate"] != nil:
			req.Op = "navigate"
			req.URL, _ = obj["navigate"].(string)
		case obj["wait"] != nil:
			req.Op = "wait"
			if wobj, ok := obj["wait"].(map[string]any); ok {
				req.Selector = strArg(wobj, "selector")
				req.Value = strArg(wobj, "text")
				req.TimeoutMS = intArg(wobj, "timeoutMs", 10000)
			}
		case obj["eval"] != nil:
			if !m.s.cfg.MCP.AllowEval {
				return "", fmt.Errorf("%w: JavaScript eval is disabled (mcp.allowEval=false)", contract.ErrInvalid)
			}
			req.Op = "eval"
			req.Expr, _ = obj["eval"].(string)
		default:
			return "", fmt.Errorf("%w: unknown web step %d", contract.ErrInvalid, i+1)
		}
		resp, err := ac.DevToolsCDP(ctx, req)
		if err != nil {
			return "", fmt.Errorf("web step %d (%s): %w", i+1, req.Op, err)
		}
		if resp.Exception != "" {
			return "", fmt.Errorf("web step %d JS exception: %s", i+1, resp.Exception)
		}
		last = resp
		if req.Op == "eval" && resp.Result != "" {
			outputs = append(outputs, "eval => "+trimRunes(resp.Result, 4000))
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "ok %d web step(s) · url=%s title=%q", len(arr), last.URL, last.Title)
	for _, o := range outputs {
		b.WriteByte('\n')
		b.WriteString(o)
	}
	if strArg(p, "observe") == "dom" {
		if snap, err := ac.DevToolsCDP(ctx, contract.CDPRequest{Socket: socket, TargetID: targetID, Op: "snapshot"}); err == nil {
			b.WriteByte('\n')
			b.WriteString(mcpfmt.FormatAXTree(snap, "", 120))
		}
	}
	return b.String(), nil
}

func parseWebRef(v any) (int64, string) {
	s, _ := v.(string)
	s = strings.TrimSpace(s)
	if rest, ok := strings.CutPrefix(s, "w"); ok {
		if id, err := strconv.ParseInt(rest, 10, 64); err == nil && id > 0 {
			return id, ""
		}
	}
	return 0, s
}

func (m *mcpHandler) actWebClear(ctx context.Context, prov, id string, p map[string]any) (string, error) {
	ac, err := m.s.agentClient(ctx, prov, id)
	if err != nil {
		return "", err
	}
	cookies := boolArg(p, "cookies", true)
	storage := boolArg(p, "storage", true)
	resp, err := ac.DevToolsCDP(ctx, contract.CDPRequest{
		Socket:   strArg(p, "socket"),
		TargetID: strArg(p, "target"),
		Op:       "clear",
		Cookies:  cookies,
		Storage:  storage,
	})
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("cleared cookies=%v storage=%v on target %s (%s)", cookies, storage, resp.Target.ID, resp.URL), nil
}

func (m *mcpHandler) inspectLogcat(crashes bool) func(context.Context, string, string, map[string]any) (string, error) {
	return func(ctx context.Context, prov, id string, p map[string]any) (string, error) {
		ac, err := m.s.agentClient(ctx, prov, id)
		if err != nil {
			return "", err
		}
		res, err := ac.Logcat(ctx, contract.LogcatQuery{
			Level:       strArg(p, "level"),
			Grep:        strArg(p, "grep"),
			Cursor:      strArg(p, "cursor"),
			PackageOnly: boolArg(p, "packageOnly", false),
			Crashes:     crashes,
			Limit:       intArg(p, "limit", 50),
		})
		if err != nil {
			return "", err
		}
		if len(res.Lines) == 0 {
			return fmt.Sprintf("no matching logcat lines (cursor=%s; lower level or drop grep/packageOnly to widen)", res.Cursor), nil
		}
		var b strings.Builder
		for _, l := range res.Lines {
			b.WriteString(trimRunes(l, 200) + "\n")
		}
		fmt.Fprintf(&b, "cursor=%s collapsed=%d", res.Cursor, res.Collapsed)
		return b.String(), nil
	}
}

func (m *mcpHandler) inspectDevToolsLogs(kind string) func(context.Context, string, string, map[string]any) (string, error) {
	return func(ctx context.Context, prov, id string, p map[string]any) (string, error) {
		ac, err := m.s.agentClient(ctx, prov, id)
		if err != nil {
			return "", err
		}
		sum, err := ac.DevToolsSummary(ctx, contract.DevToolsSummaryQuery{
			Kind:       kind,
			Target:     strArg(p, "target"),
			Grep:       strArg(p, "grep"),
			FailedOnly: boolArg(p, "failedOnly", false),
			Limit:      intArg(p, "limit", 40),
		})
		if err != nil {
			return "", err
		}
		var b strings.Builder
		if kind == "console" {
			for _, e := range sum.Console {
				if e.Console == nil {
					continue
				}
				fmt.Fprintf(&b, "[%s] %s %s (%s:%d)\n", e.Target, e.Console.Level, trimRunes(e.Console.Text, 160), e.Console.URL, e.Console.Line)
			}
			if b.Len() == 0 {
				return "no WebView console lines captured yet", nil
			}
			return strings.TrimRight(b.String(), "\n"), nil
		}
		for _, e := range sum.Requests {
			if e.Request == nil {
				continue
			}
			r := e.Request
			fmt.Fprintf(&b, "%s  %s %s -> %d (%dB) %s\n", r.ID, r.Method, trimRunes(r.URL, 120), r.Status, r.Size, r.Error)
		}
		if b.Len() == 0 {
			return "no WebView CDP network requests captured yet (check mitm.flows if traffic proxy is active)", nil
		}
		return strings.TrimRight(b.String(), "\n"), nil
	}
}

func (m *mcpHandler) inspectMITMFlows(ctx context.Context, prov, id string, p map[string]any) (string, error) {
	ac, err := m.s.agentClient(ctx, prov, id)
	if err != nil {
		return "", err
	}
	st, err := ac.MITM(ctx)
	if err != nil {
		return "", err
	}
	flows, err := ac.MITMFlows(ctx)
	if err != nil {
		return "", err
	}
	host := strings.ToLower(strArg(p, "host"))
	pathFilter := strings.ToLower(strArg(p, "path"))
	failedOnly := boolArg(p, "failedOnly", false)
	limit := min(max(intArg(p, "limit", 40), 1), 200)

	var matched []contract.DevToolsRequest
	for _, f := range flows.Flows {
		if failedOnly && f.Error == "" && f.Status < 400 {
			continue
		}
		if host != "" && !strings.Contains(strings.ToLower(f.URL), host) {
			continue
		}
		if pathFilter != "" && !strings.Contains(strings.ToLower(f.URL), pathFilter) {
			continue
		}
		matched = append(matched, f)
	}
	if len(matched) > limit {
		matched = matched[len(matched)-limit:]
	}
	var b strings.Builder
	fmt.Fprintf(&b, "mitm available=%v inspectHttps=%v caInstalled=%v totalFlows=%d shown=%d\n",
		st.Available, st.InspectHTTPS, st.CAInstalled, len(flows.Flows), len(matched))
	for _, f := range matched {
		fmt.Fprintf(&b, "%s  %s %s -> %d (%s, %dB) %s\n", f.ID, f.Method, trimRunes(f.URL, 120), f.Status, f.MimeType, f.Size, f.Error)
	}
	return strings.TrimRight(b.String(), "\n"), nil
}

func (m *mcpHandler) inspectMITMFlow(ctx context.Context, prov, id string, p map[string]any) (string, error) {
	flowID := strArg(p, "id")
	if flowID == "" {
		return "", fmt.Errorf("%w: mitm.flow requires id", contract.ErrInvalid)
	}
	ac, err := m.s.agentClient(ctx, prov, id)
	if err != nil {
		return "", err
	}
	f, err := ac.MITMFlow(ctx, flowID)
	if err != nil {
		return "", err
	}
	maxBody := min(max(intArg(p, "maxBodyBytes", 4096), 256), 16384)
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s -> %d %s (%s)\n", f.Method, f.URL, f.Status, f.StatusText, f.MimeType)
	if f.PostData != "" {
		fmt.Fprintf(&b, "requestBody: %s\n", trimRunes(f.PostData, maxBody))
	}
	if f.Body != "" {
		fmt.Fprintf(&b, "responseBody: %s\n", trimRunes(f.Body, maxBody))
	}
	return strings.TrimRight(b.String(), "\n"), nil
}

func (m *mcpHandler) actMITMSet(ctx context.Context, prov, id string, p map[string]any) (string, error) {
	ac, err := m.s.agentClient(ctx, prov, id)
	if err != nil {
		return "", err
	}
	var notes []string
	if on, ok := optBoolArg(p, "inspectHttps"); ok {
		st, err := ac.SetMITM(ctx, contract.SetMITM{InspectHTTPS: on})
		if err != nil {
			return "", err
		}
		notes = append(notes, fmt.Sprintf("inspectHttps=%v caInstalled=%v", st.InspectHTTPS, st.CAInstalled))
	}
	if rawRules, ok := p["rules"]; ok {
		b, err := json.Marshal(rawRules)
		if err != nil {
			return "", err
		}
		var rules []contract.MITMRule
		if err := json.Unmarshal(b, &rules); err != nil {
			return "", fmt.Errorf("%w: invalid rules[]: %w", contract.ErrInvalid, err)
		}
		res, err := ac.SetMITMRules(ctx, contract.MITMRules{Rules: rules})
		if err != nil {
			return "", err
		}
		notes = append(notes, fmt.Sprintf("rules=%d", len(res.Rules)))
	}
	if len(notes) == 0 {
		return "", fmt.Errorf("%w: provide inspectHttps and/or rules[]", contract.ErrInvalid)
	}
	return "mitm updated: " + strings.Join(notes, ", "), nil
}

func (m *mcpHandler) inspectDNSLog(ctx context.Context, prov, id string, p map[string]any) (string, error) {
	ac, err := m.s.agentClient(ctx, prov, id)
	if err != nil {
		return "", err
	}
	st, err := ac.DNS(ctx)
	if err != nil {
		return "", err
	}
	log, err := ac.DNSLog(ctx, int64(intArg(p, "after", 0)))
	if err != nil {
		return "", err
	}
	grep := strings.ToLower(strArg(p, "grep"))
	limit := min(max(intArg(p, "limit", 50), 1), 200)
	var b strings.Builder
	fmt.Fprintf(&b, "dns available=%v rewrites=%d entries=%d\n", st.Available, len(st.Settings.Rewrites), len(log.Items))
	shown := 0
	for i := max(0, len(log.Items)-limit); i < len(log.Items); i++ {
		q := log.Items[i]
		ans := make([]string, 0, len(q.Answers))
		for _, a := range q.Answers {
			ans = append(ans, a.Data)
		}
		if grep != "" && !strings.Contains(strings.ToLower(q.Name+" "+strings.Join(ans, ",")), grep) {
			continue
		}
		fmt.Fprintf(&b, "#%d %s %s -> [%s]\n", q.ID, q.Type, q.Name, strings.Join(ans, ","))
		shown++
	}
	if shown == 0 {
		b.WriteString("(no DNS entries matched)")
	}
	return strings.TrimRight(b.String(), "\n"), nil
}

func (m *mcpHandler) inspectConnectionsLog(ctx context.Context, prov, id string, p map[string]any) (string, error) {
	ac, err := m.s.agentClient(ctx, prov, id)
	if err != nil {
		return "", err
	}
	log, err := ac.ConnectionsLog(ctx, m.s.now().Add(-15*60e9))
	if err != nil {
		return "", err
	}
	limit := min(max(intArg(p, "limit", 50), 1), 200)
	var b strings.Builder
	items := log.Items
	if len(items) > limit {
		items = items[len(items)-limit:]
	}
	for _, c := range items {
		state := "closed"
		if c.End.IsZero() {
			state = "open"
		}
		fmt.Fprintf(&b, "%s %s %s:%d -> %s up=%d down=%d\n",
			state, c.Network, cmp.Or(c.Host, c.Address), c.Port, cmp.Or(c.Outbound, "-"), c.Upload, c.Download)
	}
	if b.Len() == 0 {
		return "no recent connections recorded", nil
	}
	return strings.TrimRight(b.String(), "\n"), nil
}

func (m *mcpHandler) actDNSSet(ctx context.Context, prov, id string, p map[string]any) (string, error) {
	ac, err := m.s.agentClient(ctx, prov, id)
	if err != nil {
		return "", err
	}
	var notes []string
	if _, hasRewrites := p["rewrites"]; hasRewrites || p["ttl"] != nil {
		cur, err := ac.DNS(ctx)
		if err != nil {
			return "", err
		}
		settings := cur.Settings
		if raw, ok := p["rewrites"]; ok {
			b, _ := json.Marshal(raw)
			if err := json.Unmarshal(b, &settings.Rewrites); err != nil {
				return "", fmt.Errorf("%w: invalid rewrites", contract.ErrInvalid)
			}
		}
		if p["ttl"] != nil {
			ttl := max(0, intArg(p, "ttl", int(cur.Settings.MaxTTL)))
			settings.TTLMode = contract.DNSTTLLimit
			settings.MaxTTL = uint32(ttl)
		}
		st, err := ac.SetDNS(ctx, settings)
		if err != nil {
			return "", err
		}
		notes = append(notes, fmt.Sprintf("rewrites=%d maxTtl=%d", len(st.Settings.Rewrites), st.Settings.MaxTTL))
	}
	if boolArg(p, "flush", false) {
		if err := ac.FlushDNS(ctx); err != nil {
			return "", err
		}
		notes = append(notes, "flushed")
	}
	if len(notes) == 0 {
		return "", fmt.Errorf("%w: provide rewrites, ttl or flush=true", contract.ErrInvalid)
	}
	return "dns updated: " + strings.Join(notes, ", "), nil
}

func (m *mcpHandler) inspectDeviceState(ctx context.Context, prov, id string, p map[string]any) (string, error) {
	ac, err := m.s.agentClient(ctx, prov, id)
	if err != nil {
		return "", err
	}
	d, err := ac.Device(ctx)
	if err != nil {
		return "", err
	}
	net, _ := ac.Network(ctx)
	var b strings.Builder
	fmt.Fprintf(&b, "screen=%dx%d rot=%d dark=%v wifi=%v mobile=%v airplane=%v\n",
		d.ScreenWidth, d.ScreenHeight, d.Rotation, d.DarkMode, d.WiFi, d.MobileData, d.AirplaneMode)
	fmt.Fprintf(&b, "location=%s ip=%s country=%s networkProfile=%s locale=%s tz=%s\n",
		cmp.Or(net.Location, "-"), cmp.Or(net.ExternalIP, "-"), cmp.Or(net.Country, "-"),
		cmp.Or(string(d.NetworkProfile), "full"), d.Locale, d.TimeZone)
	if d.Geo != nil {
		fmt.Fprintf(&b, "geo=%.5f,%.5f\n", d.Geo.Latitude, d.Geo.Longitude)
	}
	if boolArg(p, "clipboard", false) {
		if clip, err := ac.Clipboard(ctx); err == nil {
			fmt.Fprintf(&b, "clipboard=%q\n", trimRunes(clip, 500))
		}
	}
	return strings.TrimRight(b.String(), "\n"), nil
}

func (m *mcpHandler) actDeviceSet(ctx context.Context, prov, id string, p map[string]any) (string, error) {
	ac, err := m.s.agentClient(ctx, prov, id)
	if err != nil {
		return "", err
	}
	var notes []string
	if loc := strArg(p, "location"); loc != "" {
		net, err := ac.SetLocation(ctx, loc)
		m.s.emitResult(ctx, audit.Event{Action: audit.SessionLocation, Provider: prov, Session: id, Details: map[string]string{"location": loc}}, err)
		if err != nil {
			return "", err
		}
		notes = append(notes, fmt.Sprintf("location=%s (%s %s)", net.Location, net.ExternalIP, net.Country))
	}
	if clip, ok := p["clipboard"].(string); ok {
		err := ac.SetClipboard(ctx, clip)
		m.s.emitResult(ctx, audit.Event{Action: audit.SessionClipboard, Provider: prov, Session: id}, err)
		if err != nil {
			return "", err
		}
		notes = append(notes, "clipboard set")
	}
	if action := strArg(p, "action"); action != "" {
		if err := ac.DeviceAction(ctx, contract.DeviceAction(action)); err != nil {
			return "", err
		}
		notes = append(notes, "action="+action)
	}
	var ds contract.DeviceSettings
	patch := false
	if dm, ok := optBoolArg(p, "darkMode"); ok {
		ds.DarkMode, patch = &dm, true
	}
	if p["rotation"] != nil {
		r := intArg(p, "rotation", 0)
		ds.Rotation, patch = &r, true
	}
	if np := strArg(p, "networkProfile"); np != "" {
		prof := contract.NetworkProfile(np)
		ds.NetworkProfile, patch = &prof, true
	}
	if nr := strArg(p, "networkRegion"); nr != "" {
		ds.NetworkRegion, patch = &contract.NetworkRegionSettings{Region: nr}, true
	}
	if boolArg(p, "resetGeo", false) {
		ds.ResetGeo, patch = true, true
	} else if g, ok := p["geo"].(map[string]any); ok {
		lat, _ := g["latitude"].(float64)
		lng, _ := g["longitude"].(float64)
		ds.Geo, patch = &contract.GeoPoint{Latitude: lat, Longitude: lng}, true
	}
	if loc := strArg(p, "locale"); loc != "" {
		ds.Locales, patch = []string{loc}, true
	}
	if patch {
		if _, err := ac.UpdateDevice(ctx, ds); err != nil {
			return "", err
		}
		notes = append(notes, "device settings updated")
	}
	if len(notes) == 0 {
		return "", fmt.Errorf("%w: provide location, clipboard, action, darkMode, networkProfile, geo or locale", contract.ErrInvalid)
	}
	return strings.Join(notes, "; "), nil
}

func (m *mcpHandler) actScriptsRun(ctx context.Context, prov, id string, p map[string]any) (string, error) {
	if !m.s.cfg.Scripts.Enabled || !m.s.cfg.MCP.AllowFrida {
		return "", fmt.Errorf("%w: Frida scripts in MCP are disabled", contract.ErrInvalid)
	}
	ac, err := m.s.agentClient(ctx, prov, id)
	if err != nil {
		return "", err
	}
	if strArg(p, "op") == "clear" {
		st, err := ac.SetScripts(ctx, nil)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("cleared session scripts (available=%v)", st.Available), nil
	}
	src := strArg(p, "source")
	if src == "" {
		return "", fmt.Errorf("%w: scripts.run requires source (Frida JS) or op=\"clear\"", contract.ErrInvalid)
	}
	name := cmp.Or(strArg(p, "name"), "mcp-probe")
	params, _ := p["params"].(map[string]any)
	run, err := ac.RunScript(ctx, contract.RunScript{
		Name:    name,
		Source:  src,
		Params:  params,
		Restart: boolArg(p, "restart", false),
		Keep:    boolArg(p, "keep", false),
	})
	if err != nil {
		return "", err
	}
	if !run.OK {
		return "", fmt.Errorf("frida error: %s", run.Error)
	}
	return fmt.Sprintf("frida script %q loaded (check logs.logcat grep=%q for console output)", name, "frida:"+name), nil
}

func (m *mcpHandler) inspectRecordingGet(ctx context.Context, prov, id string, p map[string]any) (string, error) {
	ac, err := m.s.agentClient(ctx, prov, id)
	if err != nil {
		return "", err
	}
	v, entry, err := m.s.recordingLink(ctx, ac, prov, id)
	if err != nil {
		return "", err
	}
	if v.ID == "" {
		return "no recording active on this session yet", nil
	}
	if boolArg(p, "share", false) && entry != nil && v.Share == "" {
		if err := m.s.shareRecording(ctx, entry); err == nil {
			v.Share = strings.TrimRight(m.s.cfg.PublicURL, "/") + "/r/" + entry.share
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "recording=%s active=%v\n", v.ID, v.Active)
	if v.URL != "" {
		fmt.Fprintf(&b, "url=%s\n", v.URL)
	}
	if v.Share != "" {
		fmt.Fprintf(&b, "share=%s\n", v.Share)
	}
	if entry != nil {
		markers := m.s.recordings.markers(ctx, entry.ref)
		if len(markers) > 0 {
			fmt.Fprintf(&b, "markers=%d:", len(markers))
			for _, mk := range markers {
				fmt.Fprintf(&b, "\n  - [%s] %dms (%s) %q", mk.ID, mk.T, mk.Icon, mk.Label)
			}
		}
	}
	return strings.TrimRight(b.String(), "\n"), nil
}

func (m *mcpHandler) actRecordingMark(ctx context.Context, prov, id string, p map[string]any) (string, error) {
	op := cmp.Or(strArg(p, "op"), "mark")
	switch op {
	case "start":
		ev := audit.Event{Action: audit.RecordingStart, Provider: prov, Session: id}
		v, err := m.s.startRecording(ctx, prov, id, &ev)
		m.s.emitResult(ctx, ev, err)
		if err != nil {
			return "", err
		}
		base := strings.TrimRight(m.s.cfg.PublicURL, "/")
		return fmt.Sprintf("recording started: %s (%s/recordings/%s)", v.ID, base, v.ID), nil
	case "stop":
		ac, err := m.s.agentClient(ctx, prov, id)
		if err != nil {
			return "", err
		}
		st, err := ac.StopRecording(ctx)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("recording stopped: %s (duration=%dms)", st.ID, st.Duration), nil
	case "mark":
		in := &sessionMarkerInput{Provider: prov, ID: id}
		in.Body.Label = strArg(p, "label")
		in.Body.Icon = cmp.Or(strArg(p, "icon"), "pin")
		ev := audit.Event{Action: audit.RecordingMarker, Provider: prov, Session: id}
		res, err := m.s.addSessionMarker(ctx, in, &ev)
		m.s.emitResult(ctx, ev, err)
		if err != nil {
			return "", err
		}
		base := strings.TrimRight(m.s.cfg.PublicURL, "/")
		out := fmt.Sprintf("marker %s at %dms (%s): %s", res.Marker.ID, res.Marker.T, res.Marker.Icon, base+"/recordings/"+res.Recording+markerHash(res.Marker))
		return out, nil
	default:
		return "", fmt.Errorf("%w: recording.mark op must be start|stop|mark", contract.ErrInvalid)
	}
}

func (m *mcpHandler) actADBRun(ctx context.Context, prov, id string, p map[string]any) (string, error) {
	if !m.s.cfg.MCP.AllowADB {
		return "", fmt.Errorf("%w: adb.run in MCP is disabled", contract.ErrInvalid)
	}
	cmd := strArg(p, "cmd")
	if cmd == "" {
		return "", fmt.Errorf("%w: adb.run requires cmd", contract.ErrInvalid)
	}
	ac, err := m.s.agentClient(ctx, prov, id)
	if err != nil {
		return "", err
	}
	res, err := ac.ADBRun(ctx, contract.ADBRunRequest{
		Cmd:       cmd,
		TimeoutMS: intArg(p, "timeoutMs", 15000),
	})
	if err != nil {
		return "", err
	}
	out := strings.TrimSpace(res.Output)
	if res.Truncated {
		out += "\n... [output truncated at 64 KiB]"
	}
	if out == "" {
		return fmt.Sprintf("exit=%d", res.ExitCode), nil
	}
	return fmt.Sprintf("exit=%d\n%s", res.ExitCode, out), nil
}

func (m *mcpHandler) actConnectSetup(ctx context.Context, p map[string]any) (string, error) {
	need := strArg(p, "need")
	sessHandle := strArg(p, "session")
	who, _ := auth.FromContext(ctx)
	base := strings.TrimRight(m.s.cfg.PublicURL, "/")

	switch need {
	case "adb":
		var lines []string
		lines = append(lines, fmt.Sprintf("ssh.enabled=%v allowADB=%v allowBrowserADB=%v",
			m.s.cfg.SSH.Enabled, m.s.cfg.SSH.AllowADB, m.s.cfg.ADB.Browser))
		if m.s.ca != nil && sessHandle != "" {
			prov, sid, err := parseSessionHandle(sessHandle)
			if err == nil {
				if comps, err := m.s.computers(ctx, who.User); err == nil {
					for _, c := range comps {
						for _, a := range c.ADB {
							if a.Session == prov+"/"+sid {
								lines = append(lines, fmt.Sprintf("serial 127.0.0.1:%d (%s) · adb -s 127.0.0.1:%d ...", a.Port, c.Hostname, a.Port))
							}
						}
					}
				}
			}
		}
		lines = append(lines, "policy=allowlist over SSH/connect; direct remote MCP shell is available via holtdroid_act {action:\"adb.run\", session:\"...\", params:{cmd:\"...\"}}")
		if base != "" {
			lines = append(lines, "for automatic local ADB + port relay run: holtdroid mcp --portal "+base)
		}
		return strings.Join(lines, "\n"), nil
	case "ports":
		if m.s.ca == nil {
			return "", fmt.Errorf("%w: SSH gateway is disabled", contract.ErrInvalid)
		}
		comps, err := m.s.computers(ctx, who.User)
		if err != nil {
			return "", err
		}
		if len(comps) == 0 {
			return "no computer currently enrolled via holtdroid connect; run holtdroid mcp or enroll on the portal's Computers page", nil
		}
		targetComp := comps[0]
		ports := slices.Clone(targetComp.Published)
		for _, add := range intSliceArg(p, "publish") {
			if !slices.Contains(ports, add) {
				ports = append(ports, add)
			}
		}
		for _, rm := range intSliceArg(p, "unpublish") {
			ports = slices.DeleteFunc(ports, func(x int) bool { return x == rm })
		}
		if err := m.s.setPublished(ctx, who.User, targetComp.ID, ports); err != nil {
			return "", err
		}
		return fmt.Sprintf("published ports on %s (%s): %v", targetComp.Hostname, targetComp.ID, ports), nil
	case "devtools":
		if sessHandle == "" {
			return "", fmt.Errorf("%w: connect.setup need=devtools requires session", contract.ErrInvalid)
		}
		prov, sid, err := parseSessionHandle(sessHandle)
		if err != nil {
			return "", err
		}
		if _, _, err := m.s.ownedSession(ctx, prov, sid); err != nil {
			return "", err
		}
		ac, err := m.s.agentClient(ctx, prov, sid)
		if err != nil {
			return "", err
		}
		targets, err := ac.Targets(ctx)
		if err != nil {
			return "", err
		}
		if len(targets) == 0 {
			return "no WebView/Chrome DevTools sockets open yet on " + sessHandle, nil
		}
		sock := targets[0].Socket
		wsScheme := "wss"
		hostPart := strings.TrimPrefix(strings.TrimPrefix(base, "https://"), "http://")
		if strings.HasPrefix(base, "http://") {
			wsScheme = "ws"
		}
		wsEndpoint := fmt.Sprintf("%s://%s/s/%s/%s/devtools/%s/browser", wsScheme, hostPart, prov, sid, sock)
		return fmt.Sprintf("socket=%s process=%s\nBuilt-in MCP path: use holtdroid_inspect web.dom + holtdroid_act web.run.\nExternal chrome-devtools-mcp handoff:\n  npx -y chrome-devtools-mcp --wsEndpoint %s --wsHeaders '{\"Authorization\":\"Bearer ${HOLTDROID_TOKEN}\"}' --slim",
			sock, targets[0].Process, wsEndpoint), nil
	case "client":
		mcpURL := cmp.Or(base, "https://holtdroid.example.com") + "/api/v1/mcp"
		return fmt.Sprintf("Claude Code (HTTP PAT):\n  claude mcp add --transport http holtdroid %s --header \"Authorization: Bearer ${HOLTDROID_TOKEN}\"\nClaude Code (local bridge with ADB & ports):\n  claude mcp add holtdroid -- holtdroid mcp --portal %s\nInstall agent skill:\n  holtdroid skill install --portal %s",
			mcpURL, cmp.Or(base, "https://holtdroid.example.com"), cmp.Or(base, "https://holtdroid.example.com")), nil
	default:
		return "", fmt.Errorf("%w: need must be adb|ports|devtools|client", contract.ErrInvalid)
	}
}
