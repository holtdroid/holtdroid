package api

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/holtdroid/holtdroid/audit"
	"github.com/holtdroid/holtdroid/internal/auth"
	"github.com/holtdroid/holtdroid/internal/users"
)

type UserView struct {
	users.User
	Effective EffectiveLimits `json:"effective" doc:"the limits that apply, after role and server defaults"`
}

type EffectiveLimits struct {
	MaxSessions     int   `json:"maxSessions" doc:"0 for no limit"`
	MaxSessionTTL   int64 `json:"maxSessionTTL" doc:"seconds"`
	RecordingsQuota int64 `json:"recordingsQuota" doc:"bytes, 0 for no limit"`
	AppDataMaxSize  int64 `json:"appDataMaxSize" doc:"bytes, 0 for no limit"`
	ReferencesQuota int64 `json:"referencesQuota" doc:"bytes of pixel perfect references, 0 for no limit"`
	MediaQuota      int64 `json:"mediaQuota" doc:"bytes of the media library, 0 for no limit"`
}

func effective(l limits) EffectiveLimits {
	return EffectiveLimits{l.MaxSessions, int64(l.MaxSessionTTL / time.Second), l.RecordingsQuota, l.AppDataMaxSize, l.ReferencesQuota, l.MediaQuota}
}

type Account struct {
	User      UserView                 `json:"user"`
	Connected []users.ConnectedAccount `json:"connected" doc:"accounts at identity providers that sign the user in"`
}

type UserList struct {
	Items          []UserView                 `json:"items"`
	Defaults       map[string]EffectiveLimits `json:"defaults" doc:"limits per role before a user's own overrides"`
	AllowedDomains []string                   `json:"allowedDomains"`
}

type UserDetail struct {
	UserView
	Connected []users.ConnectedAccount `json:"connected" doc:"accounts at identity providers that sign the user in"`
	Sessions  int                      `json:"sessions" doc:"devices the user runs now"`
}

type UserPath struct {
	ID string `path:"id" maxLength:"64"`
}

type IdentityPath struct {
	Provider string `path:"provider" maxLength:"32"`
}

func usersError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, users.ErrNotFound):
		return huma.Error404NotFound(err.Error())
	case errors.Is(err, users.ErrEmailTaken), errors.Is(err, users.ErrLastAdmin), errors.Is(err, users.ErrLastIdentity):
		return huma.Error409Conflict(err.Error())
	case errors.Is(err, users.ErrInvalid):
		return huma.Error422UnprocessableEntity(err.Error())
	case errors.Is(err, auth.ErrUnauthenticated):
		return huma.Error401Unauthorized(err.Error())
	}
	return huma.Error500InternalServerError("something went wrong")
}

func (s *Server) usersOn() error {
	if s.users == nil {
		return huma.Error404NotFound("the users auth mode is not enabled")
	}
	return nil
}

func (s *Server) usersAdmin(ctx context.Context) error {
	if err := s.usersOn(); err != nil {
		return err
	}
	if who, _ := auth.FromContext(ctx); !who.Admin {
		return huma.Error403Forbidden("only admins can manage users")
	}
	return nil
}

func (s *Server) userView(ctx context.Context, u users.User) UserView {
	return UserView{User: u, Effective: effective(s.limits(ctx, u.ID))}
}

func (s *Server) registerUsers(api huma.API) {
	s.registerAccount(api)
	s.registerUserAdmin(api)
	s.registerUserTokens(api)
}

