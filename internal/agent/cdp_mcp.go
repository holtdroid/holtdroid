package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/coder/websocket"

	"github.com/holtdroid/holtdroid/internal/contract"
)

func (a *Agent) DevToolsSummary(_ context.Context, q contract.DevToolsSummaryQuery) (contract.DevToolsSummary, error) {
	limit := q.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	grep := strings.ToLower(strings.TrimSpace(q.Grep))

	a.watch.mu.Lock()
	consoles := append([]contract.DevToolsEntry(nil), a.watch.consoles.lines...)
	requests := append([]contract.DevToolsEntry(nil), a.watch.requests.lines...)
	a.watch.mu.Unlock()

	out := contract.DevToolsSummary{
		Console:  []contract.DevToolsEntry{},
		Requests: []contract.DevToolsEntry{},
	}
	wantConsole := q.Kind == "" || q.Kind == "console" || q.Kind == "all"
	wantNet := q.Kind == "" || q.Kind == "network" || q.Kind == "all"

	if wantConsole {
		for _, e := range consoles {
			if e.Console == nil {
				continue
			}
			if q.Target != "" && e.Target != q.Target {
				continue
			}
			if grep != "" && !strings.Contains(strings.ToLower(e.Console.Text+" "+e.Console.URL), grep) {
				continue
			}
			out.Console = append(out.Console, e)
		}
		if len(out.Console) > limit {
			out.Console = out.Console[len(out.Console)-limit:]
		}
	}
	if wantNet {
		for _, e := range requests {
			if e.Request == nil {
				continue
			}
			if q.Target != "" && e.Target != q.Target {
				continue
			}
			if q.FailedOnly && e.Request.Error == "" && e.Request.Status < 400 {
				continue
			}
			if grep != "" && !strings.Contains(strings.ToLower(e.Request.URL+" "+e.Request.Method+" "+e.Request.Error), grep) {
				continue
			}
			out.Requests = append(out.Requests, e)
		}
		if len(out.Requests) > limit {
			out.Requests = out.Requests[len(out.Requests)-limit:]
		}
	}
	return out, nil
}

type cdpCaller func(ctx context.Context, method string, params any) (json.RawMessage, error)

func (a *Agent) DevToolsCDP(ctx context.Context, req contract.CDPRequest) (contract.CDPResponse, error) {
	target, call, closeFn, err := a.openCDPTarget(ctx, req.Socket, req.TargetID)
	if err != nil {
		return contract.CDPResponse{}, err
	}
	defer closeFn()

	resp := contract.CDPResponse{Target: target, URL: target.URL, Title: target.Title}
	switch req.Op {
	case "snapshot":
		nodes, err := cdpSnapshotAX(ctx, call, req.MaxNodes)
		if err != nil {
			return resp, err
		}
		resp.AXNodes = nodes
	case "click":
		if err := cdpClick(ctx, call, req.NodeID, req.Selector); err != nil {
			return resp, err
		}
	case "fill":
		if err := cdpFill(ctx, call, req.NodeID, req.Selector, req.Value); err != nil {
			return resp, err
		}
	case "navigate":
		if req.URL == "" {
			return resp, fmt.Errorf("%w: navigate requires url", contract.ErrInvalid)
		}
		if _, err := call(ctx, "Page.enable", nil); err == nil {
			_, err = call(ctx, "Page.navigate", map[string]any{"url": req.URL})
			if err != nil {
				return resp, err
			}
		}
	case "wait":
		if err := cdpWait(ctx, call, req); err != nil {
			return resp, err
		}
	case "eval":
		val, exc, err := cdpEval(ctx, call, req.Expr)
		if err != nil {
			return resp, err
		}
		resp.Result, resp.Exception = val, exc
	case "clear":
		if req.Cookies || (!req.Cookies && !req.Storage) {
			_, _ = call(ctx, "Network.clearBrowserCookies", nil)
		}
		if req.Storage || (!req.Cookies && !req.Storage) {
			_, _, _ = cdpEval(ctx, call, "try{localStorage.clear();sessionStorage.clear();}catch(e){}")
		}
	default:
		return resp, fmt.Errorf("%w: unknown cdp op %q", contract.ErrInvalid, req.Op)
	}
	if u, _, err := cdpEval(ctx, call, "location.href"); err == nil && u != "" {
		resp.URL = u
	}
	if t, _, err := cdpEval(ctx, call, "document.title"); err == nil && t != "" {
		resp.Title = t
	}
	return resp, nil
}

