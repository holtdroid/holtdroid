package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/holtdroid/holtdroid/internal/auth"
	"github.com/holtdroid/holtdroid/internal/users"
)

const usersOrigin = "https://holtdroid.test"

type browser struct {
	h       *harness
	cookies map[string]*http.Cookie
}

func (h *harness) browser() *browser {
	return &browser{h: h, cookies: map[string]*http.Cookie{}}
}

func usersAuth(c *Config) {
	c.PublicURL = usersOrigin
	c.Auth.Mode = auth.ModeUsers
	c.Auth.Users.Providers = []auth.ProviderConfig{{ID: "slack", Type: auth.ProviderSlack, ClientID: "holtdroid", Team: "T1"}}
	c.Auth.Users.Admins = []string{"ada@example.com"}
	c.Auth.Users.OIDCRole = users.RoleUser
}

func (h *harness) signedUp(name, email string) *browser {
	h.t.Helper()
	id, _, err := h.srv.users.SignIn(context.Background(), auth.External{Provider: "slack", Subject: email, Label: name, Name: name, Email: email})
	if err != nil {
		h.t.Fatal(err)
	}
	c, err := h.srv.auth.SessionCookie(id)
	if err != nil {
		h.t.Fatal(err)
	}
	b := h.browser()
	b.cookies[c.Name] = c
	return b
}

