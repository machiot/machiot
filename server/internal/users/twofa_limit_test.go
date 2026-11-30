package users

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/machiot/machiot/server/internal/httpserver"
)

// enrol2FA adds ada as an admin with 2FA on and returns the secret. Its
// enable code is for the current step, so later codes must be for others.
func enrol2FA(t *testing.T, s *Service, org string, now time.Time) []byte {
	t.Helper()
	ctx := context.Background()
	if _, err := s.Add(ctx, org, tfaEmail, pw, Admin); err != nil {
		t.Fatal(err)
	}
	_, sess, err := s.Login(ctx, tfaEmail, pw, "")
	if err != nil {
		t.Fatal(err)
	}
	b32, _, err := s.SetupTOTP(ctx, sess)
	if err != nil {
		t.Fatal(err)
	}
	secret, _ := totpB32.DecodeString(b32)
	if err := s.EnableTOTP(ctx, sess, totpCode(secret, now.Unix()/totpPeriod)); err != nil {
		t.Fatal(err)
	}
	return secret
}

func TestTOTPFailLimitLogin(t *testing.T) {
	ctx := context.Background()
	s, org := testService(t)
	now := time.Unix(1_700_000_000, 0)
	fixedClock(s, &now)
	secret := enrol2FA(t, s, org, now)
	s.TOTPFails = httpserver.NewLimiter(1, 2)
	wrong := totpCode(secret, now.Unix()/totpPeriod+5)
	good := totpCode(secret, now.Unix()/totpPeriod+1)

	// A wrong password does not spend the account's code budget.
	for range 5 {
		if _, _, err := s.Login(ctx, tfaEmail, "wrong password!!", wrong); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("wrong password: %v", err)
		}
	}
	for i := range 2 {
		if _, _, err := s.Login(ctx, tfaEmail, pw, wrong); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("wrong code %d: %v, want ErrInvalidCredentials", i+1, err)
		}
	}
	if _, _, err := s.Login(ctx, tfaEmail, pw, good); !errors.Is(err, ErrTOTPLimited) {
		t.Fatalf("correct code after two wrong: %v, want ErrTOTPLimited", err)
	}
}

func TestTOTPFailLimitDisable(t *testing.T) {
	ctx := context.Background()
	s, org := testService(t)
	now := time.Unix(1_700_000_000, 0)
	fixedClock(s, &now)
	secret := enrol2FA(t, s, org, now)
	u, err := s.Authenticate(ctx, tfaEmail, pw)
	if err != nil {
		t.Fatal(err)
	}
	sess := Session{User: u}
	s.TOTPFails = httpserver.NewLimiter(1, 2)
	wrong := totpCode(secret, now.Unix()/totpPeriod+5)
	good := totpCode(secret, now.Unix()/totpPeriod+1)

	// Wrong password and wrong code both spend the budget.
	if err := s.DisableTOTP(ctx, sess, "wrong password!!", wrong); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("wrong password: %v", err)
	}
	if err := s.DisableTOTP(ctx, sess, pw, wrong); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("wrong code: %v", err)
	}
	if err := s.DisableTOTP(ctx, sess, pw, good); !errors.Is(err, ErrTOTPLimited) {
		t.Fatalf("correct password and code after two failures: %v, want ErrTOTPLimited", err)
	}
}

func TestTOTPFailLimitHTTP(t *testing.T) {
	s, org := testService(t)
	now := time.Unix(1_700_000_000, 0)
	fixedClock(s, &now)
	secret := enrol2FA(t, s, org, now)
	s.TOTPFails = httpserver.NewLimiter(1, 2)
	mux := http.NewServeMux()
	mux.Handle("POST /login", LoginHandler(s, false, slog.New(slog.DiscardHandler)))
	srv := httptest.NewServer(mux)
	defer srv.Close()
	body := func(code string) string {
		return `{"email":"` + tfaEmail + `","password":"` + pw + `","totp":"` + code + `"}`
	}
	wrong := totpCode(secret, now.Unix()/totpPeriod+5)
	good := totpCode(secret, now.Unix()/totpPeriod+1)
	for i, want := range []int{http.StatusUnauthorized, http.StatusUnauthorized, http.StatusTooManyRequests} {
		if r := call(t, srv, "POST", "/login", "", "", body(wrong)); r.status != want || (want == 429 && r.body["code"] != "rate_limited") {
			t.Fatalf("wrong code %d: %d %v, want %d", i+1, r.status, r.body, want)
		}
	}
	if r := call(t, srv, "POST", "/login", "", "", body(good)); r.status != http.StatusTooManyRequests {
		t.Fatalf("correct code while limited: %d %v, want 429", r.status, r.body)
	}
}

func TestTOTPRoutesLimitedByAPILimit(t *testing.T) {
	s, org := testService(t)
	if _, err := s.Add(context.Background(), org, tfaEmail, pw, Viewer); err != nil {
		t.Fatal(err)
	}
	s.APILimit = httpserver.NewLimiter(1, 1)
	mux := http.NewServeMux()
	mux.Handle("POST /login", LoginHandler(s, false, slog.New(slog.DiscardHandler)))
	for _, r := range []httpserver.Route{totpEnableRoute(s), totpDisableRoute(s)} {
		mux.Handle(r.Method+" "+r.Pattern, r.Handler)
	}
	srv := httptest.NewServer(mux)
	defer srv.Close()
	tok, csrf := login(t, srv, tfaEmail)
	for _, path := range []string{"/api/v1/auth/2fa/enable", "/api/v1/auth/2fa/disable"} {
		s.APILimit = httpserver.NewLimiter(1, 1) // each route on its own bucket
		if r := call(t, srv, "POST", path, tok, csrf, `{"password":"`+pw+`","code":"000000"}`); r.status == http.StatusTooManyRequests {
			t.Fatalf("%s first request limited: %d %v", path, r.status, r.body)
		}
		if r := call(t, srv, "POST", path, tok, csrf, `{"password":"`+pw+`","code":"000000"}`); r.status != http.StatusTooManyRequests || r.body["code"] != "rate_limited" {
			t.Fatalf("%s second request: %d %v, want 429 rate_limited", path, r.status, r.body)
		}
	}
}