func (a *Agent) openCDPTarget(ctx context.Context, socket, targetID string) (contract.DevToolsTarget, cdpCaller, func(), error) {
	targets, err := a.Targets(ctx)
	if err != nil {
		return contract.DevToolsTarget{}, nil, func() {}, err
	}
	var chosen *contract.DevToolsTarget
	for i := range targets {
		t := &targets[i]
		if socket != "" && t.Socket != socket {
			continue
		}
		if targetID != "" {
			if t.ID == targetID {
				chosen = t
				break
			}
			continue
		}
		if t.Type == "page" {
			chosen = t
			break
		}
	}
	if chosen == nil && targetID == "" {
		for i := range targets {
			if (socket == "" || targets[i].Socket == socket) && targets[i].Type != "service_worker" {
				chosen = &targets[i]
				break
			}
		}
	}
	if chosen == nil {
		return contract.DevToolsTarget{}, nil, func() {}, fmt.Errorf("%w: no matching Chrome/WebView target open", contract.ErrNotFound)
	}
	for _, pg := range a.watch.pages() {
		if pg.target == chosen.ID && pg.call != nil {
			return *chosen, pg.call, func() {}, nil
		}
	}
	s, ok := a.devtools.socket(chosen.Socket)
	if !ok {
		return contract.DevToolsTarget{}, nil, func() {}, fmt.Errorf("%w: devtools socket %q closed", contract.ErrNotFound, chosen.Socket)
	}
	wsCtx, cancel := context.WithCancel(ctx)
	c, resp, err := websocket.Dial(ctx, fmt.Sprintf("http://127.0.0.1:%d/devtools/page/%s", s.port, chosen.ID), &websocket.DialOptions{Host: "localhost"})
	if resp != nil && resp.Body != nil {
		resp.Body.Close()
	}
	if err != nil {
		cancel()
		return contract.DevToolsTarget{}, nil, func() {}, err
	}
	c.SetReadLimit(32 << 20)
	conn := newCDPConn(c)
	go conn.read(wsCtx, func(string, string, json.RawMessage) {})
	return *chosen, func(callCtx context.Context, method string, params any) (json.RawMessage, error) {
			return conn.call(callCtx, "", method, params)
		}, func() {
			cancel()
			conn.close()
		}, nil
}

