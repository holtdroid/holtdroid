package users

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/holtdroid/holtdroid/internal/auth"
	"github.com/holtdroid/holtdroid/internal/db"
)

var (
	ErrLinked       = errors.New("this account is already connected to another user")
	ErrProviderUsed = errors.New("another account of this provider is already connected; disconnect it first")
	ErrLastIdentity = errors.New("the last sign-in method can't be disconnected; connect another one first")
)

// ConnectedAccount is an account at an identity provider that signs a user in.
type ConnectedAccount struct {
	Provider   string    `json:"provider" doc:"id from auth.users.providers, or oidc for auth.oidc"`
	Label      string    `json:"label" doc:"the account's name or email at the provider"`
	CreatedAt  time.Time `json:"createdAt"`
	LastUsedAt time.Time `json:"lastUsedAt"`
}

func (s *Service) Identities(ctx context.Context, user string) ([]ConnectedAccount, error) {
	rows, err := s.db.ListIdentities(ctx, user)
	if err != nil {
		return nil, err
	}
	out := make([]ConnectedAccount, 0, len(rows))
	for _, r := range rows {
		out = append(out, ConnectedAccount{Provider: r.Provider, Label: r.Label, CreatedAt: r.CreatedAt, LastUsedAt: r.LastUsedAt})
	}
	return out, nil
}

// SignIn implements auth.Directory. The provider's account id finds the user;
// a new account joins the user with the same verified email, or signs up.
func (s *Service) SignIn(ctx context.Context, ext auth.External) (auth.Identity, bool, error) {
	if ext.CheckDomain {
		if _, err := s.checkEmail(ext.Email); err != nil {
			return auth.Identity{}, false, fmt.Errorf("%w: %w", auth.ErrForbidden, err)
		}
	}
	var u db.User
	created := false
	err := s.db.Tx(ctx, func(q *db.Queries) error {
		found, err := q.GetIdentity(ctx, db.GetIdentityParams{Provider: ext.Provider, Subject: ext.Subject})
		switch {
		case err == nil:
			if u, err = q.GetUser(ctx, found.UserID); err != nil {
				return err
			}
		case !errors.Is(err, sql.ErrNoRows):
			return err
		default:
			if u, created, err = s.userFor(ctx, q, ext); err != nil {
				return err
			}
			if err := s.addIdentity(ctx, q, u.ID, ext); err != nil {
				return err
			}
		}
		if u.Role != RoleAdmin && ext.Email != "" && slices.Contains(s.cfg.Admins, strings.ToLower(ext.Email)) {
			u.Role = RoleAdmin
			if err := q.SetUserRole(ctx, db.SetUserRoleParams{Role: u.Role, ID: u.ID}); err != nil {
				return err
			}
		}
		return q.UseIdentity(ctx, db.UseIdentityParams{Label: ext.Label, LastUsedAt: s.now(), Provider: ext.Provider, Subject: ext.Subject})
	})
	if err != nil {
		return auth.Identity{}, false, err
	}
	return identity(u), created, nil
}

func (s *Service) userFor(ctx context.Context, q *db.Queries, ext auth.External) (db.User, bool, error) {
	if ext.Email != "" {
		u, err := q.GetUserByEmail(ctx, strings.ToLower(ext.Email))
		if err == nil {
			return u, false, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return db.User{}, false, err
		}
	}
	role := s.cfg.OIDCRole
	if ext.Admin {
		role = RoleAdmin
	}
	id := newUserID()
	name := []rune(strings.TrimSpace(cmpOr(ext.Name, ext.Label, ext.Email, id)))
	u := db.User{
		ID: id, Handle: randomBytes(32), Email: strings.ToLower(cmpOr(ext.Email, id)),
		Name: string(name[:min(len(name), 100)]), Role: role, CreatedAt: s.now(), Kind: KindPerson,
	}
	err := q.CreateUser(ctx, db.CreateUserParams{ID: u.ID, Handle: u.Handle, Email: u.Email, Name: u.Name, Role: u.Role, CreatedAt: u.CreatedAt, Kind: u.Kind})
	return u, true, err
}

func (s *Service) addIdentity(ctx context.Context, q *db.Queries, user string, ext auth.External) error {
	mine, err := q.ListIdentities(ctx, user)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(mine, func(i db.UserIdentity) bool { return i.Provider == ext.Provider }) {
		return fmt.Errorf("%w: %w", auth.ErrForbidden, ErrProviderUsed)
	}
	now := s.now()
	return q.AddIdentity(ctx, db.AddIdentityParams{
		Provider: ext.Provider, Subject: ext.Subject, UserID: user, Label: ext.Label, CreatedAt: now, LastUsedAt: now,
	})
}

// Link implements auth.Directory: it connects one more provider account to a
// signed-in user.
func (s *Service) Link(ctx context.Context, user string, ext auth.External) error {
	return s.db.Tx(ctx, func(q *db.Queries) error {
		if _, err := q.GetUser(ctx, user); err != nil {
			return notFound(err)
		}
		found, err := q.GetIdentity(ctx, db.GetIdentityParams{Provider: ext.Provider, Subject: ext.Subject})
		switch {
		case errors.Is(err, sql.ErrNoRows):
			return s.addIdentity(ctx, q, user, ext)
		case err != nil:
			return err
		case found.UserID != user:
			return fmt.Errorf("%w: %w", auth.ErrForbidden, ErrLinked)
		}
		return q.UseIdentity(ctx, db.UseIdentityParams{Label: ext.Label, LastUsedAt: s.now(), Provider: ext.Provider, Subject: ext.Subject})
	})
}

func (s *Service) Unlink(ctx context.Context, user, provider string) error {
	return s.db.Tx(ctx, func(q *db.Queries) error {
		mine, err := q.ListIdentities(ctx, user)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(mine, func(i db.UserIdentity) bool { return i.Provider == provider }) {
			return ErrNotFound
		}
		if len(mine) == 1 {
			return ErrLastIdentity
		}
		_, err = q.DeleteIdentity(ctx, db.DeleteIdentityParams{UserID: user, Provider: provider})
		return err
	})
}

// LookupUnattended is Lookup for credentials that outlive a browser session:
// access tokens and connected computers. They pause when the person has not
// signed in through a provider within auth.users.signInEvery.
func (s *Service) LookupUnattended(ctx context.Context, id string) (auth.Identity, error) {
	who, err := s.Lookup(ctx, id)
	if err != nil || s.cfg.SignInEvery <= 0 {
		return who, err
	}
	mine, err := s.db.ListIdentities(ctx, id)
	if err != nil {
		return auth.Identity{}, err
	}
	recent := func(i db.UserIdentity) bool { return s.now().Sub(i.LastUsedAt) <= s.cfg.SignInEvery }
	if len(mine) > 0 && !slices.ContainsFunc(mine, recent) {
		return auth.Identity{}, auth.ErrUnauthenticated
	}
	return who, nil
}