func (s *Server) registerAccount(api huma.API) {
	tags := []string{"account"}

	account := func(ctx context.Context) (*out[Account], error) {
		who, _ := auth.FromContext(ctx)
		u, err := s.users.Get(ctx, who.User)
		if err != nil {
			return nil, usersError(err)
		}
		connected, err := s.users.Identities(ctx, who.User)
		if err != nil {
			return nil, usersError(err)
		}
		return &out[Account]{Account{User: s.userView(ctx, u), Connected: connected}}, nil
	}

	huma.Register(api, huma.Operation{
		OperationID: "getAccount", Method: http.MethodGet, Path: "/api/v1/account", Tags: tags,
		Description: "The caller's own account in the users mode: profile, limits and connected accounts.",
	}, func(ctx context.Context, _ *struct{}) (*out[Account], error) {
		if err := s.usersOn(); err != nil {
			return nil, err
		}
		return account(ctx)
	})

	huma.Register(api, huma.Operation{
		OperationID: "updateAccount", Method: http.MethodPatch, Path: "/api/v1/account", Tags: tags,
	}, func(ctx context.Context, in *struct {
		Body struct {
			Name string `json:"name" maxLength:"100"`
		}
	},
	) (*out[Account], error) {
		if err := s.usersOn(); err != nil {
			return nil, err
		}
		who, _ := auth.FromContext(ctx)
		if err := s.users.Rename(ctx, who.User, in.Body.Name); err != nil {
			return nil, usersError(err)
		}
		return account(ctx)
	})

	huma.Register(api, huma.Operation{
		OperationID: "disconnectAccount", Method: http.MethodDelete, Path: "/api/v1/account/identities/{provider}", Tags: tags,
		Description: "Disconnect one of the caller's accounts at an identity provider; the last one stays.",
	}, func(ctx context.Context, in *IdentityPath) (*out[Account], error) {
		if err := s.usersOn(); err != nil {
			return nil, err
		}
		who, _ := auth.FromContext(ctx)
		err := s.users.Unlink(ctx, who.User, in.Provider)
		s.emitResult(ctx, audit.Event{Action: audit.IdentityDisconnect, Details: map[string]string{"user": who.User, "provider": in.Provider}}, err)
		if err != nil {
			return nil, usersError(err)
		}
		return account(ctx)
	})
}

func (s *Server) roleDefaults() map[string]EffectiveLimits {
	out := map[string]EffectiveLimits{}
	for _, role := range []string{users.RoleAdmin, users.RoleUser} {
		out[role] = effective(s.roleLimits(s.cfg.Auth.Users.Limits[role]))
	}
	return out
}

