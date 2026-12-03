package agent

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dop251/goja"

	"github.com/holtdroid/holtdroid/contract"
)

type automationMgr struct {
	mu      sync.Mutex
	scripts []contract.AutomationScript
	paused  bool

	sessionCtx context.Context
	loopCancel context.CancelFunc
	runCancel  context.CancelFunc

	parsed   []*parsedAutomation
	execMu   sync.Mutex
	watching sync.WaitGroup
}

type parsedAutomation struct {
	script   contract.AutomationScript
	watchers []autoWatcherSpec
}

type autoWatcherSpec struct {
	Script     string
	Name       string
	Scope      string // "system" | "native" | "web"
	Text       string
	TextAny    []string
	ID         string
	Desc       string
	Activity   string
	Selector   string
	JS         string
	CooldownMS int
	LastFired  time.Time
}

var exportPrefixRe = regexp.MustCompile(`(?m)^[ \t]*export[ \t]+(?:default[ \t]+)?(async[ \t]+function|function|const|let|var)[ \t]+`)

func preprocessAutomationJS(src string) string {
	return exportPrefixRe.ReplaceAllString(src, `$1 `)
}

func (m *automationMgr) set(scripts []contract.AutomationScript, paused *bool) {
	m.mu.Lock()
	m.scripts = slices.Clone(scripts)
	if paused != nil {
		m.paused = *paused
	}
	m.mu.Unlock()
}

func (m *automationMgr) state(running bool) contract.AutomationState {
	m.mu.Lock()
	defer m.mu.Unlock()
	scripts := slices.Clone(m.scripts)
	if scripts == nil {
		scripts = []contract.AutomationScript{}
	}
	var active []string
	for _, p := range m.parsed {
		for _, w := range p.watchers {
			active = append(active, w.Name)
		}
	}
	return contract.AutomationState{
		Available:      true,
		Running:        running,
		Paused:         m.paused,
		Scripts:        scripts,
		ActiveWatchers: active,
	}
}

func (m *automationMgr) compileAll(ctx context.Context, a *Agent) {
	m.mu.Lock()
	scripts := slices.Clone(m.scripts)
	m.mu.Unlock()

	var parsed []*parsedAutomation
	for _, s := range scripts {
		pa, err := compileAutomationScript(ctx, a, s)
		if err != nil {
			a.addScriptLog(contract.ScriptLog{At: time.Now(), Script: s.Name, Level: "e", Message: err.Error()})
			continue
		}
		parsed = append(parsed, pa)
	}
	m.mu.Lock()
	m.parsed = parsed
	m.mu.Unlock()
}

func (m *automationMgr) startSession(ctx context.Context, a *Agent) {
	m.mu.Lock()
	m.sessionCtx = ctx
	if m.loopCancel != nil {
		m.loopCancel()
	}
	loopCtx, cancel := context.WithCancel(ctx)
	m.loopCancel = cancel
	m.mu.Unlock()

	m.compileAll(ctx, a)
	m.triggerStart(a)
	m.watching.Go(func() {
		m.watchLoop(loopCtx, a)
	})
}

func (m *automationMgr) stop() {
	m.mu.Lock()
	if m.runCancel != nil {
		m.runCancel()
	}
	if m.loopCancel != nil {
		m.loopCancel()
	}
	m.mu.Unlock()
	m.watching.Wait()
}

func (m *automationMgr) triggerStart(a *Agent) {
	m.mu.Lock()
	base := m.sessionCtx
	scripts := slices.Clone(m.scripts)
	if m.runCancel != nil {
		m.runCancel()
	}
	if base == nil || len(scripts) == 0 {
		m.mu.Unlock()
		return
	}
	runCtx, cancel := context.WithTimeout(base, 3*time.Minute)
	m.runCancel = cancel
	m.mu.Unlock()

	go func() {
		defer cancel()
		for _, s := range scripts {
			if runCtx.Err() != nil {
				return
			}
			if _, err := m.runScriptOnce(runCtx, a, s, false); err != nil {
				a.addScriptLog(contract.ScriptLog{At: time.Now(), Script: s.Name, Level: "e", Message: err.Error()})
			}
		}
	}()
}

