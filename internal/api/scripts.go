package api

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/holtdroid/holtdroid/internal/agent/mitm"
	"github.com/holtdroid/holtdroid/internal/audit"
	"github.com/holtdroid/holtdroid/internal/auth"
	"github.com/holtdroid/holtdroid/internal/contract"
	"github.com/holtdroid/holtdroid/internal/storage"
)

// ScriptsConfig turns on the Frida script library (decision #198).
type ScriptsConfig struct {
	Enabled bool
	Storage storage.Config
}

const (
	scriptsPath       = "/api/v1/scripts"
	scriptsPrefix     = "scripts/"
	scriptLaunchTTL   = 7 * 24 * time.Hour
	maxScriptSource   = 256 << 10
	maxScriptParams   = 50
	maxLaunchScripts  = 20
	ScopePersonal     = "personal"
	ScopeGlobal       = "global"
	internalScriptURL = "/internal/scripts/"
)

var (
	errScriptsDisabled = errors.New("the Frida script library is turned off on this server")
	scriptIDRe         = regexp.MustCompile(`^[0-9a-f]{20}$`)
	paramNameRe        = regexp.MustCompile(`^[A-Za-z_$][A-Za-z0-9_$]*$`)
)

type scriptStore struct {
	store  storage.Store
	prefix string
}

func (st *scriptStore) key(scope, user, id string) string {
	if scope == ScopeGlobal {
		return st.prefix + "global/" + id + ".json"
	}
	return st.prefix + "users/" + userDir(user) + "/" + id + ".json"
}

type ScriptParam struct {
	Name        string `json:"name" minLength:"1" maxLength:"64" pattern:"^[A-Za-z_$][A-Za-z0-9_$]*$" doc:"read in the code as params.<name>"`
	Label       string `json:"label,omitempty" maxLength:"100"`
	Description string `json:"description,omitempty" maxLength:"500"`
	Type        string `json:"type" enum:"string,number,boolean"`
	Default     string `json:"default,omitempty" maxLength:"4096" doc:"used when a launch gives no value; as text, true/false for booleans"`
	Required    bool   `json:"required,omitempty" doc:"a launch must give a value when there is no default"`
}

const (
	KindFrida = "frida"
	KindMITM  = "mitm"
	KindDNS   = "dns"
)

type storedScript struct {
	ID          string                `json:"id"`
	Scope       string                `json:"scope"`
	Owner       string                `json:"owner"`
	Kind        string                `json:"kind,omitempty"`
	Name        string                `json:"name"`
	Description string                `json:"description,omitempty"`
	Source      string                `json:"source,omitempty"`
	Rules       []contract.MITMRule   `json:"rules,omitempty"`
	DNS         []contract.DNSRewrite `json:"dns,omitempty"`
	Params      []ScriptParam         `json:"params"`
	CreatedAt   time.Time             `json:"createdAt"`
	UpdatedAt   time.Time             `json:"updatedAt"`
	UpdatedBy   string                `json:"updatedBy"`
}

type Script struct {
	ID            string                `json:"id"`
	Scope         string                `json:"scope" enum:"personal,global"`
	Kind          string                `json:"kind" enum:"frida,mitm,dns" doc:"frida: JavaScript in the app; mitm: traffic rules; dns: DNS rewrites"`
	Name          string                `json:"name"`
	Description   string                `json:"description,omitempty"`
	Source        string                `json:"source"`
	Rules         []contract.MITMRule   `json:"rules"`
	DNS           []contract.DNSRewrite `json:"dns"`
	Params        []ScriptParam         `json:"params"`
	CreatedAt     time.Time             `json:"createdAt"`
	UpdatedAt     time.Time             `json:"updatedAt"`
	UpdatedBy     string                `json:"updatedBy"`
	UpdatedByName string                `json:"updatedByName,omitempty"`
	CanEdit       bool                  `json:"canEdit"`
}

type ScriptList struct {
	Items          []Script `json:"items"`
	CanWriteGlobal bool     `json:"canWriteGlobal" doc:"the caller is an admin and may create and edit global scripts"`
}

