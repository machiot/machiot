package users

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/machiot/machiot/server/internal/httpserver"
	"github.com/machiot/machiot/server/internal/store"
)

const tfaEmail = "ada@example.com"

// fixedClock pins s.now to *now, so a test moves time by changing *now.
func fixedClock(s *Service, now *time.Time) { s.now = func() time.Time { return *now } }

func TestTwoFactor(t *testing.T) {
	ctx := context.Background()
	s, org := testService(t)
	now := time.Unix(1_700_000_000, 0)
	fixedClock(s, &now)
	if _, err := s.Add(ctx, org, tfaEmail, pw, Admin); err != nil {
		t.Fatal(err)
	}
	_, sess, err := s.Login(ctx, tfaEmail, pw, "")
	if err != nil || sess.User.TOTPEnabled || sess.SetupRequired {
		t.Fatalf("login: %+v %v", sess, err)
	}

	if err := s.EnableTOTP(ctx, sess, "123456"); !errors.Is(err, ErrTOTPConflict) {
		t.Fatalf("enable before setup: %v, want ErrTOTPConflict", err)
	}
	b32, uri, err := s.SetupTOTP(ctx, sess)
	if err != nil || !strings.Contains(uri, "secret="+b32) {
		t.Fatalf("setup: %q %q %v", b32, uri, err)
	}
	secret, err := totpB32.DecodeString(b32)
	if err != nil {
		t.Fatal(err)
	}
	code := func() string { return totpCode(secret, now.Unix()/totpPeriod) }

	if err := s.EnableTOTP(ctx, sess, totpCode(secret, now.Unix()/totpPeriod+5)); !errors.Is(err, ErrInvalidTOTP) {
		t.Fatalf("enable with wrong code: %v, want ErrInvalidTOTP", err)
	}
	if err := s.EnableTOTP(ctx, sess, code()); err != nil {
		t.Fatalf("enable: %v", err)
	}
	if _, _, err := s.SetupTOTP(ctx, sess); !errors.Is(err, ErrTOTPConflict) {
		t.Fatalf("setup while on: %v, want ErrTOTPConflict", err)
	}

	// Sign-in now needs a code, and each code works once.
	if _, _, err := s.Login(ctx, tfaEmail, pw, ""); !errors.Is(err, ErrTOTPRequired) {
		t.Fatalf("login without code: %v, want ErrTOTPRequired", err)
	}
	if _, _, err := s.Login(ctx, tfaEmail, pw, code()); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("login with the code used to enable: %v, want ErrInvalidCredentials", err)
	}
	now = now.Add(totpPeriod * time.Second)
	tok, sess2, err := s.Login(ctx, tfaEmail, pw, code())
	if err != nil || !sess2.User.TOTPEnabled {
		t.Fatalf("login with code: %+v %v", sess2, err)
	}
	if _, _, err := s.Login(ctx, tfaEmail, pw, code()); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("reused code: %v, want ErrInvalidCredentials", err)
	}
	if got, err := s.Lookup(ctx, tok); err != nil || !got.User.TOTPEnabled {
		t.Fatalf("lookup: %+v %v", got, err)
	}

	now = now.Add(totpPeriod * time.Second)
	if err := s.DisableTOTP(ctx, sess2, "wrong password!!", code()); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("disable with wrong password: %v", err)
	}
	if err := s.DisableTOTP(ctx, sess2, pw, "000000"); !errors.Is(err, ErrInvalidCredentials) && code() != "000000" {
		t.Fatalf("disable with wrong code: %v", err)
	}
	if err := s.DisableTOTP(ctx, sess2, pw, code()); err != nil {
		t.Fatalf("disable: %v", err)
	}
	if err := s.DisableTOTP(ctx, sess2, pw, code()); !errors.Is(err, ErrTOTPConflict) {
		t.Fatalf("disable twice: %v, want ErrTOTPConflict", err)
	}
	if _, _, err := s.Login(ctx, tfaEmail, pw, ""); err != nil {
		t.Fatalf("login after disable: %v", err)
	}
}

func TestRequire2FA(t *testing.T) {
	ctx := context.Background()
	s, org := testService(t)
	s.Require2FA = true
	now := time.Unix(1_700_000_000, 0)
	fixedClock(s, &now)
	if _, err := s.Add(ctx, org, tfaEmail, pw, Viewer); err != nil {
		t.Fatal(err)
	}
	tok, sess, err := s.Login(ctx, tfaEmail, pw, "")
	if err != nil || !sess.SetupRequired {
		t.Fatalf("login: %+v %v, want SetupRequired", sess, err)
	}
	b32, _, err := s.SetupTOTP(ctx, sess)
	if err != nil {
		t.Fatal(err)
	}
	secret, _ := totpB32.DecodeString(b32)
	if err := s.EnableTOTP(ctx, sess, totpCode(secret, now.Unix()/totpPeriod)); err != nil {
		t.Fatal(err)
	}
	// The same session is complete once 2FA is on: Lookup reads it fresh.
	if got, err := s.Lookup(ctx, tok); err != nil || got.SetupRequired || !got.User.TOTPEnabled {
		t.Fatalf("lookup after enable: %+v %v", got, err)
	}
}

