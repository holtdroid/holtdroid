package auth

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/oauth2"

	"github.com/holtdroid/holtdroid/secrets"
)

const (
	OIDCLoginPath    = "/api/v1/auth/oidc/login"
	OIDCCallbackPath = "/api/v1/auth/oidc/callback"
	oidcPrefix       = "/api/v1/auth/oidc"
	oidcStateCookie  = "holtdroid_oidc"
	oidcStateTTL     = 10 * time.Minute

	ProviderOIDC   = "oidc"
	ProviderSlack  = "slack"
	ProviderGitLab = "gitlab"

	slackTeamClaim = "https://slack.com/team_id"
)

var providerID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

type oidcClient struct {
	id, name, kind string
	cfg            OIDCConfig
	team           string
	groups         []string
	clientSecret   string
	redirectURL    string

	mu       sync.Mutex
	provider *oidc.Provider
}

// path keeps auth.oidc at the addresses already registered with providers.
func (c *oidcClient) path(step string) string {
	if c.id == ProviderOIDC {
		return oidcPrefix + "/" + step
	}
	return oidcPrefix + "/" + c.id + "/" + step
}

func (c *oidcClient) loginPath() string { return c.path("login") }

func newOIDCClients(ctx context.Context, cfg Config, reg *secrets.Registry, publicURL string) ([]*oidcClient, error) {
	var out []*oidcClient
	if cfg.Mode == ModeOIDC || cfg.OIDC.Issuer != "" {
		c, err := newOIDCClient(ctx, ProviderConfig{ID: ProviderOIDC, Name: "SSO", Type: ProviderOIDC}, cfg.OIDC, reg, publicURL)
		if err != nil {
			return nil, fmt.Errorf("auth.oidc: %w", err)
		}
		out = append(out, c)
	}
	if cfg.Mode != ModeUsers {
		return out, nil
	}
	for _, p := range cfg.Users.Providers {
		if !providerID.MatchString(p.ID) || p.ID == "login" || p.ID == "callback" {
			return nil, fmt.Errorf("auth.users.providers: invalid id %q: use lowercase letters, digits and dashes", p.ID)
		}
		if slices.ContainsFunc(out, func(c *oidcClient) bool { return c.id == p.ID }) {
			return nil, fmt.Errorf("auth.users.providers: duplicate id %q", p.ID)
		}
		o := OIDCConfig{Issuer: strings.TrimRight(p.Issuer, "/"), ClientID: p.ClientID, ClientSecret: p.ClientSecret, Scopes: []string{oidc.ScopeOpenID, "profile", "email"}}
		switch p.Type {
		case ProviderSlack:
			if p.Team == "" {
				return nil, fmt.Errorf("auth.users.providers.%s: team is required, or every Slack user could sign in", p.ID)
			}
			o.Issuer = cmp.Or(o.Issuer, "https://slack.com")
			p.Name = cmp.Or(p.Name, "Slack")
		case ProviderGitLab:
			if len(p.Groups) == 0 {
				return nil, fmt.Errorf("auth.users.providers.%s: groups is required, or every GitLab user could sign in", p.ID)
			}
			o.Issuer = cmp.Or(o.Issuer, "https://gitlab.com")
			o.GroupsClaim = "groups"
			p.Name = cmp.Or(p.Name, "GitLab")
		case ProviderOIDC:
			o.Issuer = p.Issuer
			o.GroupsClaim = "groups"
			p.Name = cmp.Or(p.Name, "SSO")
		default:
			return nil, fmt.Errorf("auth.users.providers.%s: unknown type %q", p.ID, p.Type)
		}
		c, err := newOIDCClient(ctx, p, o, reg, publicURL)
		if err != nil {
			return nil, fmt.Errorf("auth.users.providers.%s: %w", p.ID, err)
		}
		out = append(out, c)
	}
	if len(out) == 0 {
		return nil, errors.New("the users mode needs a provider to sign in with: set auth.users.providers or auth.oidc")
	}
	return out, nil
}