type ScriptInput struct {
	Scope       string                `json:"scope" enum:"personal,global"`
	Kind        string                `json:"kind,omitempty" enum:"frida,mitm,dns" doc:"frida when empty"`
	Name        string                `json:"name" minLength:"1" maxLength:"100"`
	Description string                `json:"description,omitempty" maxLength:"1000"`
	Source      string                `json:"source,omitempty" maxLength:"262144" doc:"frida: the JavaScript"`
	Rules       []contract.MITMRule   `json:"rules,omitempty" maxItems:"100" doc:"mitm: the traffic rules; {{NAME}} in their texts takes a parameter's value"`
	DNS         []contract.DNSRewrite `json:"dns,omitempty" maxItems:"500" doc:"dns: the rewrites; {{NAME}} in their texts takes a parameter's value"`
	Params      []ScriptParam         `json:"params,omitempty" maxItems:"50"`
}

// ScriptChoice picks a script for a launch: a saved one by id, or inline
// code, with values for its parameters.
type ScriptChoice struct {
	ID     string                `json:"id,omitempty" doc:"a saved script: the caller's own or a global one"`
	Source string                `json:"source,omitempty" maxLength:"262144" doc:"inline Frida JavaScript instead of a saved script"`
	Rules  []contract.MITMRule   `json:"rules,omitempty" maxItems:"100" doc:"inline traffic rules"`
	DNS    []contract.DNSRewrite `json:"dns,omitempty" maxItems:"500" doc:"inline DNS rewrites"`
	Name   string                `json:"name,omitempty" maxLength:"100" doc:"inline code's name, its logcat tag; inline-<n> when empty"`
	Params map[string]any        `json:"params,omitempty" doc:"values by parameter name: params.<name> in Frida code, {{NAME}} in rules and rewrites"`
}

func (s *Server) scriptView(ctx context.Context, who auth.Identity, st storedScript) Script {
	v := Script{
		ID: st.ID, Scope: st.Scope, Kind: cmp.Or(st.Kind, KindFrida), Name: st.Name, Description: st.Description, Source: st.Source,
		Rules: st.Rules, DNS: st.DNS, Params: st.Params,
		CreatedAt: st.CreatedAt, UpdatedAt: st.UpdatedAt, UpdatedBy: st.UpdatedBy,
		CanEdit: st.Scope == ScopePersonal && st.Owner == who.User || st.Scope == ScopeGlobal && who.Admin,
	}
	if v.Params == nil {
		v.Params = []ScriptParam{}
	}
	if v.Rules == nil {
		v.Rules = []contract.MITMRule{}
	}
	if v.DNS == nil {
		v.DNS = []contract.DNSRewrite{}
	}
	if s.users != nil && st.UpdatedBy != "" {
		v.UpdatedByName = s.users.Name(ctx, st.UpdatedBy)
	}
	return v
}

func checkScriptInput(in *ScriptInput) error {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return fmt.Errorf("%w: a script needs a name", contract.ErrInvalid)
	}
	if len(in.Params) > maxScriptParams {
		return fmt.Errorf("%w: at most %d parameters", contract.ErrInvalid, maxScriptParams)
	}
	seen := map[string]bool{}
	for i, p := range in.Params {
		if !paramNameRe.MatchString(p.Name) {
			return fmt.Errorf("%w: parameter %q: a name is letters, digits, _ and $, not starting with a digit", contract.ErrInvalid, p.Name)
		}
		if seen[p.Name] {
			return fmt.Errorf("%w: parameter %s is declared twice", contract.ErrInvalid, p.Name)
		}
		seen[p.Name] = true
		if p.Type == "" {
			in.Params[i].Type = "string"
		}
		if p.Default != "" {
			if _, err := paramValue(in.Params[i], p.Default); err != nil {
				return fmt.Errorf("%w: parameter %s: default %w", contract.ErrInvalid, p.Name, err)
			}
		}
	}
	if in.Params == nil {
		in.Params = []ScriptParam{}
	}
	in.Kind = cmp.Or(in.Kind, KindFrida)
	dummy := map[string]any{}
	for _, p := range in.Params {
		dummy[p.Name] = "x"
	}
	switch in.Kind {
	case KindFrida:
		in.Rules, in.DNS = nil, nil
	case KindMITM:
		in.Source, in.DNS = "", nil
		if len(in.Rules) == 0 {
			return fmt.Errorf("%w: a traffic script needs at least one rule", contract.ErrInvalid)
		}
		if _, _, err := mitm.Compile(fillRules(in.Rules, dummy, "")); err != nil {
			return err
		}
	case KindDNS:
		in.Source, in.Rules = "", nil
		if len(in.DNS) == 0 {
			return fmt.Errorf("%w: a DNS script needs at least one rewrite", contract.ErrInvalid)
		}
		for _, r := range in.DNS {
			if strings.TrimSpace(r.Pattern) == "" {
				return fmt.Errorf("%w: a rewrite needs a name to match", contract.ErrInvalid)
			}
		}
	}
	return nil
}

