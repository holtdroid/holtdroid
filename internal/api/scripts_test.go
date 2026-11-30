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
	var bundle []contract.UserScript
	if err := json.Unmarshal(got.Body.Bytes(), &bundle); err != nil {
		t.Fatal(err)
	}
	want := []contract.UserScript{
		{Name: "Game URL", Source: source, Params: map[string]any{"MY_URL": "https://test.example/page", "RETRIES": float64(3), "VERBOSE": true}},
		{Name: "Log", Source: "console.log(1)", Params: map[string]any{}},
		{Name: "inline-3", Source: "console.log(params.N)", Params: map[string]any{"N": float64(7)}},
	}
	wantJSON, _ := json.Marshal(want)
	gotJSON, _ := json.Marshal(bundle)
	if string(gotJSON) != string(wantJSON) {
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
