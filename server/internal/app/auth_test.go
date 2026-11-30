package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"

	"github.com/machiot/machiot/server/internal/orgs"
	"github.com/machiot/machiot/server/internal/users"
)

const authPW = "correct horse battery staple"

// TestAuthRoutes signs in, reads /me, is refused without the CSRF token,
// and signs out, all through the router that machiotd serve uses.
func TestAuthRoutes(t *testing.T) {
	cfg := serveConfig(t)
	cfg.Auth.SessionTTL = time.Hour
	var svc *users.Service
	var org orgs.Default
	var h http.Handler
	a := fxtest.New(t, Options(cfg), fx.Populate(&svc, &org, &h))
	a.RequireStart()
	defer a.RequireStop()

	if _, err := svc.Add(context.Background(), org.ID, "owner@example.com", authPW, users.Owner); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	defer srv.Close()
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar}

	do := func(method, path, csrf, body string) *http.Response {
		t.Helper()
		req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		if csrf != "" {
			req.Header.Set(users.CSRFHeader, csrf)
		}
		res, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { res.Body.Close() })
		return res
	}

	if res := do("GET", "/api/v1/auth/me", "", ""); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("me before login: %d, want 401", res.StatusCode)
	}
	if res := do("POST", "/api/v1/auth/login", "", `{"email":"owner@example.com","password":"wrong password!!"}`); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("bad login: %d, want 401", res.StatusCode)
	}

	res := do("POST", "/api/v1/auth/login", "", `{"email":"owner@example.com","password":"`+authPW+`"}`)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("login: %d", res.StatusCode)
	}
	var sess users.Session
	if err := json.NewDecoder(res.Body).Decode(&sess); err != nil {
		t.Fatal(err)
	}
	var cookie *http.Cookie
	for _, ck := range res.Cookies() {
		if ck.Name == users.CookieName {
			cookie = ck
		}
	}
	if cookie == nil || !cookie.HttpOnly || cookie.Secure {
		t.Fatalf("cookie %+v: want HttpOnly and, in dev mode, not Secure", cookie)
	}
	if sess.User.Role != users.Owner || sess.CSRF == "" {
		t.Fatalf("session %+v", sess)
	}

	if res := do("GET", "/api/v1/auth/me", "", ""); res.StatusCode != http.StatusOK {
		t.Fatalf("me: %d", res.StatusCode)
	}
	if res := do("POST", "/api/v1/auth/logout", "", ""); res.StatusCode != http.StatusForbidden {
		t.Fatalf("logout without CSRF: %d, want 403", res.StatusCode)
	}
	if res := do("POST", "/api/v1/auth/logout", sess.CSRF, ""); res.StatusCode != http.StatusNoContent {
		t.Fatalf("logout: %d, want 204", res.StatusCode)
	}
	if res := do("GET", "/api/v1/auth/me", "", ""); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("me after logout: %d, want 401", res.StatusCode)
	}
}

// TestTokenRoutes creates, lists and revokes a token through the router
// that machiotd serve uses, and checks that a token cannot reach token routes.
func TestTokenRoutes(t *testing.T) {
	cfg := serveConfig(t)
	cfg.Auth.SessionTTL = time.Hour
	var svc *users.Service
	var org orgs.Default
	var h http.Handler
	a := fxtest.New(t, Options(cfg), fx.Populate(&svc, &org, &h))
	a.RequireStart()
	defer a.RequireStop()

	if _, err := svc.Add(context.Background(), org.ID, "owner@example.com", authPW, users.Owner); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	defer srv.Close()
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar}
	do := func(c *http.Client, method, path, csrf, authz, body string) (int, map[string]any) {
		t.Helper()
		req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		if csrf != "" {
			req.Header.Set(users.CSRFHeader, csrf)
		}
		if authz != "" {
			req.Header.Set("Authorization", authz)
		}
		res, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var m map[string]any
		_ = json.NewDecoder(res.Body).Decode(&m)
		return res.StatusCode, m
	}

	st, m := do(c, "POST", "/api/v1/auth/login", "", "", `{"email":"owner@example.com","password":"`+authPW+`"}`)
	if st != http.StatusOK {
		t.Fatalf("login: %d %v", st, m)
	}
	csrf := m["csrf_token"].(string)

	st, m = do(c, "POST", "/api/v1/tokens", csrf, "", `{"name":"ci","scopes":["devices:read"],"expires_in_days":7,"password":"`+authPW+`"}`)
	if st != http.StatusCreated {
		t.Fatalf("create: %d %v", st, m)
	}
	secret := m["secret"].(string)
	id := m["token"].(map[string]any)["id"].(string)

	if st, m := do(c, "GET", "/api/v1/tokens", "", "", ""); st != http.StatusOK || len(m["tokens"].([]any)) != 1 {
		t.Fatalf("list: %d %v", st, m)
	}
	// A token cannot manage tokens: these routes are cookie-only.
	if st, _ := do(http.DefaultClient, "GET", "/api/v1/tokens", "", "Bearer "+secret, ""); st != http.StatusUnauthorized {
		t.Fatalf("list with a token: %d, want 401", st)
	}
	if st, _ := do(c, "DELETE", "/api/v1/tokens/"+id, csrf, "", ""); st != http.StatusNoContent {
		t.Fatalf("revoke: %d", st)
	}
	if st, _ := do(c, "DELETE", "/api/v1/tokens/"+id, csrf, "", ""); st != http.StatusNotFound {
		t.Fatalf("revoke twice: %d, want 404", st)
	}
}