var placeholder = regexp.MustCompile(`\{\{\s*([A-Za-z_$][A-Za-z0-9_$]*)\s*\}\}`)

// fill puts parameter values in for {{NAME}}; an unknown or unset one
// becomes empty.
func fill(text string, params map[string]any) string {
	if !strings.Contains(text, "{{") {
		return text
	}
	return placeholder.ReplaceAllStringFunc(text, func(m string) string {
		v, ok := params[placeholder.FindStringSubmatch(m)[1]]
		if !ok || v == nil {
			return ""
		}
		if f, isNum := v.(float64); isNum {
			return strconv.FormatFloat(f, 'f', -1, 64)
		}
		return fmt.Sprint(v)
	})
}

func fillRules(in []contract.MITMRule, params map[string]any, script string) []contract.MITMRule {
	out := make([]contract.MITMRule, 0, len(in))
	for _, r := range in {
		r.ID, r.Script = "", cmp.Or(script, r.Script)
		r.Match.Host, r.Match.Path = fill(r.Match.Host, params), fill(r.Match.Path, params)
		r.Match.Methods = slices.Clone(r.Match.Methods)
		r.Body, r.ContentType, r.To = fill(r.Body, params), fill(r.ContentType, params), fill(r.To, params)
		r.Find, r.Replace = fill(r.Find, params), fill(r.Replace, params)
		if r.Set != nil {
			set := make(map[string]string, len(r.Set))
			for k, v := range r.Set {
				set[k] = fill(v, params)
			}
			r.Set = set
		}
		r.Remove = slices.Clone(r.Remove)
		out = append(out, r)
	}
	return out
}

func fillDNS(in []contract.DNSRewrite, params map[string]any) []contract.DNSRewrite {
	out := make([]contract.DNSRewrite, 0, len(in))
	for _, r := range in {
		r.Pattern, r.Target = fill(r.Pattern, params), fill(r.Target, params)
		addrs := make([]string, 0, len(r.Addresses))
		for _, a := range r.Addresses {
			addrs = append(addrs, fill(a, params))
		}
		r.Addresses = addrs
		out = append(out, r)
	}
	return out
}

// paramValue turns a launch's value (JSON) into the parameter's type.
func paramValue(p ScriptParam, v any) (any, error) {
	switch p.Type {
	case "number":
		switch n := v.(type) {
		case float64:
			return n, nil
		case string:
			f, err := strconv.ParseFloat(strings.TrimSpace(n), 64)
			if err != nil {
				return nil, fmt.Errorf("%q is not a number", n)
			}
			return f, nil
		}
		return nil, fmt.Errorf("%v is not a number", v)
	case "boolean":
		switch b := v.(type) {
		case bool:
			return b, nil
		case string:
			parsed, err := strconv.ParseBool(strings.TrimSpace(b))
			if err != nil {
				return nil, fmt.Errorf("%q is not true or false", b)
			}
			return parsed, nil
		}
		return nil, fmt.Errorf("%v is not true or false", v)
	default:
		if str, ok := v.(string); ok {
			return str, nil
		}
		return fmt.Sprint(v), nil
	}
}

// findScript is a saved script the caller may run: their own, or a global
// one.
func (s *Server) findScript(ctx context.Context, who auth.Identity, id string) (storedScript, error) {
	if s.scripts == nil {
		return storedScript{}, errScriptsDisabled
	}
	if !scriptIDRe.MatchString(id) {
		return storedScript{}, fmt.Errorf("%w: script %s", contract.ErrNotFound, id)
	}
	st, err := readJSON[storedScript](ctx, s.scripts.store, s.scripts.key(ScopePersonal, who.User, id))
	if errors.Is(err, contract.ErrNotFound) {
		st, err = readJSON[storedScript](ctx, s.scripts.store, s.scripts.key(ScopeGlobal, "", id))
	}
	if errors.Is(err, contract.ErrNotFound) {
		return storedScript{}, fmt.Errorf("%w: script %s", contract.ErrNotFound, id)
	}
	return st, err
}

