package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/holtdroid/holtdroid/internal/contract"
)

func TestScripts(t *testing.T) {
	h := newHarness(t, 4)
	source := "Java.perform(function () { console.log(params.MY_URL) })"
	personal := map[string]any{
		"scope": "personal", "name": "Game URL", "source": source,
		"params": []map[string]any{
			{"name": "MY_URL", "type": "string", "required": true},
			{"name": "RETRIES", "type": "number", "default": "3"},
			{"name": "VERBOSE", "type": "boolean"},
		},
	}
	if rec := h.do(http.MethodPost, scriptsPath, "bob", "", map[string]any{"scope": "global", "name": "x", "source": "1"}); rec.Code != http.StatusForbidden {
		t.Fatalf("global by a user: %d", rec.Code)
	}
	bad := map[string]any{"scope": "personal", "name": "x", "source": "1", "params": []map[string]any{{"name": "A", "type": "number", "default": "lots"}}}
	if rec := h.do(http.MethodPost, scriptsPath, "bob", "", bad); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("bad default: %d %s", rec.Code, rec.Body)
	}
	mine := decode[Script](t, h.do(http.MethodPost, scriptsPath, "bob", "", personal))
	global := decode[Script](t, h.do(http.MethodPost, scriptsPath, "root", "admins", map[string]any{"scope": "global", "name": "Log", "source": "console.log(1)"}))
	if !mine.CanEdit || mine.Scope != ScopePersonal || len(mine.Params) != 3 || !global.CanEdit {
		t.Fatalf("created %+v / %+v", mine, global)
	}

	list := decode[ScriptList](t, h.do(http.MethodGet, scriptsPath, "bob", "", nil))
	if len(list.Items) != 2 || list.CanWriteGlobal || list.Items[0].ID != mine.ID || list.Items[1].CanEdit {
		t.Fatalf("bob's list = %+v", list)
	}
	if others := decode[ScriptList](t, h.do(http.MethodGet, scriptsPath, "carol", "", nil)); len(others.Items) != 1 {
		t.Fatalf("carol sees %+v", others.Items)
	}
	if rec := h.do(http.MethodGet, scriptsPath+"/"+mine.ID, "carol", "", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("someone else's script: %d", rec.Code)
	}
	if rec := h.do(http.MethodPut, scriptsPath+"/"+global.ID, "bob", "", map[string]any{"scope": "global", "name": "Log", "source": "2"}); rec.Code != http.StatusForbidden {
		t.Fatalf("a user edits a global script: %d", rec.Code)
	}
	if mine.Slug != "game-url" || global.Slug != "log" {
		t.Fatalf("auto slugs = %q / %q", mine.Slug, global.Slug)
	}
	bySlug := decode[Script](t, h.do(http.MethodGet, scriptsPath+"/game-url", "bob", "", nil))
	if bySlug.ID != mine.ID {
		t.Fatalf("lookup by slug got id=%s, want %s", bySlug.ID, mine.ID)
	}
	if rec := h.do(http.MethodPost, scriptsPath, "bob", "", map[string]any{"scope": "personal", "slug": "game-url", "name": "Duplicate", "source": "1"}); rec.Code != http.StatusConflict {
		t.Fatalf("duplicate slug: %d %s", rec.Code, rec.Body)
	}

	launch := func(user string, scripts []map[string]any) *httptest.ResponseRecorder {
		return h.do(http.MethodPost, "/api/v1/sessions", user, "", map[string]any{
			"source": "local", "artifactId": encodeID("hello.apk"), "provider": "fake", "scripts": scripts,
		})
	}
	for name, c := range map[string][]map[string]any{
		"a required parameter is missing": {{"id": mine.ID}},
		"a number that isn't one":         {{"id": mine.ID, "params": map[string]any{"MY_URL": "https://x", "RETRIES": "many"}}},
		"an unknown parameter":            {{"id": mine.ID, "params": map[string]any{"MY_URL": "https://x", "OTHER": 1}}},
		"neither an id nor a source":      {{"params": map[string]any{}}},
	} {
		if rec := launch("bob", c); rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	if rec := launch("carol", []map[string]any{{"id": mine.ID, "params": map[string]any{"MY_URL": "https://x"}}}); rec.Code != http.StatusNotFound {
		t.Fatalf("carol launches bob's script: %d", rec.Code)
	}

	rec := launch("bob", []map[string]any{
		{"id": mine.ID, "params": map[string]any{"MY_URL": "https://test.example/page", "VERBOSE": "true"}},
		{"id": global.ID},
		{"source": "console.log(params.N)", "params": map[string]any{"N": 7}},
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("launch: %d %s", rec.Code, rec.Body)
	}
	v := decode[SessionView](t, rec)
	url := h.provider.ScriptsURL(v.ID)
	_, id, ok := strings.Cut(url, internalScriptURL)
	if !ok {
		t.Fatalf("scripts URL = %q", url)
	}
	got := httptest.NewRecorder()
	h.internal.ServeHTTP(got, httptest.NewRequest(http.MethodGet, internalScriptURL+id, nil))
	var bundle contract.LaunchScripts
	if err := json.Unmarshal(got.Body.Bytes(), &bundle); err != nil {
		t.Fatal(err)
	}
	want := []contract.UserScript{
		{Name: "Game URL", Source: source, Params: map[string]any{"MY_URL": "https://test.example/page", "RETRIES": float64(3), "VERBOSE": true}},
		{Name: "Log", Source: "console.log(1)", Params: map[string]any{}},
		{Name: "inline-3", Source: "console.log(params.N)", Params: map[string]any{"N": float64(7)}},
	}
	wantJSON, _ := json.Marshal(want)
	gotJSON, _ := json.Marshal(bundle.Frida)
	if string(gotJSON) != string(wantJSON) || len(bundle.MITM) != 0 || len(bundle.DNS) != 0 {
		t.Fatalf("bundle\n got %s\nwant %s", gotJSON, wantJSON)
	}

	if rec := h.do(http.MethodDelete, scriptsPath+"/"+mine.ID, "bob", "", nil); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d", rec.Code)
	}
	if rec := h.do(http.MethodGet, scriptsPath+"/"+mine.ID, "bob", "", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("after delete: %d", rec.Code)
	}
	if _, err := h.provider.Get(context.Background(), v.ID); err != nil {
		t.Fatal(err)
	}
}