func cdpSnapshotAX(ctx context.Context, call cdpCaller, maxNodes int) ([]contract.AXNode, error) {
	if maxNodes <= 0 {
		maxNodes = 200
	}
	_, _ = call(ctx, "Accessibility.enable", nil)
	raw, err := call(ctx, "Accessibility.getFullAXTree", map[string]any{"depth": 8})
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Nodes []struct {
			NodeID           string `json:"nodeId"`
			ParentID         string `json:"parentId"`
			BackendDOMNodeID int64  `json:"backendDOMNodeId"`
			Ignored          bool   `json:"ignored"`
			Role             struct {
				Value string `json:"value"`
			} `json:"role"`
			Name struct {
				Value string `json:"value"`
			} `json:"name"`
			Value struct {
				Value any `json:"value"`
			} `json:"value"`
			Properties []struct {
				Name  string `json:"name"`
				Value struct {
					Value any `json:"value"`
				} `json:"value"`
			} `json:"properties"`
			ChildIDs []string `json:"childIds"`
		} `json:"nodes"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	depthMap := map[string]int{}
	for _, n := range parsed.Nodes {
		if n.ParentID == "" {
			depthMap[n.NodeID] = 0
		} else if d, ok := depthMap[n.ParentID]; ok {
			depthMap[n.NodeID] = d + 1
		}
	}
	var out []contract.AXNode
	for _, n := range parsed.Nodes {
		if n.Ignored {
			continue
		}
		role := n.Role.Value
		name := n.Name.Value
		val := fmt.Sprint(n.Value.Value)
		if n.Value.Value == nil {
			val = ""
		}
		if (role == "none" || role == "generic" || role == "InlineTextBox") && name == "" && val == "" {
			continue
		}
		ax := contract.AXNode{
			NodeID:           n.NodeID,
			BackendDOMNodeID: n.BackendDOMNodeID,
			ParentID:         n.ParentID,
			Role:             role,
			Name:             name,
			Value:            val,
			Depth:            depthMap[n.NodeID],
		}
		for _, prop := range n.Properties {
			switch prop.Name {
			case "disabled":
				ax.Disabled, _ = prop.Value.Value.(bool)
			case "focused":
				ax.Focused, _ = prop.Value.Value.(bool)
			case "expanded":
				ax.Expanded, _ = prop.Value.Value.(bool)
			case "checked":
				if prop.Value.Value != nil {
					ax.Checked = fmt.Sprint(prop.Value.Value)
				}
			}
		}
		out = append(out, ax)
		if len(out) >= maxNodes {
			break
		}
	}
	return out, nil
}

func resolveDOMBackendID(ctx context.Context, call cdpCaller, nodeID int64, selector string) (int64, error) {
	if nodeID > 0 {
		return nodeID, nil
	}
	if selector == "" {
		return 0, fmt.Errorf("%w: target requires backend nodeId or CSS selector", contract.ErrInvalid)
	}
	_, _ = call(ctx, "DOM.enable", nil)
	docRaw, err := call(ctx, "DOM.getDocument", map[string]any{"depth": 1})
	if err != nil {
		return 0, err
	}
	var doc struct {
		Root struct {
			NodeID int64 `json:"nodeId"`
		} `json:"root"`
	}
	if err := json.Unmarshal(docRaw, &doc); err != nil || doc.Root.NodeID == 0 {
		return 0, errors.New("could not get document root")
	}
	qRaw, err := call(ctx, "DOM.querySelector", map[string]any{"nodeId": doc.Root.NodeID, "selector": selector})
	if err != nil {
		return 0, err
	}
	var q struct {
		NodeID int64 `json:"nodeId"`
	}
	if err := json.Unmarshal(qRaw, &q); err != nil || q.NodeID == 0 {
		return 0, fmt.Errorf("%w: selector %q not found", contract.ErrNotFound, selector)
	}
	dRaw, err := call(ctx, "DOM.describeNode", map[string]any{"nodeId": q.NodeID})
	if err != nil {
		return 0, err
	}
	var desc struct {
		Node struct {
			BackendNodeID int64 `json:"backendNodeId"`
		} `json:"node"`
	}
	if err := json.Unmarshal(dRaw, &desc); err != nil || desc.Node.BackendNodeID == 0 {
		return 0, fmt.Errorf("%w: could not resolve backend node for %q", contract.ErrNotFound, selector)
	}
	return desc.Node.BackendNodeID, nil
}

func cdpClick(ctx context.Context, call cdpCaller, nodeID int64, selector string) error {
	backendID, err := resolveDOMBackendID(ctx, call, nodeID, selector)
	if err != nil {
		return err
	}
	_, _ = call(ctx, "DOM.scrollIntoViewIfNeeded", map[string]any{"backendNodeId": backendID})
	raw, err := call(ctx, "DOM.getBoxModel", map[string]any{"backendNodeId": backendID})
	if err != nil {
		// Fall back to DOM click via Runtime.callFunctionOn when box model is unavailable.
		return cdpCallNodeFn(ctx, call, backendID, "function(){ this.click(); }")
	}
	var box struct {
		Model struct {
			Content []float64 `json:"content"`
		} `json:"model"`
	}
	if err := json.Unmarshal(raw, &box); err != nil || len(box.Model.Content) < 6 {
		return cdpCallNodeFn(ctx, call, backendID, "function(){ this.click(); }")
	}
	c := box.Model.Content
	x := (c[0] + c[4]) / 2
	y := (c[1] + c[5]) / 2
	for _, tp := range []string{"mousePressed", "mouseReleased"} {
		if _, err := call(ctx, "Input.dispatchMouseEvent", map[string]any{
			"type": tp, "x": x, "y": y, "button": "left", "clickCount": 1,
		}); err != nil {
			return err
		}
	}
	return nil
}

func cdpFill(ctx context.Context, call cdpCaller, nodeID int64, selector, value string) error {
	backendID, err := resolveDOMBackendID(ctx, call, nodeID, selector)
	if err != nil {
		return err
	}
	if _, err := call(ctx, "DOM.focus", map[string]any{"backendNodeId": backendID}); err == nil {
		_ = cdpCallNodeFn(ctx, call, backendID, "function(){ if('value' in this){ this.value=''; this.dispatchEvent(new Event('input',{bubbles:true})); } }")
		_, err = call(ctx, "Input.insertText", map[string]any{"text": value})
		return err
	}
	return cdpCallNodeFn(ctx, call, backendID, fmt.Sprintf("function(){ this.focus(); if('value' in this){ this.value=%q; this.dispatchEvent(new Event('input',{bubbles:true})); this.dispatchEvent(new Event('change',{bubbles:true})); } }", value))
}

func cdpCallNodeFn(ctx context.Context, call cdpCaller, backendID int64, decl string) error {
	raw, err := call(ctx, "DOM.resolveNode", map[string]any{"backendNodeId": backendID})
	if err != nil {
		return err
	}
	var res struct {
		Object struct {
			ObjectID string `json:"objectId"`
		} `json:"object"`
	}
	if err := json.Unmarshal(raw, &res); err != nil || res.Object.ObjectID == "" {
		return errors.New("node no longer exists")
	}
	_, err = call(ctx, "Runtime.callFunctionOn", map[string]any{
		"objectId": res.Object.ObjectID, "functionDeclaration": decl,
	})
	return err
}

func cdpWait(ctx context.Context, call cdpCaller, req contract.CDPRequest) error {
	timeout := time.Duration(req.TimeoutMS) * time.Millisecond
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	deadline := time.Now().Add(timeout)
	for {
		switch {
		case req.Selector != "":
			if v, _, err := cdpEval(ctx, call, fmt.Sprintf("!!document.querySelector(%q)", req.Selector)); err == nil && v == "true" {
				return nil
			}
		case req.Value != "":
			if v, _, err := cdpEval(ctx, call, fmt.Sprintf("document.body && document.body.innerText.includes(%q)", req.Value)); err == nil && v == "true" {
				return nil
			}
		default:
			if timeout > 0 {
				time.Sleep(min(timeout, 2*time.Second))
			}
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("web wait timed out after %s", timeout)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
}

func cdpEval(ctx context.Context, call cdpCaller, expr string) (string, string, error) {
	if strings.TrimSpace(expr) == "" {
		return "", "", fmt.Errorf("%w: empty expression", contract.ErrInvalid)
	}
	raw, err := call(ctx, "Runtime.evaluate", map[string]any{
		"expression":    expr,
		"returnByValue": true,
		"awaitPromise":  true,
	})
	if err != nil {
		return "", "", err
	}
	var out struct {
		Result struct {
			Type        string `json:"type"`
			Value       any    `json:"value"`
			Description string `json:"description"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text string `json:"text"`
		} `json:"exceptionDetails"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", "", err
	}
	if out.ExceptionDetails != nil {
		return "", out.ExceptionDetails.Text, nil
	}
	if out.Result.Value == nil {
		if out.Result.Description != "" {
			return out.Result.Description, "", nil
		}
		return out.Result.Type, "", nil
	}
	switch v := out.Result.Value.(type) {
	case string:
		return v, "", nil
	default:
		b, _ := json.Marshal(v)
		return string(b), "", nil
	}
}

var (
	_ = http.StatusOK
	_ = slices.Contains[[]string]
)
