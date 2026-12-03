package api

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/holtdroid/holtdroid/audit"
	"github.com/holtdroid/holtdroid/contract"
	"github.com/holtdroid/holtdroid/internal/auth"
	"github.com/holtdroid/holtdroid/mcpfmt"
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
	steps, budgetMS, maxWaitMS, err := parseDeviceSteps(p["steps"])
	if err != nil {
		return mcpOutcome{}, err
	}
	observe := cmp.Or(strArg(p, "observe"), "diff")
	switch observe {
	case "diff", "tree", "shot", "diff+shot", "tree+shot", "none":
	default:
		return mcpOutcome{}, fmt.Errorf("%w: observe must be diff, tree, shot, diff+shot, tree+shot, or none (got %q)", contract.ErrInvalid, observe)
	}
	if boolArg(p, "shot", false) {
		switch observe {
		case "none":
			observe = "shot"
		case "tree":
			observe = "tree+shot"
		case "diff":
			observe = "diff+shot"
		}
	}
	var timeoutMS int
	if raw, hasTimeout := p["timeoutMs"]; hasTimeout && raw != nil {
		timeoutMS = intArg(p, "timeoutMs", 20000)
		if timeoutMS < 100 || timeoutMS > 180000 {
			return mcpOutcome{}, fmt.Errorf("%w: timeoutMs must be between 100 and 180000ms (got %d)", contract.ErrInvalid, timeoutMS)
		}
		if maxWaitMS > timeoutMS {
			return mcpOutcome{}, fmt.Errorf("%w: timeoutMs (%d) is smaller than wait.timeoutMs (%d); increase or omit timeoutMs", contract.ErrInvalid, timeoutMS, maxWaitMS)
		}
	} else {
		timeoutMS = min(max(20000, budgetMS+15000), 180000)
	}

	ac, err := m.s.agentClient(ctx, prov, id)
	if err != nil {
		return mcpOutcome{}, err
	}
	res, err := ac.DeviceAct(ctx, contract.DeviceActRequest{
		Steps:     steps,
		Observe:   observe,
		TimeoutMS: timeoutMS,
	})
	if err != nil {
		return mcpOutcome{}, err
	}
	if !res.OK {
		return mcpOutcome{}, fmt.Errorf("step %d failed after %d completed: %s", res.FailedStep, res.Completed, res.Error)
	}
	out := mcpOutcome{image: res.Screenshot}
	if len(res.Screenshot) > 0 {
		out.mime = "image/jpeg"
	}
	if observe == "shot" {
		out.text = fmt.Sprintf("ok %d step(s) · scale=%.4f", res.Completed, cmp.Or(res.Scale, 1.0))
		return out, nil
	}
	if observe == "none" || res.After == nil {
		out.text = fmt.Sprintf("ok %d step(s)", res.Completed)
		return out, nil
	}
	afterFmt := mcpfmt.FormatUI(*res.After, "", 150)
	shotNote := ""
	if len(res.Screenshot) > 0 {
		shotNote = fmt.Sprintf(" · shot scale=%.4f", cmp.Or(res.Scale, 1.0))
	}
	if strings.HasPrefix(observe, "tree") || res.Before == nil {
		out.text = fmt.Sprintf("ok %d step(s)%s\n%s", res.Completed, shotNote, afterFmt.Text)
		return out, nil
	}
	beforeFmt := mcpfmt.FormatUI(*res.Before, "", 150)
	out.text = fmt.Sprintf("ok %d step(s)%s\n%s", res.Completed, shotNote, mcpfmt.DiffUI(beforeFmt, afterFmt))
	return out, nil
}

