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

const (
	maxTokens       = 50
	tokenTouchEvery = time.Hour
)

var ErrTooManyTokens = fmt.Errorf("%w: at most %d access tokens per user; revoke one first", ErrInvalid, maxTokens)

type AccessToken struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Scopes     []string   `json:"scopes" enum:"api,webdriver,mcp"`
	CreatedAt  time.Time  `json:"createdAt"`
	ExpiresAt  *time.Time `json:"expiresAt,omitempty" doc:"absent for a token that never expires"`
	LastUsedAt *time.Time `json:"lastUsedAt,omitempty" doc:"updated at most hourly"`
}

func toAccessToken(r db.AccessToken) AccessToken {
	return AccessToken{
		ID: r.ID, Name: r.Name, Scopes: strings.Split(r.Scopes, ","), CreatedAt: r.CreatedAt, ExpiresAt: r.ExpiresAt, LastUsedAt: r.LastUsedAt,
	}
}

func cleanScopes(scopes []string) ([]string, error) {
	out := make([]string, 0, len(scopes))
	for _, s := range scopes {
		if !slices.Contains(auth.Scopes, s) {
			return nil, fmt.Errorf("%w: unknown scope %q", ErrInvalid, s)
		}
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%w: pick at least one scope", ErrInvalid)
	}
	slices.Sort(out)
	return out, nil
}

// CreateToken issues an access token for user; the secret is returned only
// here, the database keeps its hash. ttl 0 never expires.
func (s *Service) CreateToken(ctx context.Context, user, name string, scopes []string, ttl time.Duration) (AccessToken, string, error) {
	name, err := cleanName(name)
	if err != nil {
		return AccessToken{}, "", err
	}
	if scopes, err = cleanScopes(scopes); err != nil {
		return AccessToken{}, "", err
	}
	secret := auth.TokenPrefix + strings.ToLower(lowerBase32.EncodeToString(randomBytes(32)))
	now := s.now().UTC()
	row := db.AccessToken{
		ID: "t" + strings.ToLower(lowerBase32.EncodeToString(randomBytes(8))), UserID: user, TokenHash: hashToken(secret),
		Name: name, Scopes: strings.Join(scopes, ","), CreatedAt: now,
	}
	if ttl > 0 {
		exp := now.Add(ttl)
		row.ExpiresAt = &exp
	}
	err = s.db.Tx(ctx, func(q *db.Queries) error {
		n, err := q.CountAccessTokens(ctx, user)
		if err != nil {
			return err
		}
		if n >= maxTokens {
			return ErrTooManyTokens
		}
		return q.CreateAccessToken(ctx, db.CreateAccessTokenParams{
			ID: row.ID, UserID: row.UserID, TokenHash: row.TokenHash, Name: row.Name, Scopes: row.Scopes, CreatedAt: row.CreatedAt, ExpiresAt: row.ExpiresAt,
		})
	})
	if err != nil {
		return AccessToken{}, "", err
	}
	return toAccessToken(row), secret, nil
}

func (s *Service) Tokens(ctx context.Context, user string) ([]AccessToken, error) {
	rows, err := s.db.ListAccessTokens(ctx, user)
	if err != nil {
		return nil, err
	}
	out := make([]AccessToken, 0, len(rows))
	for _, r := range rows {
		out = append(out, toAccessToken(r))
	}
	return out, nil
}

// DeleteToken revokes one of user's tokens and returns it.
func (s *Service) DeleteToken(ctx context.Context, user, id string) (AccessToken, error) {
	var gone AccessToken
	err := s.db.Tx(ctx, func(q *db.Queries) error {
		rows, err := q.ListAccessTokens(ctx, user)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(rows, func(r db.AccessToken) bool { return r.ID == id })
		if i < 0 {
			return ErrNotFound
		}
		gone = toAccessToken(rows[i])
		_, err = q.DeleteAccessToken(ctx, db.DeleteAccessTokenParams{ID: id, UserID: user})
		return err
	})
	return gone, err
}

// Authenticate resolves an access token to its user's current identity with
// the token's scopes.
func (s *Service) Authenticate(ctx context.Context, secret string) (auth.Identity, error) {
	row, err := s.db.GetAccessTokenByHash(ctx, hashToken(secret))
	if errors.Is(err, sql.ErrNoRows) {
		return auth.Identity{}, auth.ErrUnauthenticated
	}
	if err != nil {
		return auth.Identity{}, err
	}
	now := s.now()
	if row.ExpiresAt != nil && !now.Before(*row.ExpiresAt) {
		return auth.Identity{}, auth.ErrUnauthenticated
	}
	id, err := s.LookupUnattended(ctx, row.UserID)
	if err != nil {
		return auth.Identity{}, err
	}
	if row.LastUsedAt == nil || now.Sub(*row.LastUsedAt) > tokenTouchEvery {
		if err := s.db.TouchAccessToken(ctx, db.TouchAccessTokenParams{LastUsedAt: &now, ID: row.ID}); err != nil {
			s.log.Warn("could not record token use", "user", row.UserID, "token", row.ID, "err", err)
		}
	}
	id.Scopes = strings.Split(row.Scopes, ",")
	return id, nil
}
