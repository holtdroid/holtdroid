package fake

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/holtdroid/holtdroid/internal/agent/mitm"
	"github.com/holtdroid/holtdroid/internal/contract"
)

// fakeScripts pretends to load scripts: one that says throw fails with that
// line as its error, every other one logs that it loaded.
type fakeScripts struct {
	scripts []contract.UserScript
	rules   []contract.MITMRule
	log     []contract.ScriptLog
	subs    map[chan contract.ScriptLog]struct{}
}

func (d *device) scriptLine(name, level, message string) {
	l := contract.ScriptLog{At: time.Now(), Script: name, Level: level, Message: message}
	d.fs2.log = append(d.fs2.log, l)
	for ch := range d.fs2.subs {
		select {
		case ch <- l:
		default:
		}
	}
}

func (d *device) Scripts(context.Context) contract.ScriptsState {
	d.mu.Lock()
	defer d.mu.Unlock()
	return contract.ScriptsState{Available: true, Running: d.s.State == contract.StateReady && !d.appClosed, Scripts: append([]contract.UserScript{}, d.fs2.scripts...)}
}

func (d *device) SetScripts(ctx context.Context, in []contract.UserScript) (contract.ScriptsState, error) {
	d.mu.Lock()
	d.fs2.scripts = slices.Clone(in)
	d.mu.Unlock()
	return d.Scripts(ctx), nil
}

func (d *device) RunScript(_ context.Context, in contract.RunScript) (contract.ScriptRun, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if i := strings.Index(in.Source, "throw"); i >= 0 {
		msg := strings.TrimSpace(strings.SplitN(in.Source[i:], "\n", 2)[0])
		d.scriptLine(in.Name, "e", in.Name+": "+msg)
		return contract.ScriptRun{Error: msg}, nil
	}
	if in.Keep || in.Restart {
		d.fs2.scripts = append(slices.DeleteFunc(d.fs2.scripts, func(s contract.UserScript) bool { return s.Name == in.Name }),
			contract.UserScript{Name: in.Name, Source: in.Source, Params: in.Params})
	}
	d.scriptLine(in.Name, "i", "loaded")
	return contract.ScriptRun{OK: true}, nil
}

func (d *device) WatchScriptLog(ctx context.Context, send func(contract.ScriptLog) error) error {
	ch := make(chan contract.ScriptLog, 64)
	d.mu.Lock()
	first := slices.Clone(d.fs2.log)
	if d.fs2.subs == nil {
		d.fs2.subs = map[chan contract.ScriptLog]struct{}{}
	}
	d.fs2.subs[ch] = struct{}{}
	d.mu.Unlock()
	defer func() {
		d.mu.Lock()
		delete(d.fs2.subs, ch)
		d.mu.Unlock()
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

func (d *device) MITMRules(context.Context) contract.MITMRules {
	d.mu.Lock()
	defer d.mu.Unlock()
	return contract.MITMRules{Rules: append([]contract.MITMRule{}, d.fs2.rules...)}
}

func (d *device) SetMITMRules(_ context.Context, in contract.MITMRules) (contract.MITMRules, error) {
	rules, _, err := mitm.Compile(in.Rules)
	if err != nil {
		return contract.MITMRules{}, fmt.Errorf("%w", err)
	}
	d.mu.Lock()
	d.fs2.rules = rules
	d.mu.Unlock()
	return contract.MITMRules{Rules: rules}, nil
}
