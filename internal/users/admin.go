package users

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/holtdroid/holtdroid/internal/auth"
	"github.com/holtdroid/holtdroid/internal/db"
)

func (s *Service) List(ctx context.Context) ([]User, error) {
	rows, err := s.db.ListUsers(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]User, 0, len(rows))
	for _, r := range rows {
		out = append(out, fromRow(db.User{
			ID: r.ID, Handle: r.Handle, Email: r.Email, Name: r.Name, Role: r.Role, CreatedAt: r.CreatedAt, LastSeenAt: r.LastSeenAt,
			MaxSessions: r.MaxSessions, MaxSessionTtl: r.MaxSessionTtl, RecordingsQuota: r.RecordingsQuota, AppDataQuota: r.AppDataQuota, ReferencesQuota: r.ReferencesQuota,
			MediaQuota: r.MediaQuota, Kind: r.Kind,
		}, r.Identities))
	}
	return out, nil
}

// Create adds a user before their first sign-in: a person whose provider
// account joins it by verified email, or a bot that uses a session minted by
// the holtdroid users session command.
func (s *Service) Create(ctx context.Context, name, email, role string, limits Overrides) (User, error) {
	name, err := cleanName(name)
	if err != nil {
		return User{}, err
	}
	if email, err = s.checkEmail(email); err != nil {
		return User{}, err
	}
	if !ValidRole(role) {
		return User{}, fmt.Errorf("%w: unknown role %q", ErrInvalid, role)
	}
	id := newUserID()
	err = s.db.Tx(ctx, func(q *db.Queries) error {
		if _, err := q.GetUserByEmail(ctx, email); err == nil {
			return ErrEmailTaken
		}
		return s.insert(ctx, q, id, email, name, role, KindPerson, limits)
	})
	if err != nil {
		return User{}, err
	}
	return s.Get(ctx, id)
}

// CreateTechnical adds a technical account: no email, no
// sign-in, only access tokens an admin issues for it.
func (s *Service) CreateTechnical(ctx context.Context, name, role string, limits Overrides) (User, error) {
	name, err := cleanName(name)
	if err != nil {
		return User{}, err
	}
	if role != RoleAdmin && role != RoleUser {
		return User{}, fmt.Errorf("%w: a technical account is an admin or a user", ErrInvalid)
	}
	if err := checkLimits(limits); err != nil {
		return User{}, err
	}
	id := newUserID()
	if err := s.db.Tx(ctx, func(q *db.Queries) error { return s.insert(ctx, q, id, id, name, role, KindTechnical, limits) }); err != nil {
		return User{}, err
	}
	return s.Get(ctx, id)
}

func (s *Service) insert(ctx context.Context, q *db.Queries, id, email, name, role, kind string, limits Overrides) error {
	if err := q.CreateUser(ctx, db.CreateUserParams{ID: id, Handle: randomBytes(32), Email: email, Name: name, Role: role, CreatedAt: s.now(), Kind: kind}); err != nil {
		return err
	}
	return q.UpdateUser(ctx, db.UpdateUserParams{
		Email: email, Name: name, Role: role, MaxSessions: limits.MaxSessions, MaxSessionTtl: limits.MaxSessionTTL,
		RecordingsQuota: limits.RecordingsQuota, AppDataQuota: limits.AppDataMaxSize, ReferencesQuota: limits.ReferencesQuota, MediaQuota: limits.MediaQuota, ID: id,
	})
}

func checkLimits(l Overrides) error {
	for _, v := range []*int64{l.MaxSessions, l.MaxSessionTTL, l.RecordingsQuota, l.AppDataMaxSize, l.ReferencesQuota, l.MediaQuota} {
		if v != nil && *v < 0 {
			return fmt.Errorf("%w: limits can't be negative", ErrInvalid)
		}
	}
	return nil
}

// IdentityFor is the signed-in identity of the user with email.
func (s *Service) IdentityFor(ctx context.Context, email string) (auth.Identity, error) {
	u, err := s.db.GetUserByEmail(ctx, strings.ToLower(strings.TrimSpace(email)))
	if err != nil || u.Kind == KindTechnical {
		return auth.Identity{}, fmt.Errorf("%w: no user with email %q", ErrNotFound, email)
	}
	return identity(u), nil
}

func (s *Service) Get(ctx context.Context, id string) (User, error) {
	u, err := s.db.GetUser(ctx, id)
	if err != nil {
		return User{}, notFound(err)
	}
	n, err := s.db.CountIdentities(ctx, id)
	if err != nil {
		return User{}, err
	}
	return fromRow(u, n), nil
}

type Update struct {
	Name   string
	Email  string
	Role   string
	Limits Overrides
}

// Update replaces a user's profile; a technical account keeps its empty
// email and can't wait for approval.
func (s *Service) Update(ctx context.Context, id string, in Update) (User, error) {
	name, err := cleanName(in.Name)
	if err != nil {
		return User{}, err
	}
	if !ValidRole(in.Role) {
		return User{}, fmt.Errorf("%w: unknown role %q", ErrInvalid, in.Role)
	}
	if err := checkLimits(in.Limits); err != nil {
		return User{}, err
	}
	err = s.db.Tx(ctx, func(q *db.Queries) error {
		u, err := q.GetUser(ctx, id)
		if err != nil {
			return notFound(err)
		}
		email := u.Email
		if u.Kind == KindTechnical {
			if in.Role == RolePending {
				return fmt.Errorf("%w: a technical account is an admin or a user", ErrInvalid)
			}
		} else {
			if in.Email != emailOf(u) {
				if email, err = s.checkEmail(in.Email); err != nil {
					return err
				}
			}
			if u.Role == RoleAdmin && in.Role != RoleAdmin {
				if err := lastAdmin(ctx, q); err != nil {
					return err
				}
			}
			if other, err := q.GetUserByEmail(ctx, email); err == nil && other.ID != id {
				return ErrEmailTaken
			}
		}
		return q.UpdateUser(ctx, db.UpdateUserParams{
			Email: email, Name: name, Role: in.Role, MaxSessions: in.Limits.MaxSessions, MaxSessionTtl: in.Limits.MaxSessionTTL,
			RecordingsQuota: in.Limits.RecordingsQuota, AppDataQuota: in.Limits.AppDataMaxSize,
			ReferencesQuota: in.Limits.ReferencesQuota, MediaQuota: in.Limits.MediaQuota, ID: id,
		})
	})
	if err != nil {
		return User{}, err
	}
	return s.Get(ctx, id)
}

func (s *Service) Delete(ctx context.Context, id string) error {
	return s.db.Tx(ctx, func(q *db.Queries) error {
		u, err := q.GetUser(ctx, id)
		if err != nil {
			return notFound(err)
		}
		if u.Role == RoleAdmin && u.Kind == KindPerson {
			if err := lastAdmin(ctx, q); err != nil {
				return err
			}
		}
		_, err = q.DeleteUser(ctx, id)
		return err
	})
}

func lastAdmin(ctx context.Context, q *db.Queries) error {
	n, err := q.CountAdmins(ctx)
	if err != nil {
		return err
	}
	if n <= 1 {
		return ErrLastAdmin
	}
	return nil
}

// IsUserError tells validation and state errors, safe to show, from
// internal ones.
func IsUserError(err error) bool {
	for _, e := range []error{ErrInvalid, ErrEmailTaken, ErrLastIdentity, ErrLastAdmin, ErrNotFound} {
		if errors.Is(err, e) {
			return true
		}
	}
	return false
}