func TestScriptsDisabled(t *testing.T) {
	h := newHarnessWith(t, 1, func(c *Config) { c.Scripts.Enabled = false })
	if rec := h.do(http.MethodGet, scriptsPath, "bob", "", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("list: %d", rec.Code)
	}
	rec := h.do(http.MethodPost, "/api/v1/sessions", "bob", "", map[string]any{
		"source": "local", "artifactId": encodeID("hello.apk"), "provider": "fake", "scripts": []map[string]any{{"source": "1"}},
	})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("launch with scripts: %d %s", rec.Code, rec.Body)
	}
}

func TestTrafficAndDNSScripts(t *testing.T) {
	h := newHarness(t, 4)
	if rec := h.do(http.MethodPost, scriptsPath, "bob", "", map[string]any{"scope": "personal", "kind": "mitm", "name": "x", "rules": []map[string]any{
		{"enabled": true, "action": "replace", "find": "(", "regex": true},
	}}); rec.Code != http.StatusBadRequest && rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("bad regex: %d %s", rec.Code, rec.Body)
	}
	rules := decode[Script](t, h.do(http.MethodPost, scriptsPath, "bob", "", map[string]any{
		"scope": "personal", "kind": "mitm", "name": "Staging",
		"params": []map[string]any{{"name": "HOST", "type": "string", "required": true}},
		"rules": []map[string]any{
			{"name": "to staging", "enabled": true, "match": map[string]any{"host": "api.example.com"}, "action": "redirect", "to": "https://{{HOST}}"},
			{"name": "flag", "enabled": true, "action": "replace", "find": "beta=0", "replace": "beta=1"},
		},
	}))
	dns := decode[Script](t, h.do(http.MethodPost, scriptsPath, "bob", "", map[string]any{
		"scope": "personal", "kind": "dns", "name": "Test host",
		"params": []map[string]any{{"name": "IP", "type": "string", "default": "10.0.0.5"}},
		"dns":    []map[string]any{{"pattern": "*.example.com", "kind": "address", "addresses": []string{"{{IP}}"}, "ttl": 30, "enabled": true}},
	}))
	if rules.Kind != KindMITM || len(rules.Rules) != 2 || dns.Kind != KindDNS || rules.Source != "" {
		t.Fatalf("created %+v / %+v", rules, dns)
	}
	if rec := h.do(http.MethodPut, scriptsPath+"/"+rules.ID, "bob", "", map[string]any{"scope": "personal", "kind": "dns", "name": "x", "dns": []map[string]any{{"pattern": "a", "kind": "nxdomain"}}}); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("kind change: %d", rec.Code)
	}
	rec := h.do(http.MethodPost, "/api/v1/sessions", "bob", "", map[string]any{
		"source": "local", "artifactId": encodeID("hello.apk"), "provider": "fake",
		"scripts": []map[string]any{
			{"id": rules.ID, "params": map[string]any{"HOST": "staging.example.com"}},
			{"id": dns.ID},
			{"name": "block ads", "rules": []map[string]any{{"enabled": true, "match": map[string]any{"host": "ads.example.com"}, "action": "block"}}},
		},
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("launch: %d %s", rec.Code, rec.Body)
	}
	v := decode[SessionView](t, rec)
	_, id, _ := strings.Cut(h.provider.ScriptsURL(v.ID), internalScriptURL)
	got := httptest.NewRecorder()
	h.internal.ServeHTTP(got, httptest.NewRequest(http.MethodGet, internalScriptURL+id, nil))
	var bundle contract.LaunchScripts
	if err := json.Unmarshal(got.Body.Bytes(), &bundle); err != nil {
		t.Fatal(err)
	}
	if len(bundle.Frida) != 0 || len(bundle.MITM) != 3 || len(bundle.DNS) != 1 {
		t.Fatalf("bundle = %+v", bundle)
	}
	if bundle.MITM[0].To != "https://staging.example.com" || bundle.MITM[0].Script != "Staging" || bundle.MITM[0].ID == "" || bundle.MITM[2].Script != "block ads" {
		t.Fatalf("rules = %+v", bundle.MITM)
	}
	if bundle.DNS[0].Addresses[0] != "10.0.0.5" {
		t.Fatalf("dns = %+v", bundle.DNS)
	}

	if rec := h.do(http.MethodPut, "/s/fake/"+v.ID+"/v1/mitm/rules", "carol", "", map[string]any{"rules": []any{}}); rec.Code != http.StatusForbidden {
		t.Fatalf("someone else's rules: %d", rec.Code)
	}
	if rec := h.do(http.MethodPost, "/s/fake/"+v.ID+"/v1/scripts/run", "carol", "", map[string]any{"name": "x", "source": "1"}); rec.Code != http.StatusForbidden {
		t.Fatalf("someone else's script run: %d", rec.Code)
	}
}