func parseDeviceSteps(raw any) ([]contract.DeviceActStep, int, int, error) {
	arr, ok := raw.([]any)
	if !ok || len(arr) == 0 {
		return nil, 0, 0, fmt.Errorf("%w: ui.run requires non-empty steps[]", contract.ErrInvalid)
	}
	steps := make([]contract.DeviceActStep, 0, len(arr))
	totalWaitMS, maxWaitMS := 0, 0
	for i, item := range arr {
		obj, ok := item.(map[string]any)
		if !ok {
			return nil, 0, 0, fmt.Errorf("%w: steps[%d] must be an object", contract.ErrInvalid, i)
		}
		var step contract.DeviceActStep
		switch {
		case obj["tap"] != nil:
			t, err := parseActTarget(obj["tap"])
			if err != nil {
				return nil, 0, 0, fmt.Errorf("steps[%d].tap: %w", i, err)
			}
			step.Tap = &t
		case obj["long"] != nil:
			t, err := parseActTarget(obj["long"])
			if err != nil {
				return nil, 0, 0, fmt.Errorf("steps[%d].long: %w", i, err)
			}
			step.LongPress = &t
		case obj["swipe"] != nil:
			s, err := parseActSwipe(obj["swipe"])
			if err != nil {
				return nil, 0, 0, fmt.Errorf("steps[%d].swipe: %w", i, err)
			}
			step.Swipe = &s
		case obj["scroll"] != nil:
			b, _ := json.Marshal(obj["scroll"])
			var sc contract.ActScroll
			if json.Unmarshal(b, &sc) != nil {
				return nil, 0, 0, fmt.Errorf("%w: steps[%d].scroll is invalid", contract.ErrInvalid, i)
			}
			step.Scroll = &sc
		case obj["type"] != nil:
			switch v := obj["type"].(type) {
			case string:
				step.Type = &contract.ActType{Text: v, Ref: strArg(obj, "ref"), Submit: boolArg(obj, "submit", false)}
			case map[string]any:
				step.Type = &contract.ActType{Text: strArg(v, "text"), Ref: strArg(v, "ref"), Submit: boolArg(v, "submit", false)}
			default:
				return nil, 0, 0, fmt.Errorf("%w: steps[%d].type must be string or {text, ref?, submit?}", contract.ErrInvalid, i)
			}
		case obj["key"] != nil:
			k, ok := obj["key"].(string)
			if !ok || strings.TrimSpace(k) == "" {
				return nil, 0, 0, fmt.Errorf("%w: steps[%d].key must be a non-empty string", contract.ErrInvalid, i)
			}
			step.Key = k
		case obj["wait"] != nil:
			b, _ := json.Marshal(obj["wait"])
			var w contract.ActWait
			if json.Unmarshal(b, &w) != nil {
				return nil, 0, 0, fmt.Errorf("%w: steps[%d].wait is invalid", contract.ErrInvalid, i)
			}
			if w.Text == "" && w.ID == "" && w.Gone == "" && w.Activity == "" {
				return nil, 0, 0, fmt.Errorf("%w: steps[%d].wait requires text, id, gone, or activity", contract.ErrInvalid, i)
			}
			if w.TimeoutMS != 0 && (w.TimeoutMS < 100 || w.TimeoutMS > 120000) {
				return nil, 0, 0, fmt.Errorf("%w: steps[%d].wait.timeoutMs must be between 100 and 120000ms (got %d)", contract.ErrInvalid, i, w.TimeoutMS)
			}
			stepWait := w.TimeoutMS
			if stepWait <= 0 {
				stepWait = 10000
			}
			totalWaitMS += stepWait
			maxWaitMS = max(maxWaitMS, stepWait)
			step.Wait = &w
		case obj["app"] != nil:
			a, _ := obj["app"].(string)
			step.App = contract.AppAction(a)
		case obj["open"] != nil:
			step.Open, _ = obj["open"].(string)
		case obj["sleep"] != nil, obj["sleepMs"] != nil:
			ms := intArg(obj, "sleepMs", intArg(obj, "sleep", 0))
			if ms < 0 || ms > 30000 {
				return nil, 0, 0, fmt.Errorf("%w: steps[%d].sleepMs must be between 0 and 30000ms (got %d)", contract.ErrInvalid, i, ms)
			}
			step.SleepMS = ms
			totalWaitMS += ms
		default:
			return nil, 0, 0, fmt.Errorf("%w: steps[%d] has unknown key (expected tap, long, swipe, scroll, type, key, wait, app, open, sleepMs)", contract.ErrInvalid, i)
		}
		steps = append(steps, step)
	}
	return steps, totalWaitMS, maxWaitMS, nil
}

func parseActTarget(v any) (contract.ActTarget, error) {
	switch t := v.(type) {
	case string:
		if strings.TrimSpace(t) == "" {
			return contract.ActTarget{}, fmt.Errorf("%w: ref string must not be empty", contract.ErrInvalid)
		}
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
		res := contract.ActTarget{
			Ref:  strArg(t, "ref"),
			Text: strArg(t, "text"),
			ID:   strArg(t, "id"),
			Desc: strArg(t, "desc"),
		}
		if _, hasX := t["x"]; hasX {
			x := intArg(t, "x", 0)
			y := intArg(t, "y", 0)
			res.X, res.Y = &x, &y
		}
		if res.Ref == "" && res.Text == "" && res.ID == "" && res.Desc == "" && res.X == nil {
			return contract.ActTarget{}, fmt.Errorf("%w: target object requires ref, {x,y}, text, id, or desc", contract.ErrInvalid)
		}
		return res, nil
	}
	return contract.ActTarget{}, fmt.Errorf("%w: target must be ref string (\"e12\"), [x,y], or {text|id|desc}", contract.ErrInvalid)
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

func parseStringSlice(v any) []string {
	switch t := v.(type) {
	case []string:
		return t
	case []any:
		out := make([]string, 0, len(t))
		for _, item := range t {
			if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, strings.TrimSpace(s))
			}
		}
		return out
	case string:
		var out []string
		for part := range strings.SplitSeq(t, ",") {
			if part = strings.TrimSpace(part); part != "" {
				out = append(out, part)
			}
		}
		return out
	}
	return nil
}

