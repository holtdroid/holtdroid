// Package users is the directory of the users auth mode: people, their
// connected provider accounts, roles and limits, kept in the api's
// database.
package users

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base32"
	"errors"
	"fmt"
	"log/slog"
	"net/mail"
	"slices"
	"strings"
	"time"

	"github.com/holtdroid/holtdroid/internal/auth"
	"github.com/holtdroid/holtdroid/internal/db"
)

const (
	RoleAdmin   = "admin"
	RoleUser    = "user"
	RolePending = ""

	KindPerson    = "person"
	KindTechnical = "technical"
)

var (
	ErrNotFound   = errors.New("not found")
	ErrInvalid    = errors.New("invalid")
	ErrEmailTaken = errors.New("a user with this email already exists")
	ErrLastAdmin  = errors.New("the last admin can't be removed or demoted")
	ErrTechnical  = fmt.Errorf("%w: technical accounts never sign in; they use access tokens", ErrInvalid)
)

type Service struct {
	db  *db.DB
	cfg auth.UsersConfig
	now func() time.Time
	log *slog.Logger
}

func New(d *db.DB, cfg auth.UsersConfig, now func() time.Time) (*Service, error) {
	if !ValidRole(cfg.OIDCRole) {
		return nil, fmt.Errorf("auth.users.oidcRole: unknown role %q", cfg.OIDCRole)
	}
	for role := range cfg.Limits {
		if role != RoleAdmin && role != RoleUser {
			return nil, fmt.Errorf("auth.users.limits: unknown role %q", role)
		}
	}
	for i, d := range cfg.AllowedDomains {
		cfg.AllowedDomains[i] = strings.ToLower(strings.TrimSpace(d))
	}
	for i, email := range cfg.Admins {
		cfg.Admins[i] = strings.ToLower(strings.TrimSpace(email))
	}
	return &Service{db: d, cfg: cfg, now: now, log: slog.Default().With("component", "users")}, nil
}

func ValidRole(role string) bool {
	return role == RoleAdmin || role == RoleUser || role == RolePending
}

type User struct {
	ID         string     `json:"id"`
	Kind       string     `json:"kind" enum:"person,technical" doc:"technical accounts have no email, never sign in and work only through access tokens an admin issues"`
	Email      string     `json:"email" doc:"empty for technical accounts and when the provider shares no verified email"`
	Name       string     `json:"name"`
	Role       string     `json:"role" enum:"admin,user," doc:"empty while waiting for approval"`
	CreatedAt  time.Time  `json:"createdAt"`
	LastSeenAt *time.Time `json:"lastSeenAt,omitempty"`
	Identities int64      `json:"identities" doc:"connected accounts at identity providers"`
	Limits     Overrides  `json:"limits"`
}

// Overrides are a user's own limits; nil uses the role's or the server's.
type Overrides struct {
	MaxSessions     *int64 `json:"maxSessions,omitempty" doc:"0 for no limit"`
	MaxSessionTTL   *int64 `json:"maxSessionTTL,omitempty" doc:"seconds"`
	RecordingsQuota *int64 `json:"recordingsQuota,omitempty" doc:"bytes, 0 for no limit"`
	AppDataMaxSize  *int64 `json:"appDataMaxSize,omitempty" doc:"bytes"`
	ReferencesQuota *int64 `json:"referencesQuota,omitempty" doc:"bytes of pixel perfect references, 0 for no limit"`
	MediaQuota      *int64 `json:"mediaQuota,omitempty" doc:"bytes of the media library, 0 for no limit"`
}

func fromRow(u db.User, identities int64) User {
	return User{
		ID: u.ID, Kind: u.Kind, Email: emailOf(u), Name: u.Name, Role: u.Role, CreatedAt: u.CreatedAt, LastSeenAt: u.LastSeenAt, Identities: identities,
		Limits: Overrides{
			MaxSessions: u.MaxSessions, MaxSessionTTL: u.MaxSessionTtl, RecordingsQuota: u.RecordingsQuota, AppDataMaxSize: u.AppDataQuota,
			ReferencesQuota: u.ReferencesQuota, MediaQuota: u.MediaQuota,
		},
	}
}

// emailOf is empty for accounts without one, whose email column holds their id
// to stay unique; it has no @, so no sign-in finds them by it.
func emailOf(u db.User) string {
	if !strings.Contains(u.Email, "@") {
		return ""
	}
	return u.Email
}

func identity(u db.User) auth.Identity {
	return auth.Identity{User: u.ID, Name: u.Name, Email: emailOf(u), Groups: []string{}, Admin: u.Role == RoleAdmin, Pending: u.Role == RolePending}
}

const touchEvery = 5 * time.Minute

// Lookup implements auth.Directory.
func (s *Service) Lookup(ctx context.Context, id string) (auth.Identity, error) {
	u, err := s.db.GetUser(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return auth.Identity{}, auth.ErrUnauthenticated
	}
	if err != nil {
		return auth.Identity{}, err
	}
	if now := s.now(); u.LastSeenAt == nil || now.Sub(*u.LastSeenAt) > touchEvery {
		if err := s.db.TouchUser(ctx, db.TouchUserParams{LastSeenAt: &now, ID: id}); err != nil {
			s.log.Warn("could not record last seen", "user", id, "err", err)
		}
	}
	return identity(u), nil
}

// Limits returns the limits of a user's role from auth.users.limits and the
// user's own overrides, which win even when zero.
func (s *Service) Limits(ctx context.Context, id string) (auth.Limits, Overrides, bool) {
	u, err := s.db.GetUser(ctx, id)
	if err != nil {
		return auth.Limits{}, Overrides{}, false
	}
	return s.cfg.Limits[u.Role], fromRow(u, 0).Limits, true
}

func (s *Service) Name(ctx context.Context, id string) string {
	u, err := s.db.GetUser(ctx, id)
	if err != nil {
		return ""
	}
	return u.Name
}

func (s *Service) checkEmail(raw string) (string, error) {
	addr, err := mail.ParseAddress(strings.TrimSpace(raw))
	if err != nil || addr.Name != "" || !strings.Contains(addr.Address, "@") {
		return "", fmt.Errorf("%w: enter a valid email address", ErrInvalid)
	}
	email := strings.ToLower(addr.Address)
	domain := email[strings.LastIndex(email, "@")+1:]
	if allowed := s.cfg.AllowedDomains; len(allowed) > 0 && !slices.Contains(allowed, domain) {
		return "", fmt.Errorf("%w: only addresses at %s may sign up", ErrInvalid, strings.Join(allowed, ", "))
	}
	return email, nil
}

func cleanName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 100 {
		return "", fmt.Errorf("%w: a name of 1 to 100 characters is required", ErrInvalid)
	}
	return name, nil
}

var lowerBase32 = base32.StdEncoding.WithPadding(base32.NoPadding)

func newUserID() string { return "u" + strings.ToLower(lowerBase32.EncodeToString(randomBytes(8))) }

func randomBytes(n int) []byte {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return b
}

func hashToken(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

func cmpOr(vals ...string) string {
	for _, v := range vals {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}

func (s *Service) Rename(ctx context.Context, user, name string) error {
	name, err := cleanName(name)
	if err != nil {
		return err
	}
	return s.db.RenameUser(ctx, db.RenameUserParams{Name: name, ID: user})
}

func notFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}