// findScriptByRef looks up a saved script by ID or exact case-insensitive name.
func (s *Server) findScriptByRef(ctx context.Context, who auth.Identity, ref string) (storedScript, error) {
	if s.scripts == nil {
		return storedScript{}, errScriptsDisabled
	}
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return storedScript{}, fmt.Errorf("%w: empty script name or id", contract.ErrInvalid)
	}
	if scriptIDRe.MatchString(ref) {
		return s.findScript(ctx, who, ref)
	}
	items, err := s.listScripts(ctx, who)
	if err != nil {
		return storedScript{}, err
	}
	for _, item := range items {
		if strings.EqualFold(item.Name, ref) {
			return s.findScript(ctx, who, item.ID)
		}
	}
	return storedScript{}, fmt.Errorf("%w: saved script %q not found (check scripts.list)", contract.ErrNotFound, ref)
}

func (s *Server) listScripts(ctx context.Context, who auth.Identity) ([]Script, error) {
	var out []Script
	for _, prefix := range []string{s.scripts.prefix + "users/" + userDir(who.User) + "/", s.scripts.prefix + "global/"} {
		objs, err := s.scripts.store.List(ctx, prefix)
		if err != nil {
			return nil, err
		}
		for _, o := range objs {
			id := strings.TrimSuffix(strings.TrimPrefix(o.Key, prefix), ".json")
			if !scriptIDRe.MatchString(id) {
				continue
			}
			st, err := readJSON[storedScript](ctx, s.scripts.store, o.Key)
			if err != nil {
				s.log.Warn("unreadable script", "key", o.Key, "err", err)
				continue
			}
			out = append(out, s.scriptView(ctx, who, st))
		}
	}
	slices.SortFunc(out, func(a, b Script) int {
		if a.Scope != b.Scope {
			return strings.Compare(b.Scope, a.Scope)
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	if out == nil {
		out = []Script{}
	}
	return out, nil
}

func newScriptID() string {
	b := make([]byte, 10)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// scriptParams checks a launch's values against a script's parameters and
// gives them their types, defaults filled in.
func scriptParams(st storedScript, given map[string]any) (map[string]any, error) {
	params := map[string]any{}
	declared := map[string]bool{}
	for _, p := range st.Params {
		declared[p.Name] = true
		v, ok := given[p.Name]
		if !ok || v == nil || v == "" {
			if p.Default == "" {
				if p.Required {
					return nil, fmt.Errorf("%w: script %q needs %s", contract.ErrInvalid, st.Name, p.Name)
				}
				continue
			}
			v = p.Default
		}
		typed, err := paramValue(p, v)
		if err != nil {
			return nil, fmt.Errorf("%w: script %q, %s: %w", contract.ErrInvalid, st.Name, p.Name, err)
		}
		params[p.Name] = typed
	}
	for k := range given {
		if !declared[k] {
			return nil, fmt.Errorf("%w: script %q has no parameter %s", contract.ErrInvalid, st.Name, k)
		}
	}
	return params, nil
}

// resolveScripts checks a launch's choices and writes them, with their
// parameter values, where the session's agent downloads them; it returns
// that internal URL, the names, and whether any Frida code is in it.
func (s *Server) resolveScripts(ctx context.Context, who auth.Identity, choices []ScriptChoice) (string, []string, bool, error) {
	if len(choices) == 0 {
		return "", nil, false, nil
	}
	if s.scripts == nil {
		return "", nil, false, fmt.Errorf("%w: %w", contract.ErrInvalid, errScriptsDisabled)
	}
	if len(choices) > maxLaunchScripts {
		return "", nil, false, fmt.Errorf("%w: at most %d scripts per launch", contract.ErrInvalid, maxLaunchScripts)
	}
	bundle := contract.LaunchScripts{Frida: []contract.UserScript{}, MITM: []contract.MITMRule{}, DNS: []contract.DNSRewrite{}}
	names := make([]string, 0, len(choices))
	for i, c := range choices {
		inline := 0
		for _, set := range []bool{c.Source != "", len(c.Rules) > 0, len(c.DNS) > 0} {
			if set {
				inline++
			}
		}
		switch {
		case c.ID != "" && inline > 0:
			return "", nil, false, fmt.Errorf("%w: script %d: give an id or inline code, rules or rewrites, not both", contract.ErrInvalid, i+1)
		case inline > 1:
			return "", nil, false, fmt.Errorf("%w: script %d: one of source, rules or dns per entry", contract.ErrInvalid, i+1)
		case c.ID != "":
			st, err := s.findScript(ctx, who, c.ID)
			if err != nil {
				return "", nil, false, err
			}
			params, err := scriptParams(st, c.Params)
			if err != nil {
				return "", nil, false, err
			}
			switch cmp.Or(st.Kind, KindFrida) {
			case KindFrida:
				bundle.Frida = append(bundle.Frida, contract.UserScript{Name: st.Name, Source: st.Source, Params: params})
			case KindMITM:
				bundle.MITM = append(bundle.MITM, fillRules(st.Rules, params, st.Name)...)
			case KindDNS:
				bundle.DNS = append(bundle.DNS, fillDNS(st.DNS, params)...)
			}
			names = append(names, st.Name)
		case inline == 1:
			name := strings.TrimSpace(c.Name)
			if name == "" {
				name = "inline-" + strconv.Itoa(i+1)
			}
			params := c.Params
			if params == nil {
				params = map[string]any{}
			}
			switch {
			case c.Source != "":
				bundle.Frida = append(bundle.Frida, contract.UserScript{Name: name, Source: c.Source, Params: params})
			case len(c.Rules) > 0:
				bundle.MITM = append(bundle.MITM, fillRules(c.Rules, params, name)...)
			default:
				bundle.DNS = append(bundle.DNS, fillDNS(c.DNS, params)...)
			}
			names = append(names, name)
		default:
			return "", nil, false, fmt.Errorf("%w: script %d: give an id, a source, rules or dns", contract.ErrInvalid, i+1)
		}
	}
	if len(bundle.MITM) > 0 {
		rules, _, err := mitm.Compile(bundle.MITM)
		if err != nil {
			return "", nil, false, err
		}
		bundle.MITM = rules
	}
	id := newScriptID()
	if err := writeJSON(ctx, s.scripts.store, s.scripts.prefix+"launch/"+id+".json", bundle); err != nil {
		return "", nil, false, err
	}
	return strings.TrimRight(s.cfg.InternalURL, "/") + internalScriptURL + id, names, len(bundle.Frida) > 0, nil
}

func (s *Server) serveInternalScripts(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if s.scripts == nil || !scriptIDRe.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	rc, size, err := s.scripts.store.Get(r.Context(), s.scripts.prefix+"launch/"+id+".json")
	if errors.Is(err, storage.ErrNotExist) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer rc.Close()
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	_, _ = io.Copy(w, rc)
}

// scriptsLoop removes launch lists older than any session can live.
func (s *Server) scriptsLoop(ctx context.Context) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		objs, err := s.scripts.store.List(ctx, s.scripts.prefix+"launch/")
		if err == nil {
			for _, o := range objs {
				if s.now().Sub(o.Modified) > scriptLaunchTTL {
					_ = s.scripts.store.Delete(ctx, o.Key)
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

type scriptPath struct {
	ID string `path:"id"`
}

func (s *Server) registerScripts(api huma.API) {
	tags := []string{"scripts"}
	on := func() error {
		if s.scripts == nil {
			return huma.Error404NotFound(errScriptsDisabled.Error())
		}
		return nil
	}

	huma.Register(api, huma.Operation{
		OperationID: "listScripts", Method: http.MethodGet, Path: scriptsPath, Tags: tags,
		Description: "The caller's personal Frida scripts and the global ones (decision #198).",
	}, func(ctx context.Context, _ *struct{}) (*out[ScriptList], error) {
		if err := on(); err != nil {
			return nil, err
		}
		who, _ := auth.FromContext(ctx)
		items, err := s.listScripts(ctx, who)
		if err != nil {
			return nil, httpError(err)
		}
		return &out[ScriptList]{ScriptList{Items: items, CanWriteGlobal: who.Admin}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getScript", Method: http.MethodGet, Path: scriptsPath + "/{id}", Tags: tags,
	}, func(ctx context.Context, in *scriptPath) (*out[Script], error) {
		if err := on(); err != nil {
			return nil, err
		}
		who, _ := auth.FromContext(ctx)
		st, err := s.findScript(ctx, who, in.ID)
		if err != nil {
			return nil, httpError(err)
		}
		return &out[Script]{s.scriptView(ctx, who, st)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "createScript", Method: http.MethodPost, Path: scriptsPath, Tags: tags, DefaultStatus: http.StatusCreated,
		Description: "Saves a new script: personal for the caller, or global (admins only).",
	}, func(ctx context.Context, in *struct{ Body ScriptInput }) (*out[Script], error) {
		if err := on(); err != nil {
			return nil, err
		}
		who, _ := auth.FromContext(ctx)
		if in.Body.Scope == ScopeGlobal && !who.Admin {
			return nil, huma.Error403Forbidden("only admins write global scripts")
		}
		if err := checkScriptInput(&in.Body); err != nil {
			return nil, httpError(err)
		}
		now := s.now().UTC()
		st := storedScript{
			ID: newScriptID(), Scope: in.Body.Scope, Owner: who.User, Kind: in.Body.Kind, Name: in.Body.Name, Description: in.Body.Description,
			Source: in.Body.Source, Rules: in.Body.Rules, DNS: in.Body.DNS, Params: in.Body.Params, CreatedAt: now, UpdatedAt: now, UpdatedBy: who.User,
		}
		if err := writeJSON(ctx, s.scripts.store, s.scripts.key(st.Scope, who.User, st.ID), st); err != nil {
			return nil, httpError(err)
		}
		s.emit(ctx, audit.Event{Action: audit.ScriptCreate, Details: map[string]string{"script": st.ID, "name": st.Name, "scope": st.Scope}})
		return &out[Script]{s.scriptView(ctx, who, st)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "updateScript", Method: http.MethodPut, Path: scriptsPath + "/{id}", Tags: tags,
		Description: "Replaces a script's name, description, code and parameters; its scope stays. Sessions already running keep the old code.",
	}, func(ctx context.Context, in *struct {
		ID   string `path:"id"`
		Body ScriptInput
	},
	) (*out[Script], error) {
		if err := on(); err != nil {
			return nil, err
		}
		who, _ := auth.FromContext(ctx)
		st, err := s.findScript(ctx, who, in.ID)
		if err != nil {
			return nil, httpError(err)
		}
		if !s.scriptView(ctx, who, st).CanEdit {
			return nil, huma.Error403Forbidden("only admins edit global scripts")
		}
		if err := checkScriptInput(&in.Body); err != nil {
			return nil, httpError(err)
		}
		if cmp.Or(st.Kind, KindFrida) != in.Body.Kind {
			return nil, huma.Error422UnprocessableEntity("a script's kind can't change; create a new one")
		}
		st.Name, st.Description, st.Source, st.Rules, st.DNS, st.Params = in.Body.Name, in.Body.Description, in.Body.Source, in.Body.Rules, in.Body.DNS, in.Body.Params
		st.UpdatedAt, st.UpdatedBy = s.now().UTC(), who.User
		if err := writeJSON(ctx, s.scripts.store, s.scripts.key(st.Scope, st.Owner, st.ID), st); err != nil {
			return nil, httpError(err)
		}
		s.emit(ctx, audit.Event{Action: audit.ScriptUpdate, Details: map[string]string{"script": st.ID, "name": st.Name, "scope": st.Scope}})
		return &out[Script]{s.scriptView(ctx, who, st)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "deleteScript", Method: http.MethodDelete, Path: scriptsPath + "/{id}", Tags: tags, DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *scriptPath) (*struct{}, error) {
		if err := on(); err != nil {
			return nil, err
		}
		who, _ := auth.FromContext(ctx)
		st, err := s.findScript(ctx, who, in.ID)
		if err != nil {
			return nil, httpError(err)
		}
		if !s.scriptView(ctx, who, st).CanEdit {
			return nil, huma.Error403Forbidden("only admins delete global scripts")
		}
		if err := s.scripts.store.Delete(ctx, s.scripts.key(st.Scope, st.Owner, st.ID)); err != nil {
			return nil, httpError(err)
		}
		s.emit(ctx, audit.Event{Action: audit.ScriptDelete, Details: map[string]string{"script": st.ID, "name": st.Name, "scope": st.Scope}})
		return nil, nil
	})
}