func (m *mcpHandler) inspectWebDOM(ctx context.Context, prov, id string, p map[string]any) (string, error) {
	ac, err := m.s.agentClient(ctx, prov, id)
	if err != nil {
		return "", err
	}
	req := contract.CDPRequest{
		Socket:    strArg(p, "socket"),
		TargetID:  strArg(p, "target"),
		Op:        "snapshot",
		Attrs:     parseStringSlice(p["attrs"]),
		Selectors: boolArg(p, "selectors", false) || p["attrs"] != nil,
		MaxNodes:  intArg(p, "maxNodes", 150),
	}
	if ref := cmp.Or(p["ref"], p["selector"]); ref != nil {
		req.NodeID, req.Selector = parseWebRef(ref)
	}
	resp, err := ac.DevToolsCDP(ctx, req)
	if err != nil {
		return "", err
	}
	return mcpfmt.FormatAXTree(resp, strArg(p, "find"), intArg(p, "maxNodes", 150)), nil
}

func (m *mcpHandler) inspectWebFind(ctx context.Context, prov, id string, p map[string]any) (string, error) {
	query := strArg(p, "query")
	role := strArg(p, "role")
	if query == "" && role == "" {
		return "", fmt.Errorf("%w: web.find requires query or role", contract.ErrInvalid)
	}
	ac, err := m.s.agentClient(ctx, prov, id)
	if err != nil {
		return "", err
	}
	resp, err := ac.DevToolsCDP(ctx, contract.CDPRequest{
		Socket:   strArg(p, "socket"),
		TargetID: strArg(p, "target"),
		Op:       "find",
		Query:    query,
		Role:     role,
		Attrs:    parseStringSlice(p["attrs"]),
		MaxNodes: intArg(p, "limit", 30),
	})
	if err != nil {
		return "", err
	}
	return mcpfmt.FormatWebFind(resp, cmp.Or(query, role)), nil
}

func (m *mcpHandler) inspectWebText(ctx context.Context, prov, id string, p map[string]any) (string, error) {
	ac, err := m.s.agentClient(ctx, prov, id)
	if err != nil {
		return "", err
	}
	req := contract.CDPRequest{
		Socket:   strArg(p, "socket"),
		TargetID: strArg(p, "target"),
		Op:       "text",
		MaxNodes: intArg(p, "maxChars", 12000),
	}
	if ref := cmp.Or(p["ref"], p["selector"]); ref != nil {
		req.NodeID, req.Selector = parseWebRef(ref)
	}
	resp, err := ac.DevToolsCDP(ctx, req)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(resp.Result) == "" {
		return "(no visible text on target)", nil
	}
	return resp.Result, nil
}

func (m *mcpHandler) inspectWebSelectors(ctx context.Context, prov, id string, p map[string]any) (string, error) {
	ac, err := m.s.agentClient(ctx, prov, id)
	if err != nil {
		return "", err
	}
	req := contract.CDPRequest{
		Socket:   strArg(p, "socket"),
		TargetID: strArg(p, "target"),
		Op:       "selectors",
		Text:     strArg(p, "text"),
		Role:     strArg(p, "role"),
	}
	if ref := cmp.Or(p["ref"], p["selector"]); ref != nil {
		req.NodeID, req.Selector = parseWebRef(ref)
	}
	if req.NodeID == 0 && req.Selector == "" && req.Text == "" && req.Role == "" {
		return "", fmt.Errorf("%w: web.selectors requires ref (\"w12\"), selector, text, or role", contract.ErrInvalid)
	}
	resp, err := ac.DevToolsCDP(ctx, req)
	if err != nil {
		return "", err
	}
	return mcpfmt.FormatWebSelectors(resp.Result, resp), nil
}

func (m *mcpHandler) inspectWebShot(ctx context.Context, prov, id string, p map[string]any) (mcpOutcome, error) {
	ac, err := m.s.agentClient(ctx, prov, id)
	if err != nil {
		return mcpOutcome{}, err
	}
	req := contract.CDPRequest{
		Socket:   strArg(p, "socket"),
		TargetID: strArg(p, "target"),
		Op:       "shot",
		Quality:  intArg(p, "quality", 80),
	}
	if ref := cmp.Or(p["ref"], p["selector"]); ref != nil {
		req.NodeID, req.Selector = parseWebRef(ref)
	}
	if rawPad, ok := p["padding"].(float64); ok {
		req.Padding = rawPad
	}
	if rectRaw, ok := p["rect"].([]any); ok && len(rectRaw) == 4 {
		req.Rect = []float64{numAt(rectRaw, 0), numAt(rectRaw, 1), numAt(rectRaw, 2), numAt(rectRaw, 3)}
	}
	resp, err := ac.DevToolsCDP(ctx, req)
	if err != nil {
		return mcpOutcome{}, err
	}
	return mcpOutcome{
		text:  fmt.Sprintf("webview screenshot target=%s url=%s bytes=%d", resp.Target.ID, resp.URL, len(resp.Screenshot)),
		image: resp.Screenshot,
		mime:  "image/jpeg",
	}, nil
}