func newOIDCClient(ctx context.Context, p ProviderConfig, cfg OIDCConfig, reg *secrets.Registry, publicURL string) (*oidcClient, error) {
	if cfg.Issuer == "" || cfg.ClientID == "" {
		return nil, errors.New("issuer and clientID are required")
	}
	c := &oidcClient{id: p.ID, name: p.Name, kind: p.Type, team: p.Team, groups: p.Groups, cfg: cfg, redirectURL: cfg.RedirectURL}
	if c.redirectURL == "" {
		if publicURL == "" {
			return nil, errors.New("publicURL or redirectURL is required")
		}
		c.redirectURL = strings.TrimRight(publicURL, "/") + c.path("callback")
	}
	if !cfg.ClientSecret.IsZero() {
		secret, err := reg.Resolve(ctx, cfg.ClientSecret)
		if err != nil {
			return nil, fmt.Errorf("clientSecret: %w", err)
		}
		c.clientSecret = secret
	}
	if len(c.cfg.Scopes) == 0 {
		c.cfg.Scopes = []string{oidc.ScopeOpenID, "profile", "email"}
	}
	if c.cfg.UsernameClaim == "" {
		c.cfg.UsernameClaim = "preferred_username"
	}
	if c.cfg.PictureClaim == "" {
		c.cfg.PictureClaim = "picture"
	}
	return c, nil
}

// discover is lazy so the api starts even while the identity provider is down.
func (c *oidcClient) discover(ctx context.Context) (*oidc.Provider, *oauth2.Config, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.provider == nil {
		p, err := oidc.NewProvider(ctx, c.cfg.Issuer)
		if err != nil {
			return nil, nil, fmt.Errorf("oidc discovery: %w", err)
		}
		c.provider = p
	}
	endpoint := c.provider.Endpoint()
	if c.kind == ProviderSlack {
		endpoint.AuthStyle = oauth2.AuthStyleInParams
	}
	return c.provider, &oauth2.Config{
		ClientID:     c.cfg.ClientID,
		ClientSecret: c.clientSecret,
		Endpoint:     endpoint,
		RedirectURL:  c.redirectURL,
		Scopes:       c.cfg.Scopes,
	}, nil
}

type oidcState struct {
	jwt.RegisteredClaims
	State    string `json:"state"`
	Nonce    string `json:"nonce"`
	Verifier string `json:"verifier"`
	Redirect string `json:"redirect"`
	Provider string `json:"provider"`
	Link     string `json:"link,omitempty"`
}

func randomToken() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// SafeRedirect keeps post-login redirects on this origin.
func SafeRedirect(target string) string {
	if !strings.HasPrefix(target, "/") || strings.HasPrefix(target, "//") || strings.HasPrefix(target, "/\\") {
		return "/"
	}
	return target
}

// OIDCHandler serves the login redirect and the callback.
func (a *Authenticator) OIDCHandler() http.Handler {
	mux := http.NewServeMux()
	for _, c := range a.oidc {
		mux.HandleFunc("GET "+c.path("login"), func(w http.ResponseWriter, r *http.Request) { a.oidcLogin(c, w, r) })
		mux.HandleFunc("GET "+c.path("callback"), func(w http.ResponseWriter, r *http.Request) { a.oidcCallback(c, w, r) })
	}
	return mux
}

