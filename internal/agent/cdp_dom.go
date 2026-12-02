package agent

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/holtdroid/holtdroid/internal/contract"
)

type domNodeInfo struct {
	BackendID       int64
	ParentBackendID int64
	Tag             string
	Attrs           map[string]string
	Children        []int64
	Text            string
}

func cdpFlattenedDOM(ctx context.Context, call cdpCaller) (map[int64]*domNodeInfo, []*domNodeInfo, error) {
	_, _ = call(ctx, "DOM.enable", nil)
	raw, err := call(ctx, "DOM.getFlattenedDocument", map[string]any{"depth": -1, "pierce": true})
	if err != nil {
		return nil, nil, err
	}
	var parsed struct {
		Nodes []struct {
			NodeID        int64    `json:"nodeId"`
			ParentID      int64    `json:"parentId"`
			BackendNodeID int64    `json:"backendNodeId"`
			NodeType      int      `json:"nodeType"`
			NodeName      string   `json:"nodeName"`
			LocalName     string   `json:"localName"`
			NodeValue     string   `json:"nodeValue"`
			Attributes    []string `json:"attributes"`
		} `json:"nodes"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, nil, err
	}
	byNodeID := make(map[int64]int64, len(parsed.Nodes))
	byBackend := make(map[int64]*domNodeInfo, len(parsed.Nodes))
	ordered := make([]*domNodeInfo, 0, len(parsed.Nodes))
	for _, n := range parsed.Nodes {
		if n.BackendNodeID > 0 {
			byNodeID[n.NodeID] = n.BackendNodeID
		}
	}
	for _, n := range parsed.Nodes {
		if n.NodeType == 3 && n.ParentID > 0 && strings.TrimSpace(n.NodeValue) != "" {
			if pBackend := byNodeID[n.ParentID]; pBackend > 0 {
				if p := byBackend[pBackend]; p != nil {
					p.Text = strings.TrimSpace(p.Text + " " + strings.TrimSpace(n.NodeValue))
				}
			}
			continue
		}
		if n.BackendNodeID <= 0 {
			continue
		}
		tag := strings.ToLower(cmp.Or(n.LocalName, n.NodeName))
		attrs := make(map[string]string, len(n.Attributes)/2)
		for i := 0; i+1 < len(n.Attributes); i += 2 {
			attrs[n.Attributes[i]] = n.Attributes[i+1]
		}
		parentBackend := byNodeID[n.ParentID]
		info := &domNodeInfo{
			BackendID:       n.BackendNodeID,
			ParentBackendID: parentBackend,
			Tag:             tag,
			Attrs:           attrs,
		}
		byBackend[n.BackendNodeID] = info
		ordered = append(ordered, info)
		if p := byBackend[parentBackend]; p != nil {
			p.Children = append(p.Children, n.BackendNodeID)
		}
	}
	return byBackend, ordered, nil
}

func collectSubtree(byBackend map[int64]*domNodeInfo, root int64) map[int64]bool {
	set := map[int64]bool{}
	var walk func(int64)
	walk = func(id int64) {
		if id <= 0 || set[id] {
			return
		}
		set[id] = true
		if info := byBackend[id]; info != nil {
			for _, ch := range info.Children {
				walk(ch)
			}
		}
	}
	walk(root)
	return set
}

func compactCSSSelector(info *domNodeInfo) string {
	if info == nil || strings.HasPrefix(info.Tag, "#") {
		return ""
	}
	for _, key := range []string{"data-test-id", "data-testid", "data-qa", "data-cy"} {
		if v := info.Attrs[key]; v != "" {
			return fmt.Sprintf(`[%s=%q]`, key, v)
		}
	}
	if id := info.Attrs["id"]; id != "" {
		return "#" + id
	}
	if name := info.Attrs["name"]; name != "" {
		return fmt.Sprintf(`%s[name=%q]`, info.Tag, name)
	}
	if label := info.Attrs["aria-label"]; label != "" {
		return fmt.Sprintf(`%s[aria-label=%q]`, info.Tag, label)
	}
	if cls := strings.Fields(info.Attrs["class"]); len(cls) > 0 {
		return info.Tag + "." + strings.Join(cls[:min(len(cls), 2)], ".")
	}
	return info.Tag
}

var commonAttrKeys = []string{"id", "data-test-id", "data-testid", "data-qa", "data-cy", "class", "aria-label", "name", "type", "placeholder", "href", "role"}

func filterAttrs(attrs map[string]string, want []string) map[string]string {
	if len(attrs) == 0 || len(want) == 0 {
		return nil
	}
	if slices.Contains(want, "*") {
		return maps.Clone(attrs)
	}
	out := map[string]string{}
	for _, k := range want {
		k = strings.TrimSpace(k)
		if v, ok := attrs[k]; ok && v != "" {
			out[k] = v
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func cdpEnrichAXNodes(ctx context.Context, call cdpCaller, nodes []contract.AXNode, req contract.CDPRequest) ([]contract.AXNode, error) {
	domMap, _, err := cdpFlattenedDOM(ctx, call)
	if err != nil {
		return nil, err
	}
	var subtree map[int64]bool
	rootID := req.NodeID
	if rootID == 0 && req.Selector != "" {
		rootID, err = resolveDOMBackendID(ctx, call, 0, req.Selector)
		if err != nil {
			return nil, err
		}
	}
	if rootID > 0 {
		subtree = collectSubtree(domMap, rootID)
	}

	minDepth := -1
	out := make([]contract.AXNode, 0, len(nodes))
	for _, n := range nodes {
		if subtree != nil && !subtree[n.BackendDOMNodeID] {
			continue
		}
		if minDepth < 0 || n.Depth < minDepth {
			minDepth = n.Depth
		}
		if info := domMap[n.BackendDOMNodeID]; info != nil {
			n.Tag = info.Tag
			if len(req.Attrs) > 0 {
				n.Attrs = filterAttrs(info.Attrs, req.Attrs)
			}
			if req.Selectors {
				n.Selector = compactCSSSelector(info)
			}
		}
		out = append(out, n)
	}
	if minDepth > 0 {
		for i := range out {
			out[i].Depth -= minDepth
		}
	}
	return out, nil
}

func cdpFindNodes(ctx context.Context, call cdpCaller, req contract.CDPRequest) ([]contract.AXNode, error) {
	limit := min(max(cmpOr(req.MaxNodes, 30), 1), 150)
	query := strings.ToLower(strings.TrimSpace(cmp.Or(req.Query, req.Text)))
	roleFilter := strings.ToLower(strings.TrimSpace(req.Role))

	axNodes, err := cdpSnapshotAX(ctx, call, 600)
	if err != nil {
		return nil, err
	}
	domMap, _, _ := cdpFlattenedDOM(ctx, call)
	attrsWant := req.Attrs
	if len(attrsWant) == 0 {
		attrsWant = commonAttrKeys
	}

	var matched []contract.AXNode
	seenBackend := map[int64]bool{}
	for _, n := range axNodes {
		if roleFilter != "" && !strings.EqualFold(n.Role, roleFilter) {
			continue
		}
		info := domMap[n.BackendDOMNodeID]
		hay := strings.ToLower(n.Role + " " + n.Name + " " + n.Value)
		if info != nil {
			hay += " " + strings.ToLower(info.Tag+" "+info.Text+" "+info.Attrs["id"]+" "+info.Attrs["data-test-id"]+" "+info.Attrs["data-testid"]+" "+info.Attrs["aria-label"]+" "+info.Attrs["placeholder"]+" "+info.Attrs["name"]+" "+info.Attrs["class"])
		}
		if query != "" && !strings.Contains(hay, query) {
			continue
		}
		if info != nil {
			n.Tag = info.Tag
			n.Attrs = filterAttrs(info.Attrs, attrsWant)
			n.Selector = compactCSSSelector(info)
		}
		if n.BackendDOMNodeID > 0 {
			seenBackend[n.BackendDOMNodeID] = true
		}
		matched = append(matched, n)
		if len(matched) >= limit {
			return matched, nil
		}
	}
	// Supplement with DOM-only elements that AXTree omits (e.g. generic clickable divs/icons with data-test-id).
	if query != "" && roleFilter == "" && len(domMap) > 0 {
		for backendID, info := range domMap {
			if seenBackend[backendID] || strings.HasPrefix(info.Tag, "#") {
				continue
			}
			hay := strings.ToLower(info.Tag + " " + info.Text + " " + info.Attrs["id"] + " " + info.Attrs["data-test-id"] + " " + info.Attrs["data-testid"] + " " + info.Attrs["aria-label"] + " " + info.Attrs["placeholder"] + " " + info.Attrs["name"] + " " + info.Attrs["class"])
			if !strings.Contains(hay, query) {
				continue
			}
			matched = append(matched, contract.AXNode{
				NodeID:           strconv.FormatInt(backendID, 10),
				BackendDOMNodeID: backendID,
				Role:             cmp.Or(info.Attrs["role"], info.Tag),
				Name:             cmp.Or(info.Attrs["aria-label"], info.Text),
				Tag:              info.Tag,
				Attrs:            filterAttrs(info.Attrs, attrsWant),
				Selector:         compactCSSSelector(info),
			})
			if len(matched) >= limit {
				break
			}
		}
	}
	return matched, nil
}

func cdpPageText(ctx context.Context, call cdpCaller, req contract.CDPRequest) (string, error) {
	maxChars := min(max(cmpOr(req.MaxNodes, 12000), 256), 50000)
	var text string
	if req.NodeID > 0 || req.Selector != "" {
		backendID, err := resolveDOMBackendID(ctx, call, req.NodeID, req.Selector)
		if err != nil {
			return "", err
		}
		raw, err := callNodeFnResult(ctx, call, backendID, `function(){ return (this.innerText || this.textContent || "").trim(); }`)
		if err != nil {
			return "", err
		}
		text, _ = raw.(string)
	} else {
		v, exc, err := cdpEval(ctx, call, `document.body ? (document.body.innerText || document.body.textContent || "") : (document.documentElement ? (document.documentElement.textContent || "") : "")`)
		if err != nil {
			return "", err
		}
		if exc != "" {
			return "", fmt.Errorf("JS exception: %s", exc)
		}
		text = v
	}
	lines := strings.Split(text, "\n")
	var out []string
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if l != "" {
			out = append(out, l)
		}
	}
	joined := strings.Join(out, "\n")
	if len(joined) > maxChars {
		joined = joined[:maxChars] + "\n... [truncated]"
	}
	return joined, nil
}

func callNodeFnResult(ctx context.Context, call cdpCaller, backendID int64, decl string, args ...any) (any, error) {
	raw, err := call(ctx, "DOM.resolveNode", map[string]any{"backendNodeId": backendID})
	if err != nil {
		return nil, err
	}
	var res struct {
		Object struct {
			ObjectID string `json:"objectId"`
		} `json:"object"`
	}
	if err := json.Unmarshal(raw, &res); err != nil || res.Object.ObjectID == "" {
		return nil, fmt.Errorf("%w: DOM node no longer exists", contract.ErrNotFound)
	}
	callArgs := make([]map[string]any, 0, len(args))
	for _, a := range args {
		callArgs = append(callArgs, map[string]any{"value": a})
	}
	outRaw, err := call(ctx, "Runtime.callFunctionOn", map[string]any{
		"objectId":            res.Object.ObjectID,
		"functionDeclaration": decl,
		"arguments":           callArgs,
		"returnByValue":       true,
	})
	if err != nil {
		return nil, err
	}
	var evalOut struct {
		Result struct {
			Value any `json:"value"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text string `json:"text"`
		} `json:"exceptionDetails"`
	}
	if err := json.Unmarshal(outRaw, &evalOut); err != nil {
		return nil, err
	}
	if evalOut.ExceptionDetails != nil {
		return nil, fmt.Errorf("JS exception: %s", evalOut.ExceptionDetails.Text)
	}
	return evalOut.Result.Value, nil
}

