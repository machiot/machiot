package users

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/machiot/machiot/server/internal/config"
)

func TestChangePassword(t *testing.T) {
	ctx := context.Background()
	s, org := testService(t)
	const email, next = "grace@example.com", "a new long passphrase"
	if _, err := s.Add(ctx, org, email, pw, Viewer); err != nil {
		t.Fatal(err)
	}
	tok, _, err := s.Login(ctx, email, pw, "")
	if err != nil {
		t.Fatal(err)
	}
	other, _, err := s.Login(ctx, email, pw, "")
	if err != nil {
		t.Fatal(err)
	}
	cur, err := s.Lookup(ctx, tok)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := s.ChangePassword(ctx, cur, "wrong password!!", "", next); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("wrong current: %v, want ErrInvalidCredentials", err)
	}
	if _, err := s.ChangePassword(ctx, cur, pw, "", "short"); !errors.Is(err, ErrWeakPassword) {
		t.Fatalf("short new: %v, want ErrWeakPassword", err)
	}
	fresh, err := s.ChangePassword(ctx, cur, pw, "", next)
	if err != nil {
		t.Fatalf("change: %v", err)
	}

	if _, err := s.Lookup(ctx, tok); err == nil {
		t.Error("the session's old token still works, want it replaced")
	}
	got, err := s.Lookup(ctx, fresh)
	if err != nil {
		t.Fatalf("the session's new token: %v, want signed in", err)
	}
	if got.CSRF != cur.CSRF {
		t.Error("CSRF token changed, want the open page to keep working")
	}
	if _, err := s.Lookup(ctx, other); err == nil {
		t.Error("other session still valid, want signed out")
	}
	if _, _, err := s.Login(ctx, email, pw, ""); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("old password: %v, want ErrInvalidCredentials", err)
	}
	if _, _, err := s.Login(ctx, email, next, ""); err != nil {
		t.Errorf("new password: %v", err)
	}
}

// With 2FA on, the change needs a code, and a code is good once.
func TestChangePassword2FA(t *testing.T) {
	ctx := context.Background()
	s, org := testService(t)
	now := time.Unix(1_700_000_000, 0)
	fixedClock(s, &now)
	if _, err := s.Add(ctx, org, tfaEmail, pw, Viewer); err != nil {
		t.Fatal(err)
	}
	tok, sess, err := s.Login(ctx, tfaEmail, pw, "")
	if err != nil {
		t.Fatal(err)
	}
	b32, _, err := s.SetupTOTP(ctx, sess)
	if err != nil {
		t.Fatal(err)
	}
	secret, _ := totpB32.DecodeString(b32)
	step := now.Unix() / totpPeriod
	if err := s.EnableTOTP(ctx, sess, totpCode(secret, step)); err != nil {
		t.Fatal(err)
	}
	cur, err := s.Lookup(ctx, tok)
	if err != nil {
		t.Fatal(err)
	}
	const next = "a new long passphrase"

	if _, err := s.ChangePassword(ctx, cur, pw, "", next); !errors.Is(err, ErrTOTPRequired) {
		t.Fatalf("no code: %v, want ErrTOTPRequired", err)
	}
	if _, err := s.ChangePassword(ctx, cur, pw, totpCode(secret, step), next); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("code already used at sign-in: %v, want ErrInvalidCredentials", err)
	}
	if _, err := s.ChangePassword(ctx, cur, pw, totpCode(secret, step+5), next); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("wrong code: %v, want ErrInvalidCredentials", err)
	}
	if _, err := s.ChangePassword(ctx, cur, pw, totpCode(secret, step+1), next); err != nil {
		t.Fatalf("change with a current code: %v", err)
	}
	now = now.Add(2 * totpPeriod * time.Second) // a fresh step, outside the used one's window
	if _, _, err := s.Login(ctx, tfaEmail, next, totpCode(secret, step+2)); err != nil {
		t.Errorf("sign in with the new password: %v", err)
	}
}

// passwordServer mounts the route as module.go does, plus sign-in.
func passwordServer(t *testing.T, s *Service) *httptest.Server {
	r := chi.NewRouter()
	r.Method("POST", "/login", LoginHandler(s, false, slog.New(slog.DiscardHandler)))
	cfg := config.Config{Limits: config.Limits{LoginAttemptsPerMin: 10}}
	r.Method("POST", "/password", passwordRoute(s, cfg).Handler)
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	return srv
}

// A session that still has to set up 2FA is refused, as on the other gated
// routes, and the password does not change.
func TestPasswordRouteNeedsReady(t *testing.T) {
	ctx := context.Background()
	s, org := testService(t)
	s.Require2FA = true
	if _, err := s.Add(ctx, org, tfaEmail, pw, Viewer); err != nil {
		t.Fatal(err)
	}
	srv := passwordServer(t, s)
	tok, csrf := login(t, srv, tfaEmail)

	r := call(t, srv, "POST", "/password", tok, csrf, `{"current":"`+pw+`","new":"a new long passphrase"}`)
	if r.status != http.StatusForbidden || r.body["code"] != "totp_setup_required" {
		t.Fatalf("change while 2FA is unset: %d %v, want 403 totp_setup_required", r.status, r.body)
	}
	if _, _, err := s.Login(ctx, tfaEmail, pw, ""); err != nil {
		t.Errorf("old password no longer works: %v", err)
	}
}
