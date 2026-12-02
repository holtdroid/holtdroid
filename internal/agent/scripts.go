package agent

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/holtdroid/holtdroid/internal/contract"
)

const scriptLogKept = 500

// scriptRunner is an instrumenter that loads users' Frida scripts.
type scriptRunner interface {
	SetScripts([]contract.UserScript)
	Scripts() []contract.UserScript
	RunUser(app App, us contract.UserScript) error
	SetScriptLog(func(contract.ScriptLog))
}

type scriptLog struct {
	lines []contract.ScriptLog
	subs  map[chan contract.ScriptLog]struct{}
}

func (a *Agent) runner() (scriptRunner, bool) {
	r, ok := a.inst.(scriptRunner)
	return r, ok
}

func (a *Agent) addScriptLog(l contract.ScriptLog) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.slog.lines = append(a.slog.lines, l)
	if len(a.slog.lines) > scriptLogKept {
		a.slog.lines = slices.Delete(a.slog.lines, 0, len(a.slog.lines)-scriptLogKept)
	}
	for ch := range a.slog.subs {
		select {
		case ch <- l:
		default:
		}
	}
}

// loadScripts applies what the launch picked from the script library, in
// the order an app start needs it: DNS answers, traffic rules (with HTTPS
// decryption, which they need), then the Frida scripts.
func (a *Agent) loadScripts(ctx context.Context) {
	if r, ok := a.runner(); ok {
		r.SetScriptLog(a.addScriptLog)
	}
	var bundle contract.LaunchScripts
	err := getJSON(ctx, a.hc, a.cfg.Scripts, &bundle)
	for attempt := 0; err != nil && attempt < 4; attempt++ {
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
		err = getJSON(ctx, a.hc, a.cfg.Scripts, &bundle)
	}
	if err != nil {
		a.log.Warn("download the session's scripts; starting the app without them", "err", err)
		return
	}
	if len(bundle.DNS) > 0 {
		if a.resolver == nil {
			a.log.Warn("DNS rewrites need the VPN sidecar; skipped", "count", len(bundle.DNS))
		} else {
			settings := a.resolver.Settings()
			settings.Rewrites = append(slices.DeleteFunc(settings.Rewrites, func(r contract.DNSRewrite) bool {
				return slices.ContainsFunc(bundle.DNS, func(b contract.DNSRewrite) bool { return b.Pattern == r.Pattern })
			}), bundle.DNS...)
			if _, err := a.resolver.Set(ctx, settings); err != nil {
				a.log.Warn("DNS rewrites", "err", err)
			}
		}
	}
	if len(bundle.MITM) > 0 {
		if a.traffic == nil {
			a.log.Warn("traffic rules need the traffic proxy; skipped", "count", len(bundle.MITM))
		} else {
			if _, err := a.traffic.proxy.SetRules(bundle.MITM); err != nil {
				a.log.Warn("traffic rules", "err", err)
			} else if !a.traffic.proxy.Inspect() {
				if _, err := a.traffic.set(ctx, contract.SetMITM{InspectHTTPS: true}); err != nil {
					a.log.Warn("traffic rules apply to plain HTTP only: HTTPS stays encrypted", "err", err)
				}
			}
		}
	}
	if len(bundle.Frida) > 0 {
		r, ok := a.runner()
		if !ok {
			a.log.Warn("this device can't load Frida scripts; starting the app without them")
		} else {
			r.SetScripts(bundle.Frida)
		}
	}
	if len(bundle.Automation) > 0 {
		a.auto.set(bundle.Automation, nil)
	}
	a.log.Info("session scripts", "frida", len(bundle.Frida), "mitm", len(bundle.MITM), "dns", len(bundle.DNS), "automation", len(bundle.Automation))
}

var errNoScripts = fmt.Errorf("%w: this device doesn't run the app under Frida, so it can't load scripts", contract.ErrInvalid)

func (a *Agent) Scripts(context.Context) contract.ScriptsState {
	r, ok := a.runner()
	if !ok {
		return contract.ScriptsState{Scripts: []contract.UserScript{}}
	}
	scripts := r.Scripts()
	if scripts == nil {
		scripts = []contract.UserScript{}
	}
	return contract.ScriptsState{Available: true, Running: a.currentApp() != nil, Scripts: scripts}
}