const webSelectorsJS = `function(){
  const el = this;
  if (!el || el.nodeType !== 1) return JSON.stringify({error: "not an element"});
  const esc = (s) => (window.CSS && CSS.escape) ? CSS.escape(s) : s.replace(/([^\w-])/g, '\\$1');
  const qAttr = (s) => "'" + String(s).replace(/\\/g, '\\\\').replace(/'/g, "\\'") + "'";
  const countCSS = (sel) => { try { return document.querySelectorAll(sel).length; } catch(e) { return 0; } };
  const countXPath = (xp) => {
    try { return document.evaluate(xp, document, null, XPathResult.ORDERED_NODE_SNAPSHOT_TYPE, null).snapshotLength; }
    catch(e) { return 0; }
  };
  const cands = [];
  const seen = new Set();
  const add = (strategy, sel, isXPath) => {
    if (!sel || seen.has(strategy + ":" + sel)) return;
    seen.add(strategy + ":" + sel);
    const matches = isXPath ? countXPath(sel) : countCSS(sel);
    if (matches > 0) cands.push({strategy, selector: sel, matches});
  };
  const tag = el.tagName.toLowerCase();
  for (const attr of ['data-test-id','data-testid','data-qa','data-cy']) {
    const v = el.getAttribute(attr);
    if (v) {
      add('css', '[' + attr + '=' + qAttr(v) + ']', false);
      add('xpath', '//' + tag + '[@' + attr + '=' + qAttr(v) + ']', true);
    }
  }
  if (el.id) {
    add('css', '#' + esc(el.id), false);
    add('xpath', '//*[@id=' + qAttr(el.id) + ']', true);
  }
  for (const attr of ['aria-label','name','placeholder','title']) {
    const v = el.getAttribute(attr);
    if (v) {
      add('css', tag + '[' + attr + '=' + qAttr(v) + ']', false);
      add('xpath', '//' + tag + '[@' + attr + '=' + qAttr(v) + ']', true);
    }
  }
  const role = el.getAttribute('role');
  if (role && el.getAttribute('aria-label')) {
    add('css', '[role=' + qAttr(role) + '][aria-label=' + qAttr(el.getAttribute('aria-label')) + ']', false);
  }
  if (el.classList && el.classList.length > 0) {
    const cls = Array.from(el.classList).filter(c => !/^(_|css-|sc-)/.test(c)).slice(0, 3);
    if (cls.length) add('css', tag + '.' + cls.map(esc).join('.'), false);
  }
  const txt = (el.innerText || el.textContent || '').trim().replace(/\s+/g, ' ');
  if (txt && txt.length <= 60) {
    add('xpath', '//' + tag + '[normalize-space()=' + qAttr(txt) + ']', true);
  }
  const path = [];
  let cur = el;
  while (cur && cur.nodeType === 1 && cur !== document.body && path.length < 5) {
    let part = cur.tagName.toLowerCase();
    if (cur.id) { path.unshift('#' + esc(cur.id)); break; }
    const sibs = cur.parentElement ? Array.from(cur.parentElement.children).filter(c => c.tagName === cur.tagName) : [];
    if (sibs.length > 1) part += ':nth-of-type(' + (sibs.indexOf(cur) + 1) + ')';
    path.unshift(part);
    cur = cur.parentElement;
  }
  if (path.length) add('css', path.join(' > '), false);
  cands.sort((a, b) => (a.matches === 1 ? 0 : 1) - (b.matches === 1 ? 0 : 1) || a.matches - b.matches);
  return JSON.stringify({tag, text: txt.slice(0, 80), candidates: cands});
}`

