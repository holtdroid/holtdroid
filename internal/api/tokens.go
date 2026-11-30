package api

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/holtdroid/holtdroid/internal/audit"
	"github.com/holtdroid/holtdroid/internal/auth"
	"github.com/holtdroid/holtdroid/internal/users"
)

const tokensPath = "/api/v1/account/tokens"

// tokenIdentity resolves access tokens (users mode) and connect clients'
// access tokens; in the users mode both take the user's current role.
func (s *Server) tokenIdentity(ctx context.Context, token string) (auth.Identity, error) {
	if strings.HasPrefix(token, auth.TokenPrefix) {
		if s.users == nil {
			return auth.Identity{}, auth.ErrUnauthenticated
		}
		return s.users.Authenticate(ctx, token)
	}
	id, err := s.bearerIdentity(token)
	if err != nil || s.users == nil {
		return id, err
	}
	return s.users.Lookup(ctx, id.User)
}

// tokenScopes keeps access tokens to what their scopes allow. Account
// settings, enrollment codes and the browser ADB socket are never reachable
// with one, so a leaked token can't mint itself a successor or a shell.
func tokenScopes(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, _ := auth.FromContext(r.Context())
		if id.Scopes != nil && !tokenAllows(id.Scopes, r.URL.Path) {
			http.Error(w, "this access token can't be used here", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func tokenAllows(scopes []string, path string) bool {
	switch {
	case path == "/api/v1/account", strings.HasPrefix(path, "/api/v1/account/"), strings.HasPrefix(path, "/api/v1/connect/"):
		return false
	case strings.HasPrefix(path, "/s/"):
		parts := strings.Split(strings.Trim(path, "/"), "/")
		return slices.Contains(scopes, auth.ScopeAPI) && (len(parts) < 4 || parts[3] != "adb")
	case strings.HasPrefix(path, "/wd/"):
		return slices.Contains(scopes, auth.ScopeWebDriver)
	default:
		return slices.Contains(scopes, auth.ScopeAPI)
	}
}

type AccessTokens struct {
	Items []users.AccessToken `json:"items"`
}

type AccessTokenCreated struct {
	Token  users.AccessToken `json:"token"`
	Secret string            `json:"secret" doc:"the token itself, shown only in this response"`
}

func (s *Server) registerTokens(api huma.API) {
	tags := []string{"users"}

	huma.Register(api, huma.Operation{
		OperationID: "listAccessTokens", Method: http.MethodGet, Path: tokensPath, Tags: tags,
		Description: "The caller's access tokens in the users mode, newest first. Not reachable with an access token.",
	}, func(ctx context.Context, _ *struct{}) (*out[AccessTokens], error) {
		if err := s.usersOn(); err != nil {
			return nil, err
		}
		who, _ := auth.FromContext(ctx)
		items, err := s.users.Tokens(ctx, who.User)
		if err != nil {
			return nil, usersError(err)
		}
		return &out[AccessTokens]{AccessTokens{Items: items}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "createAccessToken", Method: http.MethodPost, Path: tokensPath, Tags: tags, DefaultStatus: http.StatusCreated,
		Description: "Issues an access token for clients without a browser (WebDriver, CI). It acts as the caller within its scopes: " +
			"`api` for the portal API and the session proxy, `webdriver` for `/wd/`. 422 past 50 tokens.",
	}, func(ctx context.Context, in *struct {
		Body struct {
			Name          string   `json:"name" minLength:"1" maxLength:"100"`
			Scopes        []string `json:"scopes" minItems:"1" enum:"api,webdriver"`
			ExpiresInDays int      `json:"expiresInDays" enum:"0,30,90,365" doc:"0 never expires"`
		}
	},
	) (*out[AccessTokenCreated], error) {
		if err := s.usersOn(); err != nil {
			return nil, err
		}
		who, _ := auth.FromContext(ctx)
		tok, secret, err := s.users.CreateToken(ctx, who.User, in.Body.Name, in.Body.Scopes, time.Duration(in.Body.ExpiresInDays)*24*time.Hour)
		if err != nil {
			return nil, usersError(err)
		}
		s.emit(ctx, audit.Event{Action: audit.TokenCreate, Details: tokenDetails(tok)})
		return &out[AccessTokenCreated]{AccessTokenCreated{Token: tok, Secret: secret}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "revokeAccessToken", Method: http.MethodDelete, Path: tokensPath + "/{id}", Tags: tags, DefaultStatus: http.StatusNoContent,
		Description: "Revokes one of the caller's access tokens; it stops working at once.",
	}, func(ctx context.Context, in *struct {
		ID string `path:"id"`
	},
	) (*struct{}, error) {
		if err := s.usersOn(); err != nil {
			return nil, err
		}
		who, _ := auth.FromContext(ctx)
		tok, err := s.users.DeleteToken(ctx, who.User, in.ID)
		if err != nil {
			return nil, usersError(err)
		}
		s.emit(ctx, audit.Event{Action: audit.TokenRevoke, Details: tokenDetails(tok)})
		return nil, nil
	})
}

func tokenDetails(t users.AccessToken) map[string]string {
	d := map[string]string{"token": t.ID, "name": t.Name, "scopes": strings.Join(t.Scopes, ",")}
	if t.ExpiresAt != nil {
		d["expires"] = t.ExpiresAt.UTC().Format(time.RFC3339)
	}
	return d
}