func parseWebTargetInto(v any, req *contract.CDPRequest, name string) error {
	switch t := v.(type) {
	case string:
		req.NodeID, req.Selector = parseWebRef(t)
		if req.NodeID == 0 && req.Selector == "" {
			return fmt.Errorf("%w: %s string must not be empty", contract.ErrInvalid, name)
		}
		return nil
	case []any:
		if len(t) == 2 {
			x, ok1 := t[0].(float64)
			y, ok2 := t[1].(float64)
			if ok1 && ok2 {
				req.X, req.Y = &x, &y
				return nil
			}
		}
	case map[string]any:
		if ref := cmp.Or(t["ref"], t["target"], t["selector"]); ref != nil {
			req.NodeID, req.Selector = parseWebRef(ref)
		}
		req.Text = strArg(t, "text")
		req.Role = strArg(t, "role")
		if _, hasX := t["x"]; hasX {
			x, _ := t["x"].(float64)
			y, _ := t["y"].(float64)
			req.X, req.Y = &x, &y
		} else if _, hasOX := t["offsetX"]; hasOX {
			x, _ := t["offsetX"].(float64)
			y, _ := t["offsetY"].(float64)
			req.X, req.Y = &x, &y
		}
		if req.NodeID == 0 && req.Selector == "" && req.Text == "" && req.Role == "" && req.X == nil {
			return fmt.Errorf("%w: %s requires ref (\"w12\"), selector, text, or [x,y]", contract.ErrInvalid, name)
		}
		return nil
	}
	return fmt.Errorf("%w: %s must be ref (\"w12\"), selector, [x,y], or {ref|selector|text|x,y}", contract.ErrInvalid, name)
}