func resolveTargetBackendID(ctx context.Context, call cdpCaller, req contract.CDPRequest) (int64, error) {
	if req.NodeID > 0 || req.Selector != "" {
		return resolveDOMBackendID(ctx, call, req.NodeID, req.Selector)
	}
	if req.Text != "" || req.Role != "" {
		matches, err := cdpFindNodes(ctx, call, contract.CDPRequest{Text: req.Text, Role: req.Role, MaxNodes: 10})
		if err != nil {
			return 0, err
		}
		for _, m := range matches {
			if m.BackendDOMNodeID > 0 && strings.EqualFold(m.Name, req.Text) {
				return m.BackendDOMNodeID, nil
			}
		}
		for _, m := range matches {
			if m.BackendDOMNodeID > 0 {
				return m.BackendDOMNodeID, nil
			}
		}
		return 0, fmt.Errorf("%w: no element matching text=%q role=%q", contract.ErrNotFound, req.Text, req.Role)
	}
	return 0, fmt.Errorf("%w: target requires ref (\"w12\"), selector, or text", contract.ErrInvalid)
}

func cdpWebSelectors(ctx context.Context, call cdpCaller, req contract.CDPRequest) (string, error) {
	backendID, err := resolveTargetBackendID(ctx, call, req)
	if err != nil {
		return "", err
	}
	raw, err := callNodeFnResult(ctx, call, backendID, webSelectorsJS)
	if err != nil {
		return "", err
	}
	s, _ := raw.(string)
	return s, nil
}