func (m *automationMgr) runNow(ctx context.Context, a *Agent, in contract.RunAutomation) (contract.ScriptRun, error) {
	s := contract.AutomationScript{
		Name:   cmp.Or(strings.TrimSpace(in.Name), "automation"),
		Source: in.Source,
		Params: maps.Clone(in.Params),
	}
	if s.Params == nil {
		s.Params = map[string]any{}
	}
	if in.Restart {
		if err := a.App(ctx, contract.AppRestart); err != nil {
			return contract.ScriptRun{}, err
		}
	}
	if in.Keep {
		m.mu.Lock()
		m.scripts = slices.DeleteFunc(slices.Clone(m.scripts), func(x contract.AutomationScript) bool { return x.Name == s.Name })
		m.scripts = append(m.scripts, s)
		if in.Watchers != nil {
			m.paused = !*in.Watchers
		}
		m.mu.Unlock()
		m.compileAll(ctx, a)
	} else if in.Watchers != nil {
		p := !*in.Watchers
		m.set(m.currentScripts(), &p)
	}
	runCtx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	return m.runScriptOnce(runCtx, a, s, true)
}

func (m *automationMgr) currentScripts() []contract.AutomationScript {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.scripts)
}

func compileAutomationScript(ctx context.Context, a *Agent, s contract.AutomationScript) (*parsedAutomation, error) {
	env := newAutomationEnv(ctx, a, s.Name, s.Params)
	if _, err := env.vm.RunString(preprocessAutomationJS(s.Source)); err != nil {
		return nil, fmt.Errorf("syntax/init: %w", err)
	}
	pa := &parsedAutomation{script: s, watchers: append([]autoWatcherSpec(nil), env.watchers...)}
	pa.watchers = append(pa.watchers, readDeclarativeWatchers(env.vm, s.Name)...)
	return pa, nil
}

func (m *automationMgr) runScriptOnce(ctx context.Context, a *Agent, s contract.AutomationScript, syncCheck bool) (contract.ScriptRun, error) {
	m.execMu.Lock()
	defer m.execMu.Unlock()

	env := newAutomationEnv(ctx, a, s.Name, s.Params)
	if _, err := env.vm.RunString(preprocessAutomationJS(s.Source)); err != nil {
		a.addScriptLog(contract.ScriptLog{At: time.Now(), Script: s.Name, Level: "e", Message: err.Error()})
		return contract.ScriptRun{Error: err.Error()}, nil
	}
	hooks := append([]goja.Callable(nil), env.startHooks...)
	if len(hooks) == 0 {
		for _, fnName := range []string{"onStart", "onReady"} {
			if v := env.vm.Get(fnName); v != nil && !goja.IsUndefined(v) {
				if fn, ok := goja.AssertFunction(v); ok {
					hooks = append(hooks, fn)
					break
				}
			}
		}
	}
	if len(hooks) == 0 && syncCheck {
		a.addScriptLog(contract.ScriptLog{At: time.Now(), Script: s.Name, Level: "i", Message: fmt.Sprintf("loaded (%d watcher(s))", len(env.watchers)+len(readDeclarativeWatchers(env.vm, s.Name)))})
		return contract.ScriptRun{OK: true}, nil
	}
	for _, fn := range hooks {
		if _, err := fn(goja.Undefined(), env.apiObj); err != nil {
			msg := cleanJSException(err)
			a.addScriptLog(contract.ScriptLog{At: time.Now(), Script: s.Name, Level: "e", Message: msg})
			return contract.ScriptRun{Error: msg}, nil
		}
	}
	return contract.ScriptRun{OK: true}, nil
}

func (m *automationMgr) watchLoop(ctx context.Context, a *Agent) {
	ticker := time.NewTicker(900 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.tickWatchers(ctx, a)
		}
	}
}