func (a *Authenticator) oidcLogin(c *oidcClient, w http.ResponseWriter, r *http.Request) {
	link := ""
	if r.URL.Query().Get("link") != "" {
		id, _, err := a.fromCookie(r)
		if err != nil || a.cfg.Mode != ModeUsers {
			http.Error(w, "sign in first to connect another account", http.StatusUnauthorized)
			return
		}
		link = id.User
	}
	_, oauth, err := c.discover(r.Context())
	if err != nil {
		a.log.Error("oidc login failed", "provider", c.id, "err", err)
		http.Error(w, "identity provider unavailable", http.StatusBadGateway)
		return
	}
	st := oidcState{
		Issuer: issuer, ExpiresAt: jwt.NewNumericDate(a.now().Add(oidcStateTTL)),
		State:    randomToken(),
		Nonce:    randomToken(),
		Verifier: oauth2.GenerateVerifier(),
		Redirect: SafeRedirect(r.URL.Query().Get("redirect")),
		Provider: c.id,
		Link:     link,
	}
	signed, err := jwt.NewWithClaims(jwt.SigningMethodHS256, st).SignedString(a.key)
	if err != nil {
		http.Error(w, "could not start sign-in", http.StatusInternalServerError)
		return
	}
	http.SetCookie(w, a.cookie(oidcStateCookie, signed, oidcPrefix, oidcStateTTL))
	opts := []oauth2.AuthCodeOption{oidc.Nonce(st.Nonce)}
	if c.kind == ProviderSlack {
		opts = append(opts, oauth2.SetAuthURLParam("team", c.team))
	} else {
		opts = append(opts, oauth2.S256ChallengeOption(st.Verifier))
	}
	http.Redirect(w, r, oauth.AuthCodeURL(st.State, opts...), http.StatusFound)
}