func cdpElementBox(ctx context.Context, call cdpCaller, backendID int64) (x, y, w, h float64, err error) {
	_, _ = call(ctx, "DOM.scrollIntoViewIfNeeded", map[string]any{"backendNodeId": backendID})
	val, err := callNodeFnResult(ctx, call, backendID, `function(){
		const r = this.getBoundingClientRect();
		return {x: r.left, y: r.top, w: r.width, h: r.height};
	}`)
	if err == nil {
		if m, ok := val.(map[string]any); ok {
			xf, _ := m["x"].(float64)
			yf, _ := m["y"].(float64)
			wf, _ := m["w"].(float64)
			hf, _ := m["h"].(float64)
			if wf > 0 && hf > 0 {
				return xf, yf, wf, hf, nil
			}
		}
	}
	raw, err := call(ctx, "DOM.getBoxModel", map[string]any{"backendNodeId": backendID})
	if err != nil {
		return 0, 0, 0, 0, err
	}
	var box struct {
		Model struct {
			Content []float64 `json:"content"`
		} `json:"model"`
	}
	if err := json.Unmarshal(raw, &box); err != nil || len(box.Model.Content) < 6 {
		return 0, 0, 0, 0, fmt.Errorf("%w: element has no visible bounding box", contract.ErrNotFound)
	}
	c := box.Model.Content
	return c[0], c[1], c[4] - c[0], c[5] - c[1], nil
}