func (m *automationMgr) tickWatchers(ctx context.Context, a *Agent) {
	if a.busy.Load() || a.acting.Load() > 0 {
		return
	}
	m.mu.Lock()
	paused := m.paused
	parsed := slices.Clone(m.parsed)
	m.mu.Unlock()
	if paused || len(parsed) == 0 {
		return
	}
	hasNative, hasWeb := false, false
	for _, pa := range parsed {
		for _, w := range pa.watchers {
			if w.Scope == "web" {
				hasWeb = true
			} else {
				hasNative = true
			}
		}
	}
	var ui *contract.UIHierarchy
	if hasNative {
		if h, err := a.uiHierarchyOnce(ctx); err == nil {
			ui = &h
		}
	}
	webOpen := hasWeb && a.watch != nil && len(a.watch.pages()) > 0
	if ui == nil && !webOpen {
		return
	}

	now := time.Now()
	for _, pa := range parsed {
		for idx := range pa.watchers {
			if ctx.Err() != nil || a.busy.Load() || a.acting.Load() > 0 {
				return
			}
			w := &pa.watchers[idx]
			cooldown := time.Duration(cmp.Or(w.CooldownMS, 2000)) * time.Millisecond
			if !w.LastFired.IsZero() && now.Sub(w.LastFired) < cooldown {
				continue
			}
			matched := false
			if w.Scope == "web" {
				if webOpen {
					matched = webWatcherMatched(ctx, a, *w)
				}
			} else if ui != nil {
				matched = nativeWatcherMatched(*ui, *w)
			}
			if !matched {
				continue
			}
			w.LastFired = time.Now()
			if !m.execMu.TryLock() {
				continue
			}
			err := runWatcherHandler(ctx, a, pa.script, w.Name)
			m.execMu.Unlock()
			if err != nil {
				a.addScriptLog(contract.ScriptLog{At: time.Now(), Script: pa.script.Name, Level: "w", Message: fmt.Sprintf("watcher %s: %v", w.Name, err)})
			} else {
				a.addScriptLog(contract.ScriptLog{At: time.Now(), Script: pa.script.Name, Level: "i", Message: fmt.Sprintf("watcher %s fired", w.Name)})
			}
			return
		}
	}
}

func nativeWatcherMatched(ui contract.UIHierarchy, w autoWatcherSpec) bool {
	if w.Activity != "" && !strings.Contains(strings.ToLower(ui.Activity), strings.ToLower(w.Activity)) {
		return false
	}
	if w.ID != "" {
		return uiContainsID(ui, w.ID)
	}
	if w.Text != "" {
		return uiContainsText(ui, w.Text)
	}
	if len(w.TextAny) > 0 {
		for _, t := range w.TextAny {
			if uiContainsText(ui, t) {
				return true
			}
		}
		return false
	}
	if w.Desc != "" {
		q := strings.ToLower(w.Desc)
		for _, n := range ui.Nodes {
			if strings.Contains(strings.ToLower(n.Description), q) {
				return true
			}
		}
		return false
	}
	return false
}

func webWatcherMatched(ctx context.Context, a *Agent, w autoWatcherSpec) bool {
	var expr string
	switch {
	case w.JS != "":
		expr = fmt.Sprintf("Boolean(%s)", w.JS)
	case w.Selector != "":
		expr = fmt.Sprintf("!!document.querySelector(%q)", w.Selector)
	case w.Text != "":
		expr = fmt.Sprintf("Boolean(document.body && document.body.innerText.includes(%q))", w.Text)
	default:
		return false
	}
	resp, err := a.DevToolsCDP(ctx, contract.CDPRequest{Op: "eval", Expr: expr, TimeoutMS: 2000})
	return err == nil && resp.Exception == "" && resp.Result == "true"
}