// TestLoginLimit runs into the per-IP sign-in limit through the real router.
func TestLoginLimit(t *testing.T) {
	cfg := serveConfig(t)
	cfg.Auth.SessionTTL = time.Hour
	cfg.Limits.LoginAttemptsPerMin = 3
	var svc *users.Service
	var org orgs.Default
	var h http.Handler
	a := fxtest.New(t, Options(cfg), fx.Populate(&svc, &org, &h))
	a.RequireStart()
	defer a.RequireStop()
	if _, err := svc.Add(context.Background(), org.ID, "owner@example.com", authPW, users.Owner); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	defer srv.Close()
	login := func(password string) *http.Response {
		t.Helper()
		res, err := http.Post(srv.URL+"/api/v1/auth/login", "application/json",
			strings.NewReader(`{"email":"owner@example.com","password":"`+password+`"}`))
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res
	}
	for i, pw := range []string{authPW + "x", authPW + "x", authPW} {
		want := map[bool]int{true: http.StatusOK, false: http.StatusUnauthorized}[pw == authPW]
		if res := login(pw); res.StatusCode != want {
			t.Fatalf("attempt %d: %d, want %d", i+1, res.StatusCode, want)
		}
	}
	// Right or wrong, every attempt counts: the fourth is refused.
	res := login(authPW)
	if res.StatusCode != http.StatusTooManyRequests || res.Header.Get("Retry-After") != "20" {
		t.Fatalf("fourth attempt: %d Retry-After %q, want 429 and 20", res.StatusCode, res.Header.Get("Retry-After"))
	}
}

// TestTwoFactorRoutes checks that the 2FA routes are mounted behind the
// session and CSRF check. The full flow, with a fixed clock, is in package
// users; here every answer is deterministic.
func TestTwoFactorRoutes(t *testing.T) {
	cfg := serveConfig(t)
	cfg.Auth.SessionTTL = time.Hour
	var svc *users.Service
	var org orgs.Default
	var h http.Handler
	a := fxtest.New(t, Options(cfg), fx.Populate(&svc, &org, &h))
	a.RequireStart()
	defer a.RequireStop()

	if _, err := svc.Add(context.Background(), org.ID, "owner@example.com", authPW, users.Owner); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	defer srv.Close()
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar}
	do := func(path, csrf, body string) (int, map[string]any) {
		t.Helper()
		req, _ := http.NewRequest("POST", srv.URL+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if csrf != "" {
			req.Header.Set(users.CSRFHeader, csrf)
		}
		res, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var m map[string]any
		_ = json.NewDecoder(res.Body).Decode(&m)
		return res.StatusCode, m
	}

	if st, _ := do("/api/v1/auth/2fa/setup", "", "{}"); st != http.StatusUnauthorized {
		t.Fatalf("setup without session: %d, want 401", st)
	}
	st, m := do("/api/v1/auth/login", "", `{"email":"owner@example.com","password":"`+authPW+`"}`)
	if st != http.StatusOK || m["totp_setup_required"] != false {
		t.Fatalf("login: %d %v", st, m)
	}
	csrf, _ := m["csrf_token"].(string)

	if st, _ := do("/api/v1/auth/2fa/setup", "", "{}"); st != http.StatusForbidden {
		t.Fatalf("setup without CSRF: %d, want 403", st)
	}
	if st, m := do("/api/v1/auth/2fa/setup", csrf, `{"password":"`+authPW+`"}`); st != http.StatusOK || !strings.HasPrefix(m["otpauth_url"].(string), "otpauth://totp/") {
		t.Fatalf("setup: %d %v", st, m)
	}
	// "abcdef" is never a valid code: codes are six digits.
	if st, m := do("/api/v1/auth/2fa/enable", csrf, `{"code":"abcdef"}`); st != http.StatusBadRequest || m["code"] != "invalid_totp" {
		t.Fatalf("enable: %d %v", st, m)
	}
	if st, m := do("/api/v1/auth/2fa/disable", csrf, `{"password":"`+authPW+`","code":"abcdef"}`); st != http.StatusConflict || m["code"] != "totp_conflict" {
		t.Fatalf("disable while off: %d %v", st, m)
	}
}