func (s *Server) registerUserAdmin(api huma.API) {
	tags := []string{"admin"}

	huma.Register(api, huma.Operation{
		OperationID: "listUsers", Method: http.MethodGet, Path: "/api/v1/admin/users", Tags: tags,
		Description: "Everyone in the users mode's directory, people waiting for approval first. Admins only.",
	}, func(ctx context.Context, _ *struct{}) (*out[UserList], error) {
		if err := s.usersAdmin(ctx); err != nil {
			return nil, err
		}
		list, err := s.users.List(ctx)
		if err != nil {
			return nil, usersError(err)
		}
		l := UserList{Items: make([]UserView, 0, len(list)), Defaults: s.roleDefaults(), AllowedDomains: append([]string{}, s.cfg.Auth.Users.AllowedDomains...)}
		for _, u := range list {
			l.Items = append(l.Items, s.userView(ctx, u))
		}
		return &out[UserList]{l}, nil
	})

	detail := func(ctx context.Context, id string) (*out[UserDetail], error) {
		u, err := s.users.Get(ctx, id)
		if err != nil {
			return nil, usersError(err)
		}
		connected, err := s.users.Identities(ctx, id)
		if err != nil {
			return nil, usersError(err)
		}
		d := UserDetail{UserView: s.userView(ctx, u), Connected: connected}
		items, _ := s.listSessions(ctx)
		for _, v := range items {
			if v.Owner == id {
				d.Sessions++
			}
		}
		return &out[UserDetail]{d}, nil
	}

	huma.Register(api, huma.Operation{
		OperationID: "createUser", Method: http.MethodPost, Path: "/api/v1/admin/users", Tags: tags, DefaultStatus: http.StatusCreated,
		Description: "Add a person before their first sign-in, which finds them by the provider's verified email, " +
			"or a technical account (no email, admin or user) that works only through access tokens issued at `/api/v1/admin/users/{id}/tokens`.",
	}, func(ctx context.Context, in *struct {
		Body struct {
			Kind   string          `json:"kind,omitempty" enum:"person,technical" default:"person"`
			Name   string          `json:"name" maxLength:"100"`
			Email  string          `json:"email,omitempty" maxLength:"254" doc:"required for a person, ignored for a technical account"`
			Role   string          `json:"role" enum:"admin,user,"`
			Limits users.Overrides `json:"limits,omitzero" doc:"own limits; null fields use the role's"`
		}
	},
	) (*out[UserDetail], error) {
		if err := s.usersAdmin(ctx); err != nil {
			return nil, err
		}
		technical := in.Body.Kind == users.KindTechnical
		var u users.User
		var err error
		if technical {
			u, err = s.users.CreateTechnical(ctx, in.Body.Name, in.Body.Role, in.Body.Limits)
		} else {
			u, err = s.users.Create(ctx, in.Body.Name, in.Body.Email, in.Body.Role, in.Body.Limits)
		}
		s.emitResult(ctx, audit.Event{Action: audit.UserCreate, Details: map[string]string{
			"user": u.ID, "email": u.Email, "role": in.Body.Role, "kind": cmp.Or(in.Body.Kind, users.KindPerson),
		}}, err)
		if err != nil {
			return nil, usersError(err)
		}
		return detail(ctx, u.ID)
	})

	huma.Register(api, huma.Operation{OperationID: "getUser", Method: http.MethodGet, Path: "/api/v1/admin/users/{id}", Tags: tags},
		func(ctx context.Context, in *UserPath) (*out[UserDetail], error) {
			if err := s.usersAdmin(ctx); err != nil {
				return nil, err
			}
			return detail(ctx, in.ID)
		})

	huma.Register(api, huma.Operation{
		OperationID: "updateUser", Method: http.MethodPut, Path: "/api/v1/admin/users/{id}", Tags: tags,
		Description: "Replace a user's name, email, role (empty: waiting for approval) and own limits (null: role default). " +
			"A technical account ignores the email and can't wait for approval.",
	}, func(ctx context.Context, in *struct {
		UserPath
		Body struct {
			Name   string          `json:"name" maxLength:"100"`
			Email  string          `json:"email,omitempty" maxLength:"254"`
			Role   string          `json:"role" enum:"admin,user,"`
			Limits users.Overrides `json:"limits"`
		}
	},
	) (*out[UserDetail], error) {
		if err := s.usersAdmin(ctx); err != nil {
			return nil, err
		}
		_, err := s.users.Update(ctx, in.ID, users.Update{Name: in.Body.Name, Email: in.Body.Email, Role: in.Body.Role, Limits: in.Body.Limits})
		s.emitResult(ctx, audit.Event{Action: audit.UserUpdate, Details: map[string]string{"user": in.ID, "role": in.Body.Role}}, err)
		if err != nil {
			return nil, usersError(err)
		}
		return detail(ctx, in.ID)
	})

	huma.Register(api, huma.Operation{
		OperationID: "deleteUser", Method: http.MethodDelete, Path: "/api/v1/admin/users/{id}", Tags: tags, DefaultStatus: http.StatusNoContent,
		Description: "Delete a user, their connected accounts and access tokens; they are signed out on their next request. Their devices keep running until reaped.",
	}, func(ctx context.Context, in *UserPath) (*struct{}, error) {
		if err := s.usersAdmin(ctx); err != nil {
			return nil, err
		}
		err := s.users.Delete(ctx, in.ID)
		s.emitResult(ctx, audit.Event{Action: audit.UserDelete, Details: map[string]string{"user": in.ID}}, err)
		return nil, usersError(err)
	})
}