func runWatcherHandler(ctx context.Context, a *Agent, s contract.AutomationScript, watcherName string) error {
	runCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	env := newAutomationEnv(runCtx, a, s.Name, s.Params)
	if _, err := env.vm.RunString(preprocessAutomationJS(s.Source)); err != nil {
		return err
	}
	if fn := env.watcherHandlers[watcherName]; fn != nil {
		_, err := fn(goja.Undefined(), env.apiObj)
		if err != nil {
			return errors.New(cleanJSException(err))
		}
		return nil
	}
	if dec := env.vm.Get("watchers"); dec != nil && !goja.IsUndefined(dec) {
		if arr, ok := dec.Export().([]any); ok {
			for i, raw := range arr {
				m, _ := raw.(map[string]any)
				name := cmp.Or(strFromMap(m, "name"), fmt.Sprintf("watcher-%d", i+1))
				if name != watcherName {
					continue
				}
				if obj := dec.ToObject(env.vm); obj != nil {
					if elem := obj.Get(strconv.Itoa(i)); elem != nil {
						if elemObj := elem.ToObject(env.vm); elemObj != nil {
							if fn, ok := goja.AssertFunction(elemObj.Get("then")); ok {
								_, err := fn(elem, env.apiObj)
								if err != nil {
									return errors.New(cleanJSException(err))
								}
								return nil
							}
						}
					}
				}
			}
		}
	}
	return nil
}

type automationEnv struct {
	vm              *goja.Runtime
	ctx             context.Context
	a               *Agent
	name            string
	startHooks      []goja.Callable
	watchers        []autoWatcherSpec
	watcherHandlers map[string]goja.Callable
	apiObj          goja.Value
}

func newAutomationEnv(ctx context.Context, a *Agent, name string, params map[string]any) *automationEnv {
	vm := goja.New()
	vm.SetFieldNameMapper(goja.TagFieldNameMapper("json", true))
	env := &automationEnv{
		vm:              vm,
		ctx:             ctx,
		a:               a,
		name:            name,
		watcherHandlers: map[string]goja.Callable{},
	}
	if params == nil {
		params = map[string]any{}
	}
	_ = vm.Set("params", params)

	logFn := func(level string) func(goja.FunctionCall) goja.Value {
		return func(call goja.FunctionCall) goja.Value {
			parts := make([]string, len(call.Arguments))
			for i, arg := range call.Arguments {
				parts[i] = arg.String()
			}
			a.addScriptLog(contract.ScriptLog{
				At: time.Now(), Script: name, Level: level, Message: strings.Join(parts, " "),
			})
			return goja.Undefined()
		}
	}
	_ = vm.Set("log", logFn("i"))
	_ = vm.Set("console", map[string]any{
		"log":   logFn("i"),
		"info":  logFn("i"),
		"warn":  logFn("w"),
		"error": logFn("e"),
	})
	_ = vm.Set("sleep", func(ms int) {
		if ms <= 0 {
			return
		}
		select {
		case <-ctx.Done():
			panic(vm.ToValue(ctx.Err().Error()))
		case <-time.After(time.Duration(ms) * time.Millisecond):
		}
	})

	registerStart := func(fn goja.Callable) {
		if fn != nil {
			env.startHooks = append(env.startHooks, fn)
		}
	}
	_ = vm.Set("onStart", registerStart)
	_ = vm.Set("onReady", registerStart)
	_ = vm.Set("watch", func(call goja.FunctionCall) goja.Value {
		w, fn := parseWatchCall(vm, name, len(env.watchers), call.Arguments)
		env.watchers = append(env.watchers, w)
		if fn != nil {
			env.watcherHandlers[w.Name] = fn
		}
		return goja.Undefined()
	})

	uiAPI := env.buildUIAPI()
	webAPI := env.buildWebAPI()
	appAPI := env.buildAppAPI()
	devAPI := env.buildDeviceAPI()
	mitmAPI := env.buildMITMAPI()

	_ = vm.Set("ui", uiAPI)
	_ = vm.Set("web", webAPI)
	_ = vm.Set("app", appAPI)
	_ = vm.Set("device", devAPI)
	_ = vm.Set("mitm", mitmAPI)

	env.apiObj = vm.ToValue(map[string]any{
		"ui":     uiAPI,
		"web":    webAPI,
		"app":    appAPI,
		"device": devAPI,
		"mitm":   mitmAPI,
		"params": params,
		"log":    logFn("i"),
		"sleep":  vm.Get("sleep"),
	})
	return env
}