func (a *Authenticator) oidcCallback(c *oidcClient, w http.ResponseWriter, r *http.Request) {
	expired := a.cookie(oidcStateCookie, "", oidcPrefix, 0)
	expired.MaxAge = -1
	http.SetCookie(w, expired)

	if e := r.URL.Query().Get("error"); e != "" {
		http.Error(w, "sign-in failed: "+e+" "+r.URL.Query().Get("error_description"), http.StatusUnauthorized)
		return
	}
	cookie, err := r.Cookie(oidcStateCookie)
	if err != nil {
		http.Error(w, "sign-in expired, please try again", http.StatusBadRequest)
		return
	}
	var st oidcState
	if _, err := jwt.ParseWithClaims(cookie.Value, &st, func(*jwt.Token) (any, error) { return a.key, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithIssuer(issuer), jwt.WithTimeFunc(a.now),
	); err != nil || st.State == "" || st.Provider != c.id || r.URL.Query().Get("state") != st.State {
		http.Error(w, "sign-in state mismatch, please try again", http.StatusBadRequest)
		return
	}

	id, ext, err := a.oidcIdentity(r.Context(), c, r.URL.Query().Get("code"), st)
	if err == nil && st.Link != "" {
		a.finishLink(w, r, st, ext)
		return
	}
	created := false
	if err == nil && a.cfg.Mode == ModeUsers {
		id, created, err = a.Directory.SignIn(r.Context(), ext)
	}
	if created && a.OnSignUp != nil {
		a.OnSignUp(r.Context(), c.id, id)
	}
	if a.OnSignIn != nil {
		a.OnSignIn(r.Context(), c.id, id, err)
	}
	if errors.Is(err, ErrForbidden) {
		http.Error(w, "your account is not allowed to use Holtdroid", http.StatusForbidden)
		return
	}
	if err != nil {
		a.log.Warn("oidc callback failed", "provider", c.id, "err", err)
		http.Error(w, "sign-in failed", http.StatusUnauthorized)
		return
	}
	session, err := a.SessionCookie(id)
	if err != nil {
		http.Error(w, "could not create session", http.StatusInternalServerError)
		return
	}
	http.SetCookie(w, session)
	http.Redirect(w, r, st.Redirect, http.StatusFound)
}

func (a *Authenticator) finishLink(w http.ResponseWriter, r *http.Request, st oidcState, ext External) {
	who, _, err := a.fromCookie(r)
	if err != nil || who.User != st.Link {
		http.Error(w, "sign in first to connect another account", http.StatusUnauthorized)
		return
	}
	err = a.Directory.Link(r.Context(), who.User, ext)
	if a.OnLink != nil {
		a.OnLink(r.Context(), ext.Provider, who.User, err)
	}
	if errors.Is(err, ErrForbidden) {
		http.Error(w, "this account, or another one of the same provider, is already connected", http.StatusConflict)
		return
	}
	if err != nil {
		a.log.Warn("connecting an account failed", "provider", ext.Provider, "err", err)
		http.Error(w, "could not connect the account", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, st.Redirect, http.StatusFound)
}

func (a *Authenticator) oidcIdentity(ctx context.Context, c *oidcClient, code string, st oidcState) (Identity, External, error) {
	provider, oauth, err := c.discover(ctx)
	if err != nil {
		return Identity{}, External{}, err
	}
	var opts []oauth2.AuthCodeOption
	if c.kind != ProviderSlack {
		opts = append(opts, oauth2.VerifierOption(st.Verifier))
	}
	token, err := oauth.Exchange(ctx, code, opts...)
	if err != nil {
		return Identity{}, External{}, fmt.Errorf("code exchange: %w", err)
	}
	rawID, ok := token.Extra("id_token").(string)
	if !ok {
		return Identity{}, External{}, errors.New("no id_token in token response")
	}
	idToken, err := provider.Verifier(&oidc.Config{ClientID: c.cfg.ClientID, Now: a.now}).Verify(ctx, rawID)
	if err != nil {
		return Identity{}, External{}, fmt.Errorf("verify id_token: %w", err)
	}
	if idToken.Nonce != st.Nonce {
		return Identity{}, External{}, errors.New("nonce mismatch")
	}

	claims := map[string]any{}
	if err := idToken.Claims(&claims); err != nil {
		return Identity{}, External{}, err
	}
	if info, err := provider.UserInfo(ctx, oauth2.StaticTokenSource(token)); err == nil {
		extra := map[string]any{}
		if info.Claims(&extra) == nil && extra["sub"] == claims["sub"] {
			for k, v := range extra {
				if _, exists := claims[k]; !exists {
					claims[k] = v
				}
			}
		}
	}

	id := Identity{
		User:    firstString(claims, c.cfg.UsernameClaim, "preferred_username", "email", "sub"),
		Name:    firstString(claims, "name"),
		Email:   firstString(claims, "email"),
		Picture: firstString(claims, c.cfg.PictureClaim, "picture"),
		Groups:  stringList(claims[c.cfg.GroupsClaim]),
	}
	if id.User == "" {
		return Identity{}, External{}, errors.New("id_token has no usable username claim")
	}
	if !c.member(claims) {
		return Identity{User: id.User}, External{}, fmt.Errorf("%w: not a member of the organization at %s", ErrForbidden, c.id)
	}
	id, err = a.authorize(id)
	ext := External{
		Provider: c.id, Subject: idToken.Subject, Name: id.Name, Admin: id.Admin, CheckDomain: c.kind == ProviderOIDC,
		Label: firstString(claims, "preferred_username", "email", "name", "sub"),
	}
	if verified, stated := claims["email_verified"].(bool); verified || (!stated && c.kind == ProviderOIDC) {
		ext.Email = id.Email
	}
	return id, ext, err
}

// member reports whether the provider places the account in the configured
// organization. Generic OIDC providers decide that themselves.
func (c *oidcClient) member(claims map[string]any) bool {
	switch c.kind {
	case ProviderSlack:
		return claims[slackTeamClaim] == c.team
	case ProviderGitLab:
		return slices.ContainsFunc(stringList(claims["groups"]), func(g string) bool {
			return slices.ContainsFunc(c.groups, func(want string) bool {
				if parent, ok := strings.CutSuffix(want, "/*"); ok {
					return strings.HasPrefix(g, parent+"/")
				}
				return g == want
			})
		})
	}
	return true
}

func firstString(claims map[string]any, keys ...string) string {
	for _, k := range keys {
		if s, ok := claims[k].(string); ok && s != "" {
			return s
		}
	}
	return ""
}

func stringList(v any) []string {
	switch t := v.(type) {
	case []any:
		out := make([]string, 0, len(t))
		for _, item := range t {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	case string:
		return strings.Fields(strings.ReplaceAll(t, ",", " "))
	default:
		return []string{}
	}
}