func cdpWebShot(ctx context.Context, call cdpCaller, req contract.CDPRequest) ([]byte, error) {
	_, _ = call(ctx, "Page.enable", nil)
	params := map[string]any{
		"format":      "jpeg",
		"quality":     min(max(cmpOr(req.Quality, 80), 10), 100),
		"fromSurface": true,
	}
	if len(req.Rect) == 4 && req.Rect[2] > 0 && req.Rect[3] > 0 {
		params["clip"] = map[string]any{
			"x":      max(0.0, req.Rect[0]),
			"y":      max(0.0, req.Rect[1]),
			"width":  req.Rect[2],
			"height": req.Rect[3],
			"scale":  1,
		}
	} else if req.NodeID > 0 || req.Selector != "" {
		backendID, err := resolveDOMBackendID(ctx, call, req.NodeID, req.Selector)
		if err != nil {
			return nil, err
		}
		x, y, w, h, err := cdpElementBox(ctx, call, backendID)
		if err != nil {
			return nil, err
		}
		pad := req.Padding
		if pad < 0 {
			pad = 0
		} else if pad == 0 {
			pad = 8
		}
		cx := max(0.0, math.Floor(x-pad))
		cy := max(0.0, math.Floor(y-pad))
		cw := math.Ceil(w + pad*2)
		ch := math.Ceil(h + pad*2)
		params["clip"] = map[string]any{"x": cx, "y": cy, "width": cw, "height": ch, "scale": 1}
	}
	raw, err := call(ctx, "Page.captureScreenshot", params)
	if err != nil {
		return nil, err
	}
	var out struct {
		Data string `json:"data"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return base64.StdEncoding.DecodeString(out.Data)
}

func cdpResolveCoords(ctx context.Context, call cdpCaller, req contract.CDPRequest) (int64, float64, float64, error) {
	if req.X != nil && req.Y != nil && req.NodeID == 0 && req.Selector == "" && req.Text == "" {
		return 0, *req.X, *req.Y, nil
	}
	backendID, err := resolveTargetBackendID(ctx, call, req)
	if err != nil {
		return 0, 0, 0, err
	}
	x, y, w, h, err := cdpElementBox(ctx, call, backendID)
	if err != nil {
		return backendID, 0, 0, err
	}
	cx, cy := x+w/2, y+h/2
	if req.X != nil {
		cx += *req.X
	}
	if req.Y != nil {
		cy += *req.Y
	}
	return backendID, cx, cy, nil
}

func cdpClickTarget(ctx context.Context, call cdpCaller, req contract.CDPRequest) error {
	backendID, cx, cy, err := cdpResolveCoords(ctx, call, req)
	if err != nil {
		if backendID > 0 {
			return cdpCallNodeFn(ctx, call, backendID, "function(){ this.click(); }")
		}
		return err
	}
	for _, tp := range []string{"mousePressed", "mouseReleased"} {
		if _, err := call(ctx, "Input.dispatchMouseEvent", map[string]any{
			"type": tp, "x": cx, "y": cy, "button": "left", "clickCount": 1,
		}); err != nil {
			if backendID > 0 {
				return cdpCallNodeFn(ctx, call, backendID, "function(){ this.click(); }")
			}
			return err
		}
	}
	return nil
}

func cdpTap(ctx context.Context, call cdpCaller, req contract.CDPRequest) error {
	_, cx, cy, err := cdpResolveCoords(ctx, call, req)
	if err != nil {
		return err
	}
	if _, err := call(ctx, "Input.dispatchTouchEvent", map[string]any{
		"type":        "touchStart",
		"touchPoints": []map[string]any{{"x": cx, "y": cy, "id": 1}},
	}); err != nil {
		return err
	}
	time.Sleep(35 * time.Millisecond)
	_, err = call(ctx, "Input.dispatchTouchEvent", map[string]any{
		"type":        "touchEnd",
		"touchPoints": []map[string]any{},
	})
	return err
}

func cdpFillTarget(ctx context.Context, call cdpCaller, req contract.CDPRequest) error {
	backendID, err := resolveTargetBackendID(ctx, call, req)
	if err != nil {
		return err
	}
	return cdpFill(ctx, call, backendID, req.Selector, req.Value)
}

func cdpSelect(ctx context.Context, call cdpCaller, req contract.CDPRequest) error {
	backendID, err := resolveTargetBackendID(ctx, call, req)
	if err != nil {
		return err
	}
	var checkedArg any
	if req.Checked != nil {
		checkedArg = *req.Checked
	}
	var idxArg any
	if req.Index != nil {
		idxArg = *req.Index
	}
	res, err := callNodeFnResult(ctx, call, backendID, `function(value, label, idx, checked){
		const tag = this.tagName ? this.tagName.toLowerCase() : '';
		const tp = (this.getAttribute('type') || '').toLowerCase();
		const role = (this.getAttribute('role') || '').toLowerCase();
		if (tag === 'input' && (tp === 'checkbox' || tp === 'radio')) {
			const next = (checked === null || checked === undefined) ? !this.checked : Boolean(checked);
			if (this.checked !== next) { this.click(); this.checked = next; }
			this.dispatchEvent(new Event('input', {bubbles:true}));
			this.dispatchEvent(new Event('change', {bubbles:true}));
			return 'checked=' + this.checked;
		}
		if (role === 'checkbox' || role === 'switch' || role === 'radio') {
			const cur = this.getAttribute('aria-checked') === 'true';
			const next = (checked === null || checked === undefined) ? !cur : Boolean(checked);
			if (cur !== next) this.click();
			return 'aria-checked=' + next;
		}
		if (tag === 'select') {
			const opts = Array.from(this.options || []);
			let match = -1;
			if (idx !== null && idx !== undefined) match = Number(idx);
			else if (value) match = opts.findIndex(o => o.value === value);
			else if (label) {
				const q = String(label).trim().toLowerCase();
				match = opts.findIndex(o => (o.label || o.text || '').trim().toLowerCase() === q);
			}
			if (match < 0 || match >= opts.length) throw new Error('option not found in <select>');
			this.selectedIndex = match;
			this.dispatchEvent(new Event('input', {bubbles:true}));
			this.dispatchEvent(new Event('change', {bubbles:true}));
			return 'selected=' + opts[match].value;
		}
		throw new Error('target element is not a <select>, checkbox, or radio');
	}`, req.Value, req.Label, idxArg, checkedArg)
	if err != nil {
		return err
	}
	_ = res
	return nil
}

func cdpScroll(ctx context.Context, call cdpCaller, req contract.CDPRequest) error {
	dx, dy := req.DeltaX, req.DeltaY
	if dx == 0 && dy == 0 {
		switch strings.ToLower(cmpOr(req.Direction, "down")) {
		case "down":
			dy = 480
		case "up":
			dy = -480
		case "right":
			dx = 360
		case "left":
			dx = -360
		default:
			return fmt.Errorf("%w: scroll direction must be up, down, left, or right", contract.ErrInvalid)
		}
	}
	if req.NodeID > 0 || req.Selector != "" || req.Text != "" {
		backendID, cx, cy, err := cdpResolveCoords(ctx, call, req)
		if err != nil {
			return err
		}
		_, _ = call(ctx, "Input.dispatchMouseEvent", map[string]any{
			"type": "mouseWheel", "x": cx, "y": cy, "deltaX": dx, "deltaY": dy,
		})
		if backendID > 0 {
			_, _ = callNodeFnResult(ctx, call, backendID, `function(dx, dy){ if (this.scrollBy) this.scrollBy({left: dx, top: dy, behavior: 'instant'}); }`, dx, dy)
		}
		return nil
	}
	_, _ = call(ctx, "Input.dispatchMouseEvent", map[string]any{
		"type": "mouseWheel", "x": 180, "y": 320, "deltaX": dx, "deltaY": dy,
	})
	_, _, _ = cdpEval(ctx, call, fmt.Sprintf("window.scrollBy(%v, %v)", dx, dy))
	return nil
}

var cdpKeySpecs = map[string]struct {
	key  string
	code string
	vk   int
	text string
}{
	"enter":      {"Enter", "Enter", 13, "\r"},
	"escape":     {"Escape", "Escape", 27, ""},
	"esc":        {"Escape", "Escape", 27, ""},
	"tab":        {"Tab", "Tab", 9, ""},
	"backspace":  {"Backspace", "Backspace", 8, ""},
	"delete":     {"Delete", "Delete", 46, ""},
	"space":      {" ", "Space", 32, " "},
	"arrowup":    {"ArrowUp", "ArrowUp", 38, ""},
	"up":         {"ArrowUp", "ArrowUp", 38, ""},
	"arrowdown":  {"ArrowDown", "ArrowDown", 40, ""},
	"down":       {"ArrowDown", "ArrowDown", 40, ""},
	"arrowleft":  {"ArrowLeft", "ArrowLeft", 37, ""},
	"left":       {"ArrowLeft", "ArrowLeft", 37, ""},
	"arrowright": {"ArrowRight", "ArrowRight", 39, ""},
	"right":      {"ArrowRight", "ArrowRight", 39, ""},
	"home":       {"Home", "Home", 36, ""},
	"end":        {"End", "End", 35, ""},
}

func cdpKey(ctx context.Context, call cdpCaller, rawKey string) error {
	rawKey = strings.TrimSpace(rawKey)
	if rawKey == "" {
		return fmt.Errorf("%w: key requires non-empty key name", contract.ErrInvalid)
	}
	spec, ok := cdpKeySpecs[strings.ToLower(rawKey)]
	if !ok {
		spec.key, spec.code = rawKey, rawKey
		if len(rawKey) == 1 {
			spec.text = rawKey
			spec.vk = int(strings.ToUpper(rawKey)[0])
		}
	}
	base := map[string]any{
		"key":                   spec.key,
		"code":                  spec.code,
		"windowsVirtualKeyCode": spec.vk,
		"nativeVirtualKeyCode":  spec.vk,
	}
	down := maps.Clone(base)
	down["type"] = "keyDown"
	if spec.text != "" {
		down["text"] = spec.text
		down["unmodifiedText"] = spec.text
	}
	if _, err := call(ctx, "Input.dispatchKeyEvent", down); err != nil {
		return err
	}
	up := maps.Clone(base)
	up["type"] = "keyUp"
	_, err := call(ctx, "Input.dispatchKeyEvent", up)
	return err
}

func cdpType(ctx context.Context, call cdpCaller, req contract.CDPRequest) error {
	if req.NodeID > 0 || req.Selector != "" || req.Text != "" {
		backendID, err := resolveTargetBackendID(ctx, call, req)
		if err != nil {
			return err
		}
		if _, err := call(ctx, "DOM.focus", map[string]any{"backendNodeId": backendID}); err != nil {
			_ = cdpCallNodeFn(ctx, call, backendID, "function(){ this.focus && this.focus(); }")
		}
	}
	if req.Value != "" {
		if _, err := call(ctx, "Input.insertText", map[string]any{"text": req.Value}); err != nil {
			return err
		}
	}
	if req.Submit {
		return cdpKey(ctx, call, "Enter")
	}
	return nil
}