func (e *automationEnv) fail(err error) {
	panic(e.vm.ToValue(err.Error()))
}

func (e *automationEnv) buildUIAPI() map[string]any {
	return map[string]any{
		"tree": func(args ...string) []map[string]any {
			h, err := e.a.UIHierarchy(e.ctx)
			if err != nil {
				e.fail(err)
			}
			q := ""
			if len(args) > 0 {
				q = strings.ToLower(args[0])
			}
			compact := contract.CompactUINodes(h)
			out := make([]map[string]any, 0, len(compact))
			for _, it := range compact {
				if q != "" {
					hay := strings.ToLower(it.Node.Text + " " + it.Node.Description + " " + it.Node.ResourceID + " " + it.Node.Class)
					if !strings.Contains(hay, q) {
						continue
					}
				}
				out = append(out, map[string]any{
					"ref":       it.Ref,
					"id":        it.Node.ResourceID,
					"text":      it.Node.Text,
					"desc":      it.Node.Description,
					"class":     it.Node.Class,
					"package":   it.Node.Package,
					"x":         it.Node.X,
					"y":         it.Node.Y,
					"w":         it.Node.W,
					"h":         it.Node.H,
					"clickable": it.Node.Clickable,
					"enabled":   it.Node.Enabled,
				})
			}
			return out
		},
		"exists": func(raw any) bool {
			h, err := e.a.uiHierarchyOnce(e.ctx)
			if err != nil {
				return false
			}
			if s, ok := raw.(string); ok {
				return uiContainsText(h, s) || uiContainsID(h, s)
			}
			if m, ok := raw.(map[string]any); ok {
				return waitSatisfied(h, actWaitFromMap(m))
			}
			return false
		},
		"wait": func(raw any) {
			w := contract.ActWait{TimeoutMS: 15000}
			switch t := raw.(type) {
			case string:
				w.Text = t
			case map[string]any:
				w = actWaitFromMap(t)
			default:
				e.fail(errors.New("ui.wait requires string or {text|id|gone|activity, timeoutMs?}"))
			}
			if err := e.a.execWait(e.ctx, w); err != nil {
				e.fail(err)
			}
		},
		"tap": func(raw any) {
			t := actTargetFromAny(raw)
			if err := e.a.execActStep(e.ctx, contract.DeviceActStep{Tap: &t}); err != nil {
				e.fail(err)
			}
		},
		"long": func(raw any) {
			t := actTargetFromAny(raw)
			if err := e.a.execActStep(e.ctx, contract.DeviceActStep{LongPress: &t}); err != nil {
				e.fail(err)
			}
		},
		"dismissIf": func(raw any) bool {
			h, err := e.a.uiHierarchyOnce(e.ctx)
			if err != nil {
				return false
			}
			t := actTargetFromAny(raw)
			node, err := contract.ResolveUITarget(h, t)
			if err != nil {
				return false
			}
			x, y := contract.NodeCenter(node.Node)
			return e.a.DeviceInput(e.ctx, contract.DeviceInput{Kind: contract.InputTap, X: x, Y: y}) == nil
		},
		"type": func(call goja.FunctionCall) goja.Value {
			if len(call.Arguments) == 0 {
				e.fail(errors.New("ui.type requires text or (target, text, submit?)"))
			}
			var step contract.ActType
			if len(call.Arguments) == 1 {
				step.Text = call.Arguments[0].String()
			} else {
				first := call.Arguments[0].Export()
				t := actTargetFromAny(first)
				if t.Ref != "" {
					step.Ref = t.Ref
				} else {
					if err := e.a.execActStep(e.ctx, contract.DeviceActStep{Tap: &t}); err != nil {
						e.fail(err)
					}
					time.Sleep(150 * time.Millisecond)
				}
				step.Text = call.Arguments[1].String()
				if len(call.Arguments) >= 3 {
					step.Submit = call.Arguments[2].ToBoolean()
				}
			}
			if err := e.a.execActStep(e.ctx, contract.DeviceActStep{Type: &step}); err != nil {
				e.fail(err)
			}
			return goja.Undefined()
		},
		"key": func(k string) {
			if err := e.a.execActStep(e.ctx, contract.DeviceActStep{Key: k}); err != nil {
				e.fail(err)
			}
		},
		"swipe": func(raw any) {
			var sw contract.ActSwipe
			switch v := raw.(type) {
			case string:
				sw.Direction = v
			case []any:
				if len(v) >= 4 {
					x1, y1, x2, y2 := toInt(v[0]), toInt(v[1]), toInt(v[2]), toInt(v[3])
					sw = contract.ActSwipe{X1: &x1, Y1: &y1, X2: &x2, Y2: &y2}
				}
			}
			if err := e.a.execActStep(e.ctx, contract.DeviceActStep{Swipe: &sw}); err != nil {
				e.fail(err)
			}
		},
	}
}