func (m *mcpHandler) actWebRun(ctx context.Context, prov, id string, p map[string]any) (mcpOutcome, error) {
	arr, ok := p["steps"].([]any)
	if !ok || len(arr) == 0 {
		return mcpOutcome{}, fmt.Errorf("%w: web.run requires non-empty steps[]", contract.ErrInvalid)
	}
	observe := cmp.Or(strArg(p, "observe"), "diff")
	switch observe {
	case "diff", "dom", "shot", "diff+shot", "dom+shot", "none":
	default:
		return mcpOutcome{}, fmt.Errorf("%w: observe must be diff, dom, shot, diff+shot, dom+shot, or none (got %q)", contract.ErrInvalid, observe)
	}
	if boolArg(p, "shot", false) {
		switch observe {
		case "none":
			observe = "shot"
		case "dom":
			observe = "dom+shot"
		case "diff":
			observe = "diff+shot"
		}
	}
	wantShot := observe == "shot" || observe == "diff+shot" || observe == "dom+shot"
	wantDOM := observe == "dom" || observe == "dom+shot"
	wantDiff := observe == "diff" || observe == "diff+shot"

	stepTimeout := 30000
	if raw, has := p["timeoutMs"]; has && raw != nil {
		stepTimeout = intArg(p, "timeoutMs", 30000)
		if stepTimeout < 100 || stepTimeout > 180000 {
			return mcpOutcome{}, fmt.Errorf("%w: timeoutMs must be between 100 and 180000ms (got %d)", contract.ErrInvalid, stepTimeout)
		}
	}

	ac, err := m.s.agentClient(ctx, prov, id)
	if err != nil {
		return mcpOutcome{}, err
	}
	socket, targetID := strArg(p, "socket"), strArg(p, "target")
	var before *contract.CDPResponse
	if wantDiff {
		if snap, serr := ac.DevToolsCDP(ctx, contract.CDPRequest{Socket: socket, TargetID: targetID, Op: "snapshot"}); serr == nil {
			before = &snap
		}
	}
	var outputs []string
	var last contract.CDPResponse
	for i, item := range arr {
		obj, ok := item.(map[string]any)
		if !ok {
			return mcpOutcome{}, fmt.Errorf("%w: steps[%d] must be an object", contract.ErrInvalid, i)
		}
		req := contract.CDPRequest{Socket: socket, TargetID: targetID, TimeoutMS: stepTimeout}
		switch {
		case obj["click"] != nil:
			req.Op = "click"
			if err := parseWebTargetInto(obj["click"], &req, fmt.Sprintf("steps[%d].click", i)); err != nil {
				return mcpOutcome{}, err
			}
		case obj["tap"] != nil:
			req.Op = "tap"
			if err := parseWebTargetInto(obj["tap"], &req, fmt.Sprintf("steps[%d].tap", i)); err != nil {
				return mcpOutcome{}, err
			}
		case obj["fill"] != nil:
			req.Op = "fill"
			fobj, ok := obj["fill"].(map[string]any)
			if !ok {
				return mcpOutcome{}, fmt.Errorf("%w: steps[%d].fill must be {target, value}", contract.ErrInvalid, i)
			}
			if err := parseWebTargetInto(cmp.Or(fobj["target"], fobj["ref"], fobj["selector"]), &req, fmt.Sprintf("steps[%d].fill.target", i)); err != nil {
				return mcpOutcome{}, err
			}
			req.Value, _ = fobj["value"].(string)
		case obj["select"] != nil:
			req.Op = "select"
			sobj, ok := obj["select"].(map[string]any)
			if !ok {
				return mcpOutcome{}, fmt.Errorf("%w: steps[%d].select must be {target, value|label|index|checked}", contract.ErrInvalid, i)
			}
			if err := parseWebTargetInto(cmp.Or(sobj["target"], sobj["ref"], sobj["selector"]), &req, fmt.Sprintf("steps[%d].select.target", i)); err != nil {
				return mcpOutcome{}, err
			}
			req.Value = strArg(sobj, "value")
			req.Label = strArg(sobj, "label")
			if rawIdx, ok := sobj["index"].(float64); ok {
				idx := int(rawIdx)
				req.Index = &idx
			}
			if rawChk, ok := sobj["checked"].(bool); ok {
				req.Checked = &rawChk
			}
		case obj["scroll"] != nil:
			req.Op = "scroll"
			switch sc := obj["scroll"].(type) {
			case string:
				req.Direction = sc
			case map[string]any:
				if ref := cmp.Or(sc["target"], sc["ref"], sc["selector"]); ref != nil {
					if err := parseWebTargetInto(ref, &req, fmt.Sprintf("steps[%d].scroll.target", i)); err != nil {
						return mcpOutcome{}, err
					}
				}
				req.Direction = cmp.Or(strArg(sc, "direction"), strArg(sc, "dir"))
				if dx, ok := sc["deltaX"].(float64); ok {
					req.DeltaX = dx
				}
				if dy, ok := sc["deltaY"].(float64); ok {
					req.DeltaY = dy
				}
				if amt, ok := sc["amount"].(float64); ok && amt != 0 && req.DeltaX == 0 && req.DeltaY == 0 {
					switch strings.ToLower(cmp.Or(req.Direction, "down")) {
					case "up":
						req.DeltaY = -amt
					case "left":
						req.DeltaX = -amt
					case "right":
						req.DeltaX = amt
					default:
						req.DeltaY = amt
					}
				}
			default:
				return mcpOutcome{}, fmt.Errorf("%w: steps[%d].scroll must be \"up\"|\"down\"|\"left\"|\"right\" or object", contract.ErrInvalid, i)
			}
		case obj["key"] != nil:
			k, ok := obj["key"].(string)
			if !ok || strings.TrimSpace(k) == "" {
				return mcpOutcome{}, fmt.Errorf("%w: steps[%d].key must be a non-empty key name", contract.ErrInvalid, i)
			}
			req.Op = "key"
			req.Key = k
		case obj["type"] != nil:
			req.Op = "type"
			switch v := obj["type"].(type) {
			case string:
				req.Value = v
				req.Submit = boolArg(obj, "submit", false)
				if ref := cmp.Or(obj["target"], obj["ref"], obj["selector"]); ref != nil {
					if err := parseWebTargetInto(ref, &req, fmt.Sprintf("steps[%d].type.ref", i)); err != nil {
						return mcpOutcome{}, err
					}
				}
			case map[string]any:
				req.Value = strArg(v, "text")
				req.Submit = boolArg(v, "submit", false)
				if ref := cmp.Or(v["target"], v["ref"], v["selector"]); ref != nil {
					if err := parseWebTargetInto(ref, &req, fmt.Sprintf("steps[%d].type.target", i)); err != nil {
						return mcpOutcome{}, err
					}
				}
			default:
				return mcpOutcome{}, fmt.Errorf("%w: steps[%d].type must be string or {text, target?, submit?}", contract.ErrInvalid, i)
			}
		case obj["navigate"] != nil:
			req.Op = "navigate"
			req.URL, _ = obj["navigate"].(string)
		case obj["wait"] != nil:
			req.Op = "wait"
			wobj, ok := obj["wait"].(map[string]any)
			if !ok {
				return mcpOutcome{}, fmt.Errorf("%w: steps[%d].wait must be {selector|text|js|gone, timeoutMs?}", contract.ErrInvalid, i)
			}
			req.Selector = strArg(wobj, "selector")
			req.Value = strArg(wobj, "text")
			req.JS = strArg(wobj, "js")
			req.Gone = strArg(wobj, "gone")
			waitMS := min(stepTimeout, 10000)
			if raw, has := wobj["timeoutMs"]; has && raw != nil {
				waitMS = intArg(wobj, "timeoutMs", 10000)
			}
			if waitMS < 100 || waitMS > 180000 {
				return mcpOutcome{}, fmt.Errorf("%w: steps[%d].wait.timeoutMs must be between 100 and 180000ms (got %d)", contract.ErrInvalid, i, waitMS)
			}
			if req.Selector == "" && req.Value == "" && req.JS == "" && req.Gone == "" && wobj["timeoutMs"] == nil {
				return mcpOutcome{}, fmt.Errorf("%w: steps[%d].wait requires selector, text, js, gone, or timeoutMs", contract.ErrInvalid, i)
			}
			req.TimeoutMS = waitMS
		case obj["eval"] != nil:
			if !m.s.cfg.MCP.AllowEval {
				return mcpOutcome{}, fmt.Errorf("%w: JavaScript eval is disabled (mcp.allowEval=false)", contract.ErrInvalid)
			}
			expr, ok := obj["eval"].(string)
			if !ok || strings.TrimSpace(expr) == "" {
				return mcpOutcome{}, fmt.Errorf("%w: steps[%d].eval must be a non-empty JS string", contract.ErrInvalid, i)
			}
			req.Op = "eval"
			req.Expr = expr
		default:
			return mcpOutcome{}, fmt.Errorf("%w: steps[%d] has unknown key (expected click, tap, fill, select, scroll, key, type, navigate, wait, eval)", contract.ErrInvalid, i)
		}
		resp, err := ac.DevToolsCDP(ctx, req)
		if err != nil {
			return mcpOutcome{}, fmt.Errorf("web step %d (%s): %w", i+1, req.Op, err)
		}
		if resp.Exception != "" {
			return mcpOutcome{}, fmt.Errorf("web step %d JS exception: %s", i+1, resp.Exception)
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
	if wantDOM || wantDiff {
		if snap, err := ac.DevToolsCDP(ctx, contract.CDPRequest{Socket: socket, TargetID: targetID, Op: "snapshot"}); err == nil {
			b.WriteByte('\n')
			if wantDiff && before != nil {
				b.WriteString(mcpfmt.DiffAXTree(*before, snap))
			} else {
				b.WriteString(mcpfmt.FormatAXTree(snap, "", 120))
			}
		}
	}
	out := mcpOutcome{text: b.String()}
	if wantShot {
		if shotResp, err := ac.DevToolsCDP(ctx, contract.CDPRequest{Socket: socket, TargetID: targetID, Op: "shot"}); err == nil && len(shotResp.Screenshot) > 0 {
			out.image = shotResp.Screenshot
			out.mime = "image/jpeg"
			out.text += fmt.Sprintf("\nshot bytes=%d", len(shotResp.Screenshot))
		} else if data, scale, ct, err := ac.ScreenshotScaled(ctx, contract.ScreenshotOptions{MaxSize: 1024, Format: "jpeg", Quality: 70}); err == nil {
			out.image = data
			out.mime = ct
			out.text += fmt.Sprintf("\nshot scale=%.4f", scale)
		}
	}
	return out, nil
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
		reqID := strArg(p, "requestId")
		sum, err := ac.DevToolsSummary(ctx, contract.DevToolsSummaryQuery{
			Kind:        kind,
			Target:      strArg(p, "target"),
			Grep:        strArg(p, "grep"),
			Pattern:     strArg(p, "pattern"),
			URLPattern:  strArg(p, "urlPattern"),
			RequestID:   reqID,
			OnlyErrors:  boolArg(p, "onlyErrors", false),
			FailedOnly:  boolArg(p, "failedOnly", false),
			IncludeBody: boolArg(p, "includeBody", false) || reqID != "",
			Limit:       intArg(p, "limit", 40),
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
				return "no matching WebView console lines captured yet", nil
			}
			return strings.TrimRight(b.String(), "\n"), nil
		}
		if reqID != "" && len(sum.Requests) > 0 && sum.Requests[0].Request != nil {
			r := sum.Requests[0].Request
			fmt.Fprintf(&b, "%s  %s %s -> %d %s (%s, %dB) target=%s\n", r.ID, r.Method, r.URL, r.Status, r.StatusText, r.MimeType, r.Size, sum.Requests[0].Target)
			if r.Error != "" {
				fmt.Fprintf(&b, "error: %s\n", r.Error)
			}
			if r.PostData != "" {
				fmt.Fprintf(&b, "requestBody: %s\n", trimRunes(r.PostData, 8192))
			}
			switch {
			case r.Body != "":
				fmt.Fprintf(&b, "responseBody: %s\n", trimRunes(r.Body, 8192))
			case r.BodySkipped != "":
				fmt.Fprintf(&b, "responseBody: <skipped: %s>\n", r.BodySkipped)
			}
			return strings.TrimRight(b.String(), "\n"), nil
		}
		for _, e := range sum.Requests {
			if e.Request == nil {
				continue
			}
			r := e.Request
			fmt.Fprintf(&b, "%s  [%s] %s %s -> %d (%dB) %s\n", r.ID, e.Target, r.Method, trimRunes(r.URL, 120), r.Status, r.Size, r.Error)
			if boolArg(p, "includeBody", false) && r.Body != "" {
				fmt.Fprintf(&b, "  body: %s\n", trimRunes(r.Body, 512))
			}
		}
		if b.Len() == 0 {
			return "no matching WebView CDP network requests captured yet", nil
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
	host := strings.ToLower(strArg(p, "host"))
	pathFilter := strings.ToLower(strArg(p, "path"))
	failedOnly := boolArg(p, "failedOnly", false)
	limit := min(max(intArg(p, "limit", 40), 1), 200)
	keep := func(f contract.DevToolsRequest) bool {
		if failedOnly && f.Error == "" && f.Status < 400 {
			return false
		}
		u := strings.ToLower(f.URL)
		return (host == "" || strings.Contains(u, host)) && (pathFilter == "" || strings.Contains(u, pathFilter))
	}
	flows, matched, err := waitMITMFlows(ctx, contract.MITMQuery{
		Since: int64(intArg(p, "since", 0)), SinceTime: int64(intArg(p, "sinceTime", 0)),
		Method: strArg(p, "method"), Status: strArg(p, "status"), ContentType: strArg(p, "contentType"),
		Wait: min(max(intArg(p, "waitMs", 0), 0), contract.MaxMITMWait),
	}, keep, ac.MITMFlows)
	if err != nil {
		return "", err
	}
	if len(matched) > limit {
		matched = matched[len(matched)-limit:]
	}
	var b strings.Builder
	fmt.Fprintf(&b, "mitm available=%v inspectHttps=%v caInstalled=%v totalFlows=%d shown=%d last=%d\n",
		st.Available, st.InspectHTTPS, st.CAInstalled, len(flows.Flows), len(matched), flows.Last)
	for _, f := range matched {
		fmt.Fprintf(&b, "#%d %s  %s %s -> %d (%s, %dB) %s\n", f.Seq, f.ID, f.Method, trimRunes(f.URL, 120), f.Status, f.MimeType, f.Size, f.Error)
	}
	return strings.TrimRight(b.String(), "\n"), nil
}

func waitMITMFlows(ctx context.Context, q contract.MITMQuery, keep func(contract.DevToolsRequest) bool,
	fetch func(context.Context, contract.MITMQuery) (contract.MITMFlows, error),
) (contract.MITMFlows, []contract.DevToolsRequest, error) {
	deadline := time.Now().Add(time.Duration(q.Wait) * time.Millisecond)
	for {
		flows, err := fetch(ctx, q)
		if err != nil {
			return flows, nil, err
		}
		var matched []contract.DevToolsRequest
		for _, f := range flows.Flows {
			if keep(f) {
				matched = append(matched, f)
			}
		}
		left := time.Until(deadline).Milliseconds()
		if len(matched) > 0 || q.Wait == 0 || left <= 0 {
			return flows, matched, nil
		}
		q.Since, q.Wait = max(q.Since, flows.Last), int(left)
	}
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
	if !m.s.cfg.Scripts.Enabled {
		return "", fmt.Errorf("%w: scripts are disabled", contract.ErrInvalid)
	}
	ac, err := m.s.agentClient(ctx, prov, id)
	if err != nil {
		return "", err
	}
	op := cmp.Or(strArg(p, "op"), "run")
	kind := strArg(p, "kind")
	switch op {
	case "state":
		return formatSessionScriptsState(ctx, ac)
	case "pause-watchers", "resume-watchers":
		cur, err := ac.Automation(ctx)
		if err != nil {
			return "", err
		}
		scripts := cur.Scripts
		if scripts == nil {
			scripts = []contract.AutomationScript{}
		}
		paused := op == "pause-watchers"
		ast, err := ac.SetAutomation(ctx, scripts, &paused)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("automation watchers paused=%v active=%v", ast.Paused, ast.ActiveWatchers), nil
	case "clear":
		var parts []string
		if kind == "" || kind == KindAutomation || kind == "all" {
			paused := false
			ast, err := ac.SetAutomation(ctx, []contract.AutomationScript{}, &paused)
			if err != nil {
				return "", err
			}
			parts = append(parts, fmt.Sprintf("automation cleared (running=%v)", ast.Running))
		}
		if (kind == "" || kind == KindFrida || kind == "all") && m.s.cfg.MCP.AllowFrida {
			st, err := ac.SetScripts(ctx, nil)
			if err == nil {
				parts = append(parts, fmt.Sprintf("frida cleared (available=%v)", st.Available))
			} else if kind == KindFrida {
				return "", err
			}
		}
		return strings.Join(parts, "; "), nil
	case "run":
	default:
		return "", fmt.Errorf("%w: scripts.run op must be run, clear, state, pause-watchers, or resume-watchers", contract.ErrInvalid)
	}

	src, _ := p["source"].(string)
	name := cmp.Or(strArg(p, "name"), strArg(p, "slug"))
	params, _ := p["params"].(map[string]any)
	if strings.TrimSpace(src) == "" {
		ref := cmp.Or(strArg(p, "slug"), strArg(p, "id"), strArg(p, "name"), strArg(p, "ref"))
		if ref == "" {
			return "", fmt.Errorf("%w: scripts.run requires source (JS), slug/id/name (from scripts.list), or op=\"clear|state|pause-watchers|resume-watchers\"", contract.ErrInvalid)
		}
		who, _ := auth.FromContext(ctx)
		st, err := m.s.findScriptByRef(ctx, who, ref)
		if err != nil {
			return "", err
		}
		resolvedKind := cmp.Or(st.Kind, KindFrida)
		if kind != "" && kind != resolvedKind {
			return "", fmt.Errorf("%w: saved script %q is kind=%s, not %s", contract.ErrInvalid, st.Slug, resolvedKind, kind)
		}
		resolved, err := scriptParams(st, params)
		if err != nil {
			return "", err
		}
		kind, src, name, params = resolvedKind, st.Source, st.Name, resolved
	}
	kind = cmp.Or(kind, KindFrida)
	name = cmp.Or(name, "mcp-probe")
	restart := boolArg(p, "restart", false)
	keep := boolArg(p, "keep", false)

	switch kind {
	case KindAutomation:
		run, err := ac.RunAutomation(ctx, contract.RunAutomation{
			Name:    name,
			Source:  src,
			Params:  params,
			Restart: restart,
			Keep:    keep,
		})
		if err != nil {
			return "", err
		}
		if !run.OK {
			return "", fmt.Errorf("automation error: %s", run.Error)
		}
		ast, _ := ac.Automation(ctx)
		return fmt.Sprintf("automation script %q executed (keep=%v running=%v watchers=%v; check scripts.log for logs)",
			name, keep, ast.Running, ast.ActiveWatchers), nil
	case KindFrida:
		if !m.s.cfg.MCP.AllowFrida {
			return "", fmt.Errorf("%w: Frida scripts in MCP are disabled", contract.ErrInvalid)
		}
		run, err := ac.RunScript(ctx, contract.RunScript{
			Name:    name,
			Source:  src,
			Params:  params,
			Restart: restart,
			Keep:    keep,
		})
		if err != nil {
			return "", err
		}
		if !run.OK {
			return "", fmt.Errorf("frida error: %s", run.Error)
		}
		return fmt.Sprintf("frida script %q loaded (check logs.logcat grep=%q for console output)", name, "frida:"+name), nil
	default:
		return "", fmt.Errorf("%w: script %q is kind=%s; pass it in sessions.launch scripts[] or use mitm.set / dns.set", contract.ErrInvalid, name, kind)
	}
}

func formatSessionScriptsState(ctx context.Context, ac *contract.AgentClient) (string, error) {
	var b strings.Builder
	if ast, err := ac.Automation(ctx); err == nil {
		fmt.Fprintf(&b, "automation: available=%v running=%v paused=%v watchers=%v scripts=%d",
			ast.Available, ast.Running, ast.Paused, ast.ActiveWatchers, len(ast.Scripts))
		for _, s := range ast.Scripts {
			fmt.Fprintf(&b, "\n  - %s", s.Name)
		}
	} else {
		fmt.Fprintf(&b, "automation: unavailable (%v)", err)
	}
	if fst, err := ac.Scripts(ctx); err == nil {
		fmt.Fprintf(&b, "\nfrida: available=%v running=%v loaded=%d", fst.Available, fst.Running, len(fst.Scripts))
		for _, s := range fst.Scripts {
			fmt.Fprintf(&b, "\n  - %s", s.Name)
		}
	}
	return b.String(), nil
}

func (m *mcpHandler) inspectScriptsLog(ctx context.Context, prov, id string, p map[string]any) (string, error) {
	ac, err := m.s.agentClient(ctx, prov, id)
	if err != nil {
		return "", err
	}
	limit := min(max(intArg(p, "limit", 50), 1), 200)
	entries, err := ac.ScriptLogs(ctx, limit)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	if ast, err := ac.Automation(ctx); err == nil {
		fmt.Fprintf(&b, "automation running=%v paused=%v watchers=%v scripts=%d\n",
			ast.Running, ast.Paused, ast.ActiveWatchers, len(ast.Scripts))
	}
	if len(entries) == 0 {
		b.WriteString("no script logs recorded yet")
		return b.String(), nil
	}
	for _, e := range entries {
		fmt.Fprintf(&b, "%s [%s] %s: %s\n", e.At.Format("15:04:05.000"), cmp.Or(e.Level, "i"), e.Script, e.Message)
	}
	return strings.TrimRight(b.String(), "\n"), nil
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
