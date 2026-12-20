package users

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/holtdroid/holtdroid/internal/auth"
	"github.com/holtdroid/holtdroid/internal/db"
)

func newService(t *testing.T, cfg auth.UsersConfig) *Service {
	t.Helper()
	d, err := db.Open(context.Background(), db.DefaultConfig(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	s, err := New(d, cfg, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSignIn(t *testing.T) {
	ctx := context.Background()
	s := newService(t, auth.UsersConfig{AllowedDomains: []string{"Example.com"}, Admins: []string{"Root@example.com"}})

	var ann string
	for _, tc := range []struct {
		name        string
		ext         auth.External
		wantErr     error
		wantNew     bool
		wantPending bool
		wantAdmin   bool
		wantAnn     bool
	}{
		{name: "no email", ext: auth.External{Provider: "oidc", Subject: "x", CheckDomain: true}, wantErr: auth.ErrForbidden},
		{name: "other domain", ext: auth.External{Provider: "oidc", Subject: "x", Email: "x@evil.test", CheckDomain: true}, wantErr: auth.ErrForbidden},
		{name: "new user waits", ext: auth.External{Provider: "slack", Subject: "U1", Email: "ann@example.com"}, wantNew: true, wantPending: true, wantAnn: true},
		{name: "same account after an email change", ext: auth.External{Provider: "slack", Subject: "U1", Email: "ann@new.test"}, wantPending: true, wantAnn: true},
		{name: "verified email joins", ext: auth.External{Provider: "gitlab", Subject: "7", Email: "ANN@example.com"}, wantPending: true, wantAnn: true},
		{name: "second account of a provider", ext: auth.External{Provider: "slack", Subject: "U2", Email: "ann@example.com"}, wantErr: ErrProviderUsed},
		{name: "no email signs up apart", ext: auth.External{Provider: "gitlab", Subject: "8", Label: "bob"}, wantNew: true, wantPending: true},
		{name: "listed admin", ext: auth.External{Provider: "slack", Subject: "U3", Email: "root@example.com"}, wantNew: true, wantAdmin: true},
		{name: "admin group", ext: auth.External{Provider: "gitlab", Subject: "9", Label: "boss", Admin: true}, wantNew: true, wantAdmin: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id, created, err := s.SignIn(ctx, tc.ext)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("err = %v, want %v", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if tc.wantAnn && ann == "" {
				ann = id.User
			}
			if created != tc.wantNew || id.Pending != tc.wantPending || id.Admin != tc.wantAdmin || (id.User == ann) != tc.wantAnn {
				t.Fatalf("identity = %+v, created %v", id, created)
			}
		})
	}
	list, err := s.List(ctx)
	if err != nil || len(list) != 4 {
		t.Fatalf("users = %+v, %v", list, err)
	}
}

func TestLink(t *testing.T) {
	ctx := context.Background()
	s := newService(t, auth.UsersConfig{})
	ann, _, err := s.SignIn(ctx, auth.External{Provider: "slack", Subject: "U1", Email: "ann@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	bob, _, err := s.SignIn(ctx, auth.External{Provider: "gitlab", Subject: "2", Label: "bob"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Unlink(ctx, ann.User, "slack"); !errors.Is(err, ErrLastIdentity) {
		t.Fatalf("last identity: %v", err)
	}
	if err := s.Link(ctx, ann.User, auth.External{Provider: "gitlab", Subject: "2"}); !errors.Is(err, ErrLinked) {
		t.Fatalf("taken account: %v", err)
	}
	if err := s.Link(ctx, ann.User, auth.External{Provider: "gitlab", Subject: "1", Label: "ann"}); err != nil {
		t.Fatal(err)
	}
	if id, created, err := s.SignIn(ctx, auth.External{Provider: "gitlab", Subject: "1", Label: "ann"}); err != nil || created || id.User != ann.User {
		t.Fatalf("linked sign-in = %+v %v %v", id, created, err)
	}
	if err := s.Unlink(ctx, ann.User, "slack"); err != nil {
		t.Fatal(err)
	}
	if mine, err := s.Identities(ctx, ann.User); err != nil || len(mine) != 1 || mine[0].Label != "ann" {
		t.Fatalf("identities = %+v %v", mine, err)
	}
	if err := s.Unlink(ctx, bob.User, "slack"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown provider: %v", err)
	}
}

func TestUnattendedAccessPauses(t *testing.T) {
	ctx := context.Background()
	s := newService(t, auth.UsersConfig{OIDCRole: RoleUser, SignInEvery: 24 * time.Hour})
	ext := auth.External{Provider: "slack", Subject: "U1", Email: "ann@example.com"}
	ann, _, err := s.SignIn(ctx, ext)
	if err != nil {
		t.Fatal(err)
	}
	_, secret, err := s.CreateToken(ctx, ann.User, "agent", []string{auth.ScopeMCP}, 0)
	if err != nil {
		t.Fatal(err)
	}
	ci, err := s.CreateTechnical(ctx, "CI", RoleUser, Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	start := s.now()
	s.now = func() time.Time { return start.Add(25 * time.Hour) }
	if _, err := s.Authenticate(ctx, secret); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("stale person: %v", err)
	}
	if _, err := s.LookupUnattended(ctx, ci.ID); err != nil {
		t.Fatalf("technical account: %v", err)
	}
	if _, _, err := s.SignIn(ctx, ext); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Authenticate(ctx, secret); err != nil {
		t.Fatalf("after signing in again: %v", err)
	}
}

func TestCreateBot(t *testing.T) {
	ctx := context.Background()
	s := newService(t, auth.UsersConfig{AllowedDomains: []string{"example.com"}})
	zero := int64(0)
	u, err := s.Create(ctx, "Claude", "Claude@example.com", RoleUser, Overrides{MaxSessions: &zero})
	if err != nil {
		t.Fatal(err)
	}
	if u.Email != "claude@example.com" || u.Identities != 0 || u.Limits.MaxSessions == nil || *u.Limits.MaxSessions != 0 {
		t.Fatalf("user = %+v", u)
	}
	if _, err := s.Create(ctx, "Again", "claude@example.com", RoleUser, Overrides{}); !errors.Is(err, ErrEmailTaken) {
		t.Fatalf("duplicate: %v", err)
	}
	if _, err := s.Create(ctx, "Bot", "bot@other.org", RoleUser, Overrides{}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("outside allowedDomains: %v", err)
	}
	id, err := s.IdentityFor(ctx, "CLAUDE@example.com")
	if err != nil || id.User != u.ID || id.Admin || id.Pending {
		t.Fatalf("identity = %+v, %v", id, err)
	}
}