func (e *automationEnv) buildWebAPI() map[string]any {
	cdp := func(req contract.CDPRequest) contract.CDPResponse {
		resp, err := e.a.DevToolsCDP(e.ctx, req)
		if err != nil {
			e.fail(err)
		}
		if resp.Exception != "" {
			e.fail(errors.New(resp.Exception))
		}
		return resp
	}
	return map[string]any{
		"targets": func() []contract.DevToolsTarget {
			list, err := e.a.Targets(e.ctx)
			if err != nil {
				e.fail(err)
			}
			return list
		},
		"find": func(query string, roles ...string) []contract.AXNode {
			role := ""
			if len(roles) > 0 {
				role = roles[0]
			}
			return cdp(contract.CDPRequest{Op: "find", Query: query, Role: role}).AXNodes
		},
		"text": func(targets ...any) string {
			req := contract.CDPRequest{Op: "text"}
			if len(targets) > 0 {
				applyJSWebTarget(targets[0], &req)
			}
			return cdp(req).Result
		},
		"exists": func(q string) bool {
			expr := fmt.Sprintf(`(()=>{try{if(document.querySelector(%q))return true;}catch(e){}return Boolean(document.body&&document.body.innerText.includes(%q));})()`, q, q)
			resp, err := e.a.DevToolsCDP(e.ctx, contract.CDPRequest{Op: "eval", Expr: expr, TimeoutMS: 3000})
			return err == nil && resp.Exception == "" && resp.Result == "true"
		},
		"click": func(target any) {
			req := contract.CDPRequest{Op: "click"}
			applyJSWebTarget(target, &req)
			cdp(req)
		},
		"tap": func(target any) {
			req := contract.CDPRequest{Op: "tap"}
			applyJSWebTarget(target, &req)
			cdp(req)
		},
		"fill": func(target any, value string) {
			req := contract.CDPRequest{Op: "fill", Value: value}
			applyJSWebTarget(target, &req)
			cdp(req)
		},
		"select": func(opts map[string]any) {
			req := contract.CDPRequest{Op: "select", Value: strFromMap(opts, "value"), Label: strFromMap(opts, "label")}
			if t := cmp.Or(opts["target"], opts["ref"], opts["selector"]); t != nil {
				applyJSWebTarget(t, &req)
			}
			if b, ok := opts["checked"].(bool); ok {
				req.Checked = &b
			}
			if idx, ok := opts["index"]; ok {
				iv := toInt(idx)
				req.Index = &iv
			}
			cdp(req)
		},
		"key": func(k string) {
			cdp(contract.CDPRequest{Op: "key", Key: k})
		},
		"type": func(text string) {
			cdp(contract.CDPRequest{Op: "type", Value: text})
		},
		"navigate": func(u string) {
			cdp(contract.CDPRequest{Op: "navigate", URL: u})
		},
		"wait": func(opts map[string]any) {
			cdp(contract.CDPRequest{
				Op:        "wait",
				Selector:  strFromMap(opts, "selector"),
				Value:     strFromMap(opts, "text"),
				JS:        strFromMap(opts, "js"),
				Gone:      strFromMap(opts, "gone"),
				TimeoutMS: cmpOr(toInt(opts["timeoutMs"]), 15000),
			})
		},
		"eval": func(js string) string {
			return cdp(contract.CDPRequest{Op: "eval", Expr: js, TimeoutMS: 30000}).Result
		},
	}
}