func TestScriptAppsFilterSlugAndAutomationLaunch(t *testing.T) {
	h := newHarness(t, 4)
	auto := decode[Script](t, h.do(http.MethodPost, scriptsPath, "bob", "", map[string]any{
		"scope":  "personal",
		"kind":   "automation",
		"slug":   "auto-login",
		"name":   "Auto Login",
		"apps":   []string{"com.example.helloworld"},
		"source": "function onStart({ ui, params }) { ui.tap({ text: params.BTN }) }",
		"params": []map[string]any{{"name": "BTN", "type": "string", "required": true}},
	}))
	otherOnly := decode[Script](t, h.do(http.MethodPost, scriptsPath, "bob", "", map[string]any{
		"scope": "personal", "kind": "automation", "slug": "other-only", "name": "Other App",
		"apps": []string{"com.other.app"}, "source": "function onStart() {}",
	}))
	allApps := decode[Script](t, h.do(http.MethodPost, scriptsPath, "bob", "", map[string]any{
		"scope": "personal", "kind": "automation", "slug": "global-watch", "name": "Global Watch",
		"source": "watch('perm', {scope:'system', text:'Allow'}, ({ui}) => ui.tap({text:'Allow'}))",
	}))
	if auto.Kind != KindAutomation || len(auto.Apps) != 1 || otherOnly.Slug != "other-only" || len(allApps.Apps) != 0 {
		t.Fatalf("created unexpected scripts: %+v / %+v / %+v", auto, otherOnly, allApps)
	}

	filtered := decode[ScriptList](t, h.do(http.MethodGet, scriptsPath+"?package=com.example.helloworld", "bob", "", nil))
	if len(filtered.Items) != 2 {
		t.Fatalf("filtered list got %d items (%+v), want 2 (auto + global-watch)", len(filtered.Items), filtered.Items)
	}

	rec := h.do(http.MethodPost, "/api/v1/sessions", "bob", "", map[string]any{
		"source": "local", "artifactId": encodeID("hello.apk"), "provider": "fake",
		"scripts": []map[string]any{
			{"slug": "auto-login", "params": map[string]any{"BTN": "Sign in"}},
			{"slug": "global-watch"},
		},
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("launch by slug: %d %s", rec.Code, rec.Body)
	}
	v := decode[SessionView](t, rec)
	_, id, _ := strings.Cut(h.provider.ScriptsURL(v.ID), internalScriptURL)
	got := httptest.NewRecorder()
	h.internal.ServeHTTP(got, httptest.NewRequest(http.MethodGet, internalScriptURL+id, nil))
	var bundle contract.LaunchScripts
	if err := json.Unmarshal(got.Body.Bytes(), &bundle); err != nil {
		t.Fatal(err)
	}
	if len(bundle.Frida) != 0 || len(bundle.Automation) != 2 || bundle.Automation[0].Name != "Auto Login" || bundle.Automation[0].Params["BTN"] != "Sign in" {
		t.Fatalf("automation bundle = %+v", bundle)
	}

	updated := decode[Script](t, h.do(http.MethodPut, scriptsPath+"/auto-login", "bob", "", map[string]any{
		"scope": "personal", "kind": "automation", "name": "Renamed Auto Login",
		"apps": []string{"com.example.helloworld", "com.example.two"}, "source": auto.Source, "params": auto.Params,
	}))
	if updated.Slug != "auto-login" || len(updated.Apps) != 2 {
		t.Fatalf("update preserving slug failed: %+v", updated)
	}
	if rec := h.do(http.MethodDelete, scriptsPath+"/auto-login", "bob", "", nil); rec.Code != http.StatusNoContent {
		t.Fatalf("delete by slug: %d", rec.Code)
	}
}