func (a *Agent) SetScripts(ctx context.Context, in []contract.UserScript) (contract.ScriptsState, error) {
	r, ok := a.runner()
	if !ok {
		return contract.ScriptsState{}, errNoScripts
	}
	r.SetScripts(in)
	return a.Scripts(ctx), nil
}

func withScript(list []contract.UserScript, us contract.UserScript) []contract.UserScript {
	out := slices.DeleteFunc(slices.Clone(list), func(s contract.UserScript) bool { return s.Name == us.Name })
	return append(out, us)
}

func (a *Agent) RunScript(ctx context.Context, in contract.RunScript) (contract.ScriptRun, error) {
	r, ok := a.runner()
	if !ok {
		return contract.ScriptRun{}, errNoScripts
	}
	us := contract.UserScript{Name: in.Name, Source: in.Source, Params: in.Params}
	if us.Params == nil {
		us.Params = map[string]any{}
	}
	if in.Restart {
		r.SetScripts(withScript(r.Scripts(), us))
		if err := a.App(ctx, contract.AppRestart); err != nil {
			return contract.ScriptRun{}, err
		}
		return contract.ScriptRun{OK: true}, nil
	}
	app := a.currentApp()
	if app == nil {
		return contract.ScriptRun{}, fmt.Errorf("%w: the app isn't running; run the script with a restart", contract.ErrInvalid)
	}
	if err := r.RunUser(app, us); err != nil {
		return contract.ScriptRun{Error: strings.TrimPrefix(err.Error(), "runUser: ")}, nil
	}
	if in.Keep {
		r.SetScripts(withScript(r.Scripts(), us))
	}
	return contract.ScriptRun{OK: true}, nil
}

func (a *Agent) WatchScriptLog(ctx context.Context, send func(contract.ScriptLog) error) error {
	ch := make(chan contract.ScriptLog, 256)
	a.mu.Lock()
	first := slices.Clone(a.slog.lines)
	if a.slog.subs == nil {
		a.slog.subs = map[chan contract.ScriptLog]struct{}{}
	}
	a.slog.subs[ch] = struct{}{}
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		delete(a.slog.subs, ch)
		a.mu.Unlock()
	}()
	for _, l := range first {
		if err := send(l); err != nil {
			return err
		}
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case l := <-ch:
			if err := send(l); err != nil {
				return err
			}
		}
	}
}

func (a *Agent) Automation(context.Context) contract.AutomationState {
	return a.auto.state(a.currentApp() != nil)
}

func (a *Agent) SetAutomation(ctx context.Context, in []contract.AutomationScript, paused *bool) (contract.AutomationState, error) {
	a.auto.set(in, paused)
	a.auto.compileAll(ctx, a)
	return a.Automation(ctx), nil
}

func (a *Agent) RunAutomation(ctx context.Context, in contract.RunAutomation) (contract.ScriptRun, error) {
	return a.auto.runNow(ctx, a, in)
}

func (a *Agent) ScriptLogs(_ context.Context, limit int) ([]contract.ScriptLog, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if limit <= 0 || limit > len(a.slog.lines) {
		return slices.Clone(a.slog.lines), nil
	}
	return slices.Clone(a.slog.lines[len(a.slog.lines)-limit:]), nil
}

func (a *Agent) MITMRules(context.Context) contract.MITMRules {
	if a.traffic == nil {
		return contract.MITMRules{Rules: []contract.MITMRule{}}
	}
	return contract.MITMRules{Rules: a.traffic.proxy.Rules()}
}

func (a *Agent) SetMITMRules(ctx context.Context, in contract.MITMRules) (contract.MITMRules, error) {
	if a.traffic == nil {
		return contract.MITMRules{}, fmt.Errorf("%w: this session has no traffic proxy", contract.ErrInvalid)
	}
	rules, err := a.traffic.proxy.SetRules(in.Rules)
	if err != nil {
		return contract.MITMRules{}, err
	}
	return contract.MITMRules{Rules: rules}, nil
}