func (e *automationEnv) buildAppAPI() map[string]any {
	return map[string]any{
		"restart":      func() { _ = e.a.App(e.ctx, contract.AppRestart) },
		"clearData":    func() { _ = e.a.App(e.ctx, contract.AppClearData) },
		"clearCache":   func() { _ = e.a.App(e.ctx, contract.AppClearCache) },
		"clearWebView": func() { _ = e.a.App(e.ctx, contract.AppClearWebView) },
		"open": func(link string) {
			if err := e.a.OpenURL(e.ctx, link); err != nil {
				e.fail(err)
			}
		},
	}
}

func (e *automationEnv) buildDeviceAPI() map[string]any {
	return map[string]any{
		"clipboard": func(args ...string) string {
			if len(args) > 0 {
				if err := e.a.SetClipboard(e.ctx, args[0]); err != nil {
					e.fail(err)
				}
				return args[0]
			}
			txt, err := e.a.Clipboard(e.ctx)
			if err != nil {
				e.fail(err)
			}
			return txt
		},
		"action": func(act string) {
			if err := e.a.DeviceAction(e.ctx, contract.DeviceAction(act)); err != nil {
				e.fail(err)
			}
		},
		"location": func(loc string) {
			if _, err := e.a.SetLocation(e.ctx, loc); err != nil {
				e.fail(err)
			}
		},
	}
}

func (e *automationEnv) buildMITMAPI() map[string]any {
	return map[string]any{
		"flows": func(args ...map[string]any) []contract.DevToolsRequest {
			var filter map[string]any
			if len(args) > 0 {
				filter = args[0]
			}
			flows, err := e.a.MITMFlows(e.ctx, contract.MITMQuery{
				Since: int64(toInt(filter["since"])), SinceTime: int64(toInt(filter["sinceTime"])),
				Host: strFromMap(filter, "host"), Path: strFromMap(filter, "path"), Contains: strFromMap(filter, "url"),
				Method: strFromMap(filter, "method"), Status: statusFromMap(filter), ContentType: strFromMap(filter, "contentType"),
				Limit: max(toInt(filter["limit"]), 0), Wait: min(max(toInt(filter["wait"]), 0), contract.MaxMITMWait),
			})
			if err != nil {
				e.fail(err)
			}
			return flows.Flows
		},
	}
}

func parseWatchCall(vm *goja.Runtime, scriptName string, idx int, args []goja.Value) (autoWatcherSpec, goja.Callable) {
	spec := autoWatcherSpec{Script: scriptName, Name: fmt.Sprintf("watcher-%d", idx+1), CooldownMS: 2000}
	var handler goja.Callable
	for _, a := range args {
		if a == nil || goja.IsUndefined(a) {
			continue
		}
		if fn, ok := goja.AssertFunction(a); ok {
			handler = fn
			continue
		}
		if s, ok := a.Export().(string); ok {
			spec.Name = s
			continue
		}
		if m, ok := a.Export().(map[string]any); ok {
			fillWatcherSpec(&spec, m)
		}
	}
	_ = vm
	return spec, handler
}

func readDeclarativeWatchers(vm *goja.Runtime, scriptName string) []autoWatcherSpec {
	dec := vm.Get("watchers")
	if dec == nil || goja.IsUndefined(dec) {
		return nil
	}
	arr, ok := dec.Export().([]any)
	if !ok {
		return nil
	}
	out := make([]autoWatcherSpec, 0, len(arr))
	for i, item := range arr {
		m, _ := item.(map[string]any)
		spec := autoWatcherSpec{Script: scriptName, Name: fmt.Sprintf("watcher-%d", i+1), CooldownMS: 2000}
		fillWatcherSpec(&spec, m)
		if when, ok := m["when"].(map[string]any); ok {
			fillWatcherSpec(&spec, when)
		}
		out = append(out, spec)
	}
	return out
}