// TestSecurityEvents signs in through the real router, reads the event log
// as owner and as viewer, then runs into the sign-in limit.
func TestSecurityEvents(t *testing.T) {
	cfg := serveConfig(t)
	cfg.Auth.SessionTTL = time.Hour
	cfg.Limits.LoginAttemptsPerMin = 4
	var svc *users.Service
	var org orgs.Default
	var h http.Handler
	a := fxtest.New(t, Options(cfg), fx.Populate(&svc, &org, &h))
	a.RequireStart()
	defer a.RequireStop()

	ctx := context.Background()
	owner, err := svc.Add(ctx, org.ID, "owner@example.com", authPW, users.Owner)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Add(ctx, org.ID, "viewer@example.com", authPW, users.Viewer); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	defer srv.Close()
	do := func(c *http.Client, method, path, body string) (int, map[string]any) {
		t.Helper()
		req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		res, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var m map[string]any
		_ = json.NewDecoder(res.Body).Decode(&m)
		return res.StatusCode, m
	}
	client := func() *http.Client {
		jar, _ := cookiejar.New(nil)
		return &http.Client{Jar: jar}
	}
	login := func(c *http.Client, email, password string) int {
		st, _ := do(c, "POST", "/api/v1/auth/login", `{"email":"`+email+`","password":"`+password+`"}`)
		return st
	}

	oc, vc := client(), client()
	if st := login(oc, "owner@example.com", authPW+"x"); st != http.StatusUnauthorized { // attempt 1
		t.Fatalf("wrong password: %d", st)
	}
	if st := login(oc, "owner@example.com", authPW); st != http.StatusOK { // 2
		t.Fatalf("owner login: %d", st)
	}
	st, m := do(oc, "GET", "/api/v1/security-events?limit=3", "") // the two login events, then the viewer's user_added
	if st != http.StatusOK {
		t.Fatalf("list: %d %v", st, m)
	}
	evs := m["events"].([]any)
	if len(evs) != 3 {
		t.Fatalf("events: %v", evs)
	}
	newest, oldest := evs[0].(map[string]any), evs[1].(map[string]any)
	if newest["kind"] != "login_succeeded" || oldest["kind"] != "login_failed" || oldest["detail"] != "password" {
		t.Fatalf("kinds: %v", evs)
	}
	if third := evs[2].(map[string]any); third["kind"] != "user_added" {
		t.Fatalf("third event: %v, want user_added", third)
	}
	if oldest["actor_id"] != owner.ID || oldest["ip"] != "127.0.0.1" {
		t.Fatalf("actor and ip: %v", oldest)
	}
	if st, _ := do(oc, "GET", "/api/v1/security-events?limit=abc", ""); st != http.StatusBadRequest {
		t.Fatalf("bad limit: %d, want 400", st)
	}

	if st := login(vc, "viewer@example.com", authPW); st != http.StatusOK { // 3
		t.Fatalf("viewer login: %d", st)
	}
	if st, _ := do(vc, "GET", "/api/v1/security-events", ""); st != http.StatusForbidden {
		t.Fatalf("viewer list: %d, want 403", st)
	}
	login(vc, "viewer@example.com", authPW+"x")                                          // 4
	if st := login(vc, "viewer@example.com", authPW); st != http.StatusTooManyRequests { // 5
		t.Fatalf("fifth attempt in a minute: %d, want 429", st)
	}
}