func TestTwoFactorHTTP(t *testing.T) {
	ctx := context.Background()
	s, org := testService(t)
	now := time.Unix(1_700_000_000, 0)
	fixedClock(s, &now)
	if _, err := s.Add(ctx, org, tfaEmail, pw, Viewer); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("POST /login", LoginHandler(s, false, slog.New(slog.DiscardHandler)))
	mux.Handle("POST /2fa/setup", s.Require(Viewer, SetupTOTPHandler(s)))
	mux.Handle("POST /2fa/enable", s.Require(Viewer, EnableTOTPHandler(s)))
	mux.Handle("POST /2fa/disable", s.Require(Viewer, DisableTOTPHandler(s)))
	srv := httptest.NewServer(mux)
	defer srv.Close()

	tok, csrf := login(t, srv, tfaEmail)
	r := call(t, srv, "POST", "/2fa/setup", tok, csrf, `{"password":"`+pw+`"}`)
	if r.status != http.StatusOK || r.body["otpauth_url"] == nil {
		t.Fatalf("setup: %d %v", r.status, r.body)
	}
	secret, _ := totpB32.DecodeString(r.body["secret"].(string))
	// The clock never moves while the server runs (handlers read it on other
	// goroutines); codes for the neighbouring steps stand in for time passing.
	code := func(d int64) string { return totpCode(secret, now.Unix()/totpPeriod+d) }

	if r := call(t, srv, "POST", "/2fa/enable", tok, csrf, `{"code":"`+totpCode(secret, now.Unix()/totpPeriod+5)+`"}`); r.status != http.StatusBadRequest || r.body["code"] != "invalid_totp" {
		t.Fatalf("enable with wrong code: %d %v", r.status, r.body)
	}
	if r := call(t, srv, "POST", "/2fa/enable", tok, csrf, `{"code":"`+code(-1)+`"}`); r.status != http.StatusNoContent {
		t.Fatalf("enable: %d %v", r.status, r.body)
	}
	if r := call(t, srv, "POST", "/2fa/setup", tok, csrf, `{"password":"`+pw+`"}`); r.status != http.StatusConflict || r.body["code"] != "totp_conflict" {
		t.Fatalf("setup while on: %d %v", r.status, r.body)
	}
	if r := call(t, srv, "POST", "/login", "", "", `{"email":"`+tfaEmail+`","password":"`+pw+`"}`); r.status != http.StatusUnauthorized || r.body["code"] != "totp_required" {
		t.Fatalf("login without code: %d %v", r.status, r.body)
	}
	if r := call(t, srv, "POST", "/login", "", "", `{"email":"`+tfaEmail+`","password":"`+pw+`","totp":"`+code(0)+`"}`); r.status != http.StatusOK {
		t.Fatalf("login with code: %d %v", r.status, r.body)
	}
	if r := call(t, srv, "POST", "/2fa/disable", tok, csrf, `{"password":"wrong password!!","code":"`+code(1)+`"}`); r.status != http.StatusUnauthorized {
		t.Fatalf("disable with wrong password: %d %v", r.status, r.body)
	}
	if r := call(t, srv, "POST", "/2fa/disable", tok, csrf, `{"password":"`+pw+`","code":"`+code(1)+`"}`); r.status != http.StatusNoContent {
		t.Fatalf("disable: %d %v", r.status, r.body)
	}
}

// setupServer serves login and 2FA setup for ada, an admin without 2FA, and
// returns her session.
func setupServer(t *testing.T, s *Service, org string) (*httptest.Server, string, string) {
	t.Helper()
	if _, err := s.Add(context.Background(), org, tfaEmail, pw, Admin); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("POST /login", LoginHandler(s, false, slog.New(slog.DiscardHandler)))
	mux.Handle("POST /2fa/setup", s.Require(Viewer, SetupTOTPHandler(s)))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	tok, csrf := login(t, srv, tfaEmail)
	return srv, tok, csrf
}

// totpSecretStored reports whether ada's row holds a 2FA secret.
func totpSecretStored(t *testing.T, s *Service) bool {
	t.Helper()
	ctx := context.Background()
	var has bool
	if err := store.System(ctx, s.pool, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT totp_secret IS NOT NULL FROM users WHERE email = $1`, tfaEmail).Scan(&has)
	}); err != nil {
		t.Fatal(err)
	}
	return has
}

func TestSetupNeedsPassword(t *testing.T) {
	s, org := testService(t)
	srv, tok, csrf := setupServer(t, s, org)
	for _, body := range []string{`{"password":"wrong password!!"}`, `{}`} {
		if r := call(t, srv, "POST", "/2fa/setup", tok, csrf, body); r.status != http.StatusUnauthorized || r.body["code"] != "invalid_credentials" {
			t.Fatalf("setup with %s: %d %v, want 401 invalid_credentials", body, r.status, r.body)
		}
	}
	if totpSecretStored(t, s) {
		t.Fatal("refused setup stored a 2FA secret")
	}
	if r := call(t, srv, "POST", "/2fa/setup", tok, csrf, `{"password":"`+pw+`"}`); r.status != http.StatusOK || !totpSecretStored(t, s) {
		t.Fatalf("setup with the password: %d %v", r.status, r.body)
	}
}

func TestSetupPasswordLimited(t *testing.T) {
	s, org := testService(t)
	srv, tok, csrf := setupServer(t, s, org)
	s.TOTPFails = httpserver.NewLimiter(1, 2)
	for i := range 2 {
		if r := call(t, srv, "POST", "/2fa/setup", tok, csrf, `{"password":"wrong password!!"}`); r.status != http.StatusUnauthorized {
			t.Fatalf("wrong password %d: %d %v, want 401", i+1, r.status, r.body)
		}
	}
	if r := call(t, srv, "POST", "/2fa/setup", tok, csrf, `{"password":"`+pw+`"}`); r.status != http.StatusTooManyRequests || r.body["code"] != "rate_limited" {
		t.Fatalf("correct password after two wrong: %d %v, want 429 rate_limited", r.status, r.body)
	}
	if totpSecretStored(t, s) {
		t.Fatal("limited setup stored a 2FA secret")
	}
}
