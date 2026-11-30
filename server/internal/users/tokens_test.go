package users

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/machiot/machiot/server/internal/store"
)

func TestParseScopes(t *testing.T) {
	got, err := ParseScopes([]string{"devices:read", "commands:write", "devices:read"})
	if err != nil || len(got) != 2 || got[0] != ScopeDevicesRead || got[1] != ScopeCommandsWrite {
		t.Fatalf("ParseScopes = %v, %v", got, err)
	}
	for _, in := range [][]string{nil, {}, {"devices:READ"}, {"devices:read", "root"}} {
		if _, err := ParseScopes(in); !errors.Is(err, ErrInvalidScope) {
			t.Errorf("ParseScopes(%q) err = %v, want ErrInvalidScope", in, err)
		}
	}
}

// sysExec runs one statement outside RLS, for test setup only.
func sysExec(t *testing.T, s *Service, sql string, args ...any) {
	t.Helper()
	if err := store.System(context.Background(), s.pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(context.Background(), sql, args...)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func TestTokens(t *testing.T) {
	ctx := context.Background()
	s, org := testService(t)
	for email, role := range map[string]Role{"op@example.com": Operator, "other@example.com": Viewer} {
		if _, err := s.Add(ctx, org, email, pw, role); err != nil {
			t.Fatal(err)
		}
	}
	_, sess, err := s.Login(ctx, "op@example.com", pw, "")
	if err != nil {
		t.Fatal(err)
	}
	_, other, err := s.Login(ctx, "other@example.com", pw, "")
	if err != nil {
		t.Fatal(err)
	}

	read := []Scope{ScopeDevicesRead}
	for name, tc := range map[string]struct {
		name   string
		scopes []Scope
		ttl    time.Duration
		want   error
	}{
		"blank name": {"  ", read, time.Hour, ErrInvalidTokenName},
		"long name":  {strings.Repeat("x", 101), read, time.Hour, ErrInvalidTokenName},
		"no scopes":  {"ci", nil, time.Hour, ErrInvalidScope},
		"bad scope":  {"ci", []Scope{"root"}, time.Hour, ErrInvalidScope},
		"zero ttl":   {"ci", read, 0, ErrInvalidTokenTTL},
		"long ttl":   {"ci", read, MaxTokenTTL + time.Hour, ErrInvalidTokenTTL},
	} {
		if _, _, err := s.CreateToken(ctx, sess, tc.name, tc.scopes, tc.ttl); !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", name, err, tc.want)
		}
	}

	tok, secret, err := s.CreateToken(ctx, sess, " ci ", read, 24*time.Hour)
	if err != nil || tok.Name != "ci" || tok.ExpiresAt == nil || !strings.HasPrefix(secret, TokenPrefix) || len(secret) < 40 {
		t.Fatalf("CreateToken = %+v, %d-byte secret, %v", tok, len(secret), err)
	}
	got, err := s.LookupToken(ctx, secret)
	if err != nil || got.TokenID != tok.ID || got.User.Email != "op@example.com" || got.User.Role != Operator || got.SetupRequired {
		t.Fatalf("LookupToken = %+v, %v", got, err)
	}
	if !got.HasScope(ScopeDevicesRead) || got.HasScope(ScopeCommandsWrite) {
		t.Fatalf("token scopes %v", got.Scopes)
	}
	if !sess.HasScope(ScopeOTAWrite) {
		t.Fatal("cookie sessions have every scope")
	}

	list, err := s.Tokens(ctx, sess)
	if err != nil || len(list) != 1 || list[0].ID != tok.ID || list[0].LastUsedAt == nil {
		t.Fatalf("Tokens = %+v, %v (want one, with last_used_at set)", list, err)
	}
	if list, err := s.Tokens(ctx, other); err != nil || list == nil || len(list) != 0 {
		t.Fatalf("other user's Tokens = %#v, %v, want empty non-nil", list, err)
	}

	for _, raw := range []string{"", "iot_unknown", strings.TrimPrefix(secret, TokenPrefix), secret + "x"} {
		if _, err := s.LookupToken(ctx, raw); !errors.Is(err, ErrNoSession) {
			t.Errorf("LookupToken(%d bytes) err = %v, want ErrNoSession", len(raw), err)
		}
	}

	// The role and 2FA state are read at lookup time.
	sysExec(t, s, `UPDATE users SET role = 'viewer' WHERE email = 'op@example.com'`)
	s.Require2FA = true
	if got, err := s.LookupToken(ctx, secret); err != nil || got.User.Role != Viewer || !got.SetupRequired {
		t.Fatalf("after demotion: %+v, %v", got, err)
	}
	s.Require2FA = false

	sysExec(t, s, `UPDATE api_tokens SET expires_at = now() - interval '1 second' WHERE id = $1`, tok.ID)
	if _, err := s.LookupToken(ctx, secret); !errors.Is(err, ErrNoSession) {
		t.Fatalf("expired token: %v, want ErrNoSession", err)
	}

	if err := s.RevokeToken(ctx, other, tok.ID); !errors.Is(err, ErrNoToken) {
		t.Fatalf("revoke another user's token: %v, want ErrNoToken", err)
	}
	if err := s.RevokeToken(ctx, sess, tok.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.RevokeToken(ctx, sess, tok.ID); !errors.Is(err, ErrNoToken) {
		t.Fatalf("revoke twice: %v, want ErrNoToken", err)
	}
	if list, _ := s.Tokens(ctx, sess); len(list) != 0 {
		t.Fatalf("after revoke: %+v", list)
	}
}