func fillWatcherSpec(spec *autoWatcherSpec, m map[string]any) {
	if m == nil {
		return
	}
	if n := strFromMap(m, "name"); n != "" {
		spec.Name = n
	}
	if sc := strFromMap(m, "scope"); sc != "" {
		spec.Scope = sc
	}
	if v := strFromMap(m, "text"); v != "" {
		spec.Text = v
	}
	if v := strFromMap(m, "id"); v != "" {
		spec.ID = v
	}
	if v := strFromMap(m, "desc"); v != "" {
		spec.Desc = v
	}
	if v := strFromMap(m, "activity"); v != "" {
		spec.Activity = v
	}
	if v := strFromMap(m, "selector"); v != "" {
		spec.Selector = v
	}
	if v := strFromMap(m, "js"); v != "" {
		spec.JS = v
	}
	if cd := toInt(m["cooldownMs"]); cd > 0 {
		spec.CooldownMS = cd
	}
	if rawList, ok := m["textAny"].([]any); ok {
		for _, it := range rawList {
			if s, ok := it.(string); ok && s != "" {
				spec.TextAny = append(spec.TextAny, s)
			}
		}
	}
}

func actWaitFromMap(m map[string]any) contract.ActWait {
	return contract.ActWait{
		Text:      strFromMap(m, "text"),
		ID:        strFromMap(m, "id"),
		Gone:      strFromMap(m, "gone"),
		Activity:  strFromMap(m, "activity"),
		TimeoutMS: toInt(m["timeoutMs"]),
	}
}

func actTargetFromAny(raw any) contract.ActTarget {
	switch t := raw.(type) {
	case string:
		return contract.ActTarget{Ref: t}
	case []any:
		if len(t) >= 2 {
			x, y := toInt(t[0]), toInt(t[1])
			return contract.ActTarget{X: &x, Y: &y}
		}
	case map[string]any:
		res := contract.ActTarget{
			Ref:  strFromMap(t, "ref"),
			Text: strFromMap(t, "text"),
			ID:   strFromMap(t, "id"),
			Desc: strFromMap(t, "desc"),
		}
		if _, hasX := t["x"]; hasX {
			x, y := toInt(t["x"]), toInt(t["y"])
			res.X, res.Y = &x, &y
		}
		return res
	}
	return contract.ActTarget{}
}

func applyJSWebTarget(raw any, req *contract.CDPRequest) {
	switch t := raw.(type) {
	case string:
		t = strings.TrimSpace(t)
		if rest, ok := strings.CutPrefix(t, "w"); ok {
			var id int64
			if _, err := fmt.Sscanf(rest, "%d", &id); err == nil && id > 0 {
				req.NodeID = id
				return
			}
		}
		req.Selector = t
	case []any:
		if len(t) >= 2 {
			x, y := toFloat(t[0]), toFloat(t[1])
			req.X, req.Y = &x, &y
		}
	case map[string]any:
		if ref := strFromMap(t, "ref"); ref != "" {
			applyJSWebTarget(ref, req)
		} else if sel := strFromMap(t, "selector"); sel != "" {
			req.Selector = sel
		}
		if txt := strFromMap(t, "text"); txt != "" {
			req.Text = txt
		}
		if _, hasX := t["x"]; hasX {
			x, y := toFloat(t["x"]), toFloat(t["y"])
			req.X, req.Y = &x, &y
		}
	}
}

func statusFromMap(m map[string]any) string {
	if n := toInt(m["status"]); n > 0 {
		return strconv.Itoa(n)
	}
	return strFromMap(m, "status")
}

func strFromMap(m map[string]any, k string) string {
	if m == nil {
		return ""
	}
	s, _ := m[k].(string)
	return s
}

func toInt(v any) int {
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	}
	return 0
}

func toFloat(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case int:
		return float64(n)
	case int64:
		return float64(n)
	}
	return 0
}

func cleanJSException(err error) string {
	if err == nil {
		return ""
	}
	if ex, ok := errors.AsType[*goja.Exception](err); ok {
		return ex.Value().String()
	}
	return err.Error()
}