func (b *browser) do(method, path string, body any) *httptest.ResponseRecorder {
	b.h.t.Helper()
	var raw []byte
	if body != nil {
		raw, _ = json.Marshal(body)
	}
	r := httptest.NewRequest(method, path, bytes.NewReader(raw))
	r.Header.Set("Content-Type", "application/json")
	for _, c := range b.cookies {
		r.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	b.h.handler.ServeHTTP(rec, r)
	for _, c := range rec.Result().Cookies() {
		if c.MaxAge < 0 {
			delete(b.cookies, c.Name)
		} else {
			b.cookies[c.Name] = c
		}
	}
	return rec
}

func (b *browser) expect(rec *httptest.ResponseRecorder, code int) {
	b.h.t.Helper()
	if rec.Code != code {
		b.h.t.Fatalf("got %d, want %d: %s", rec.Code, code, rec.Body.String())
	}
}

func newUsersHarness(t *testing.T) *harness { return newHarnessWith(t, 4, usersAuth) }

func TestUsersMode(t *testing.T) {
	h := newHarnessWith(t, 4, func(c *Config) {
		usersAuth(c)
		c.Auth.Users.OIDCRole = users.RolePending
	})
	anon := h.browser()
	anon.expect(anon.do(http.MethodGet, "/api/v1/sessions", nil), http.StatusUnauthorized)
	st := decode[AuthStatus](t, anon.do(http.MethodGet, "/api/v1/auth", nil))
	if st.Identity != nil || len(st.Providers) != 1 || st.Providers[0].LoginURL != "/api/v1/auth/oidc/slack/login" || st.Providers[0].Name != "Slack" {
		t.Fatalf("status = %+v", st)
	}

	admin := h.signedUp("Ada", "ada@example.com")
	admin.expect(admin.do(http.MethodGet, "/api/v1/admin/users", nil), http.StatusOK)

	bob := h.signedUp("Bob", "bob@example.org")
	bob.expect(bob.do(http.MethodGet, "/api/v1/sessions", nil), http.StatusForbidden)
	st = decode[AuthStatus](t, bob.do(http.MethodGet, "/api/v1/auth", nil))
	if st.Identity == nil || !st.Identity.Pending {
		t.Fatalf("pending status: %+v", st)
	}

	one := int64(1)
	bobID := st.Identity.User
	admin.expect(admin.do(http.MethodPut, "/api/v1/admin/users/"+bobID, map[string]any{
		"name": "Bob", "email": "bob@example.org", "role": "user", "limits": map[string]any{"maxSessions": one},
	}), http.StatusOK)
	newSession := map[string]string{"source": "local", "artifactId": encodeID("hello.apk"), "provider": "fake"}
	bob.expect(bob.do(http.MethodPost, "/api/v1/sessions", newSession), http.StatusCreated)
	bob.expect(bob.do(http.MethodPost, "/api/v1/sessions", newSession), http.StatusTooManyRequests)

	acct := decode[Account](t, bob.do(http.MethodGet, "/api/v1/account", nil))
	if len(acct.Connected) != 1 || acct.Connected[0].Provider != "slack" || acct.User.Effective.MaxSessions != 1 {
		t.Fatalf("account = %+v", acct)
	}
	bob.expect(bob.do(http.MethodDelete, "/api/v1/account/identities/slack", nil), http.StatusConflict)
	bob.expect(bob.do(http.MethodDelete, "/api/v1/account/identities/gitlab", nil), http.StatusNotFound)
	if err := h.srv.users.Link(context.Background(), bobID, auth.External{Provider: "gitlab", Subject: "1", Label: "bob"}); err != nil {
		t.Fatal(err)
	}
	if acct = decode[Account](t, bob.do(http.MethodDelete, "/api/v1/account/identities/slack", nil)); len(acct.Connected) != 1 || acct.Connected[0].Provider != "gitlab" {
		t.Fatalf("after disconnecting = %+v", acct)
	}

	admin.expect(admin.do(http.MethodPost, "/api/v1/admin/users", map[string]any{"name": "Dan", "email": "ada@example.com", "role": "user"}), http.StatusConflict)
	made := decode[UserDetail](t, admin.do(http.MethodPost, "/api/v1/admin/users", map[string]any{"name": "Dan", "email": "Dan@example.com", "role": "user"}))
	if made.Email != "dan@example.com" || len(made.Connected) != 0 {
		t.Fatalf("created = %+v", made)
	}
	dan := h.signedUp("Daniel", "dan@example.com")
	if me := decode[auth.Identity](t, dan.do(http.MethodGet, "/api/v1/me", nil)); me.User != made.ID || me.Name != "Dan" {
		t.Fatalf("dan after sign-in: %+v", me)
	}

	me := decode[auth.Identity](t, admin.do(http.MethodGet, "/api/v1/me", nil))
	admin.expect(admin.do(http.MethodPut, "/api/v1/admin/users/"+me.User, map[string]any{
		"name": "Ada", "email": "ada@example.com", "role": "user", "limits": map[string]any{},
	}), http.StatusConflict)

	launches := decode[AuditPage](t, admin.do(http.MethodGet, "/api/v1/admin/audit/events?action=session.launch&result=ok", nil))
	if len(launches.Items) != 1 || launches.Items[0].Actor != bobID || launches.Items[0].ActorName != "Bob" {
		t.Fatalf("audit launches = %+v", launches.Items)
	}
	if names := decode[AuditInfo](t, admin.do(http.MethodGet, "/api/v1/admin/audit", nil)).ActorNames; names[bobID] != "Bob" || names[me.User] != "Ada" {
		t.Fatalf("actor names = %v", names)
	}
	usage := decode[SessionStats](t, admin.do(http.MethodGet, "/api/v1/admin/stats/sessions?since=2025-12-01T00:00:00Z", nil))
	if len(usage.Items) != 1 || usage.Items[0].ActorName != "Bob" {
		t.Fatalf("stats = %+v", usage.Items)
	}

	dan.expect(dan.do(http.MethodGet, "/api/v1/admin/users", nil), http.StatusForbidden)
	admin.expect(admin.do(http.MethodDelete, "/api/v1/admin/users/"+bobID, nil), http.StatusNoContent)
	bob.expect(bob.do(http.MethodGet, "/api/v1/sessions", nil), http.StatusUnauthorized)

	h.clock.Advance(h.srv.cfg.Auth.SessionTTL * 2 / 3)
	rec := admin.do(http.MethodGet, "/api/v1/sessions", nil)
	admin.expect(rec, http.StatusOK)
	if len(rec.Result().Cookies()) != 0 {
		t.Fatal("a users mode session was extended without signing in again")
	}
}

func TestAccessTokens(t *testing.T) {
	h := newUsersHarness(t)
	ada := h.signedUp("Ada", "ada@example.com")

	ada.expect(ada.do(http.MethodPost, tokensPath, map[string]any{"name": "CI", "scopes": []string{"nope"}, "expiresInDays": 30}), http.StatusUnprocessableEntity)
	full := decode[AccessTokenCreated](t, ada.do(http.MethodPost, tokensPath, map[string]any{"name": "CI", "scopes": []string{"webdriver", "api"}, "expiresInDays": 30}))
	if !strings.HasPrefix(full.Secret, auth.TokenPrefix) || strings.Join(full.Token.Scopes, ",") != "api,webdriver" ||
		full.Token.ExpiresAt == nil || full.Token.ExpiresAt.Sub(h.clock.Now()) != 30*24*time.Hour {
		t.Fatalf("created = %+v", full)
	}
	wd := decode[AccessTokenCreated](t, ada.do(http.MethodPost, tokensPath, map[string]any{"name": "Selenium", "scopes": []string{"webdriver"}, "expiresInDays": 0}))
	if wd.Token.ExpiresAt != nil {
		t.Fatalf("never-expiring token has expiresAt %v", wd.Token.ExpiresAt)
	}

	call := func(method, path, authz string) int {
		r := httptest.NewRequest(method, path, nil)
		if authz != "" {
			r.Header.Set("Authorization", authz)
		}
		rec := httptest.NewRecorder()
		h.handler.ServeHTTP(rec, r)
		return rec.Code
	}
	basic := func(secret string) string {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.SetBasicAuth("ci", secret)
		return r.Header.Get("Authorization")
	}
	for _, c := range []struct {
		name, method, path, authz string
		want                      int
	}{
		{"bearer", http.MethodGet, "/api/v1/sessions", "Bearer " + full.Secret, http.StatusOK},
		{"basic", http.MethodGet, "/api/v1/sessions", basic(full.Secret), http.StatusOK},
		{"admin role from the directory", http.MethodGet, "/api/v1/admin/users", "Bearer " + full.Secret, http.StatusOK},
		{"basic without the prefix is not a token", http.MethodGet, "/api/v1/sessions", basic("password"), http.StatusUnauthorized},
		{"unknown token", http.MethodGet, "/api/v1/sessions", "Bearer " + auth.TokenPrefix + "nope", http.StatusUnauthorized},
		{"account is cookie only", http.MethodGet, "/api/v1/account", "Bearer " + full.Secret, http.StatusForbidden},
		{"tokens are cookie only", http.MethodPost, tokensPath, "Bearer " + full.Secret, http.StatusForbidden},
		{"enrollment codes are cookie only", http.MethodPost, "/api/v1/connect/codes", "Bearer " + full.Secret, http.StatusForbidden},
		{"no browser ADB", http.MethodGet, "/s/fake/abc/adb", "Bearer " + full.Secret, http.StatusForbidden},
		{"webdriver scope has no API", http.MethodGet, "/api/v1/sessions", "Bearer " + wd.Secret, http.StatusForbidden},
		{"webdriver scope has no session proxy", http.MethodGet, "/s/fake/abc/v1/state", "Bearer " + wd.Secret, http.StatusForbidden},
	} {
		if got := call(c.method, c.path, c.authz); got != c.want {
			t.Errorf("%s: %s %s = %d, want %d", c.name, c.method, c.path, got, c.want)
		}
	}

	list := decode[AccessTokens](t, ada.do(http.MethodGet, tokensPath, nil))
	if len(list.Items) != 2 || list.Items[0].ID != wd.Token.ID || list.Items[1].LastUsedAt == nil {
		t.Fatalf("tokens = %+v", list.Items)
	}

	h.clock.Advance(31 * 24 * time.Hour)
	if got := call(http.MethodGet, "/api/v1/sessions", "Bearer "+full.Secret); got != http.StatusUnauthorized {
		t.Fatalf("expired token: %d", got)
	}
	ada.expect(ada.do(http.MethodDelete, tokensPath+"/"+full.Token.ID, nil), http.StatusNoContent)
	ada.expect(ada.do(http.MethodDelete, tokensPath+"/"+full.Token.ID, nil), http.StatusNotFound)

	events := decode[AuditPage](t, ada.do(http.MethodGet, "/api/v1/admin/audit/events?action=token.revoke", nil))
	if len(events.Items) != 1 || events.Items[0].Details["token"] != full.Token.ID {
		t.Fatalf("revoke events = %+v", events.Items)
	}
}

func TestTechnicalAccounts(t *testing.T) {
	h := newUsersHarness(t)
	ada := h.signedUp("Ada", "ada@example.com")
	me := decode[auth.Identity](t, ada.do(http.MethodGet, "/api/v1/me", nil))

	ada.expect(ada.do(http.MethodPost, "/api/v1/admin/users", map[string]any{"kind": "technical", "name": "CI", "role": ""}), http.StatusUnprocessableEntity)
	made := decode[UserDetail](t, ada.do(http.MethodPost, "/api/v1/admin/users", map[string]any{
		"kind": "technical", "name": "GitLab CI", "email": "ignored@example.com", "role": "user", "limits": map[string]any{"maxSessions": 1},
	}))
	ci := made
	if ci.Kind != users.KindTechnical || ci.Email != "" || ci.Effective.MaxSessions != 1 {
		t.Fatalf("created = %+v", made)
	}
	list := decode[UserList](t, ada.do(http.MethodGet, "/api/v1/admin/users", nil))
	if len(list.Items) != 2 || list.Items[1].Kind != users.KindTechnical || list.Items[0].Kind != users.KindPerson {
		t.Fatalf("users = %+v", list.Items)
	}

	tokens := "/api/v1/admin/users/" + ci.ID + "/tokens"
	ada.expect(ada.do(http.MethodPost, "/api/v1/admin/users/"+me.User+"/tokens", map[string]any{"name": "x", "scopes": []string{"api"}, "expiresInDays": 0}), http.StatusUnprocessableEntity)
	ada.expect(ada.do(http.MethodPost, "/api/v1/admin/users/nobody/tokens", map[string]any{"name": "x", "scopes": []string{"api"}, "expiresInDays": 0}), http.StatusNotFound)
	tok := decode[AccessTokenCreated](t, ada.do(http.MethodPost, tokens, map[string]any{"name": "pipeline", "scopes": []string{"api", "webdriver"}, "expiresInDays": 90}))
	if got := decode[AccessTokens](t, ada.do(http.MethodGet, tokens, nil)); len(got.Items) != 1 || got.Items[0].ID != tok.Token.ID {
		t.Fatalf("tokens = %+v", got.Items)
	}
	if mine := decode[AccessTokens](t, ada.do(http.MethodGet, tokensPath, nil)); len(mine.Items) != 0 {
		t.Fatalf("admin's own tokens = %+v", mine.Items)
	}

	call := func(method, path, secret string, body any) *httptest.ResponseRecorder {
		var raw []byte
		if body != nil {
			raw, _ = json.Marshal(body)
		}
		r := httptest.NewRequest(method, path, bytes.NewReader(raw))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+secret)
		rec := httptest.NewRecorder()
		h.handler.ServeHTTP(rec, r)
		return rec
	}
	if who := decode[auth.Identity](t, call(http.MethodGet, "/api/v1/me", tok.Secret, nil)); who.User != ci.ID || who.Name != "GitLab CI" || who.Email != "" || who.Admin {
		t.Fatalf("token identity = %+v", who)
	}
	newSession := map[string]string{"source": "local", "artifactId": encodeID("hello.apk"), "provider": "fake"}
	if rec := call(http.MethodPost, "/api/v1/sessions", tok.Secret, newSession); rec.Code != http.StatusCreated {
		t.Fatalf("launch as CI: %d %s", rec.Code, rec.Body.String())
	}
	if rec := call(http.MethodPost, "/api/v1/sessions", tok.Secret, newSession); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("second launch as CI: %d", rec.Code)
	}
	if rec := call(http.MethodGet, "/api/v1/admin/users", tok.Secret, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("CI as admin: %d", rec.Code)
	}
	if d := decode[UserDetail](t, ada.do(http.MethodGet, "/api/v1/admin/users/"+ci.ID, nil)); d.Sessions != 1 {
		t.Fatalf("detail = %+v", d)
	}

	if _, err := h.srv.users.IdentityFor(context.Background(), ci.ID); err == nil {
		t.Fatal("users session for a technical account")
	}
	ada.expect(ada.do(http.MethodPut, "/api/v1/admin/users/"+ci.ID, map[string]any{"name": "CI", "role": "", "limits": map[string]any{}}), http.StatusUnprocessableEntity)
	up := decode[UserDetail](t, ada.do(http.MethodPut, "/api/v1/admin/users/"+ci.ID, map[string]any{"name": "CI", "role": "admin", "limits": map[string]any{}}))
	if up.Email != "" || up.Role != users.RoleAdmin || up.Kind != users.KindTechnical {
		t.Fatalf("updated = %+v", up)
	}
	if rec := call(http.MethodGet, "/api/v1/admin/users", tok.Secret, nil); rec.Code != http.StatusOK {
		t.Fatalf("CI promoted to admin: %d", rec.Code)
	}
	ada.expect(ada.do(http.MethodPut, "/api/v1/admin/users/"+me.User, map[string]any{
		"name": "Ada", "email": "ada@example.com", "role": "user", "limits": map[string]any{},
	}), http.StatusConflict)

	second := decode[AccessTokenCreated](t, ada.do(http.MethodPost, tokens, map[string]any{"name": "nightly", "scopes": []string{"api"}, "expiresInDays": 0}))
	ada.expect(ada.do(http.MethodDelete, tokens+"/"+second.Token.ID, nil), http.StatusNoContent)
	if rec := call(http.MethodGet, "/api/v1/sessions", second.Secret, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("revoked token: %d", rec.Code)
	}
	events := decode[AuditPage](t, ada.do(http.MethodGet, "/api/v1/admin/audit/events?action=token.create", nil))
	if len(events.Items) != 2 || events.Items[0].Actor != me.User || events.Items[0].Details["user"] != ci.ID {
		t.Fatalf("token events = %+v", events.Items)
	}

	ada.expect(ada.do(http.MethodDelete, "/api/v1/admin/users/"+ci.ID, nil), http.StatusNoContent)
	if rec := call(http.MethodGet, "/api/v1/sessions", tok.Secret, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("token after delete: %d", rec.Code)
	}
	ada.expect(ada.do(http.MethodGet, tokens, nil), http.StatusNotFound)
}
