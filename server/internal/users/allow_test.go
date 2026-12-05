package users

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/machiot/machiot/server/internal/httpserver"
)

// bearerCall sends one request with an Authorization header and no cookie.
func bearerCall(t *testing.T, srv *httptest.Server, method, path, authz string) reply {
	t.Helper()
	req, _ := http.NewRequest(method, srv.URL+path, nil)
	req.Header.Set("Authorization", authz)
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	r := reply{status: resp.StatusCode}
	_ = json.NewDecoder(resp.Body).Decode(&r.body)
	return r
}

// tokenServer mounts the token routes as module.go does, plus /thing:
// GET needs operator and devices:read, POST operator and commands:write.
func tokenServer(t *testing.T, s *Service) *httptest.Server {
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	r := chi.NewRouter()
	r.Method("POST", "/login", LoginHandler(s, false, slog.New(slog.DiscardHandler)))
	r.Method("GET", "/tokens", s.Require(Viewer, Ready(TokensHandler(s))))
	r.Method("POST", "/tokens", s.Require(Viewer, Ready(CreateTokenHandler(s))))
	r.Method("DELETE", "/tokens/{id}", s.Require(Viewer, Ready(RevokeTokenHandler(s))))
	r.Method("GET", "/thing", s.Allow(Operator, ScopeDevicesRead, ok))
	r.Method("POST", "/thing", s.Allow(Operator, ScopeCommandsWrite, ok))
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	return srv
}

func TestAllow(t *testing.T) {
	ctx := context.Background()
	s, org := testService(t)
	for email, role := range map[string]Role{"op@example.com": Operator, "viewer@example.com": Viewer} {
		if _, err := s.Add(ctx, org, email, pw, role); err != nil {
			t.Fatal(err)
		}
	}
	srv := tokenServer(t, s)
	cookie, csrf := login(t, srv, "op@example.com")
	create := func(cookie, csrf, body string) reply {
		t.Helper()
		return call(t, srv, "POST", "/tokens", cookie, csrf, body)
	}

	res := create(cookie, csrf, `{"name":"ci","scopes":["devices:read"],"password":"`+pw+`"}`)
	if res.status != http.StatusCreated {
		t.Fatalf("create: %d %v", res.status, res.body)
	}
	secret := res.body["secret"].(string)
	tok := res.body["token"].(map[string]any)
	id := tok["id"].(string)
	exp, _ := time.Parse(time.RFC3339Nano, tok["expires_at"].(string))
	if d := time.Until(exp); d < 89*24*time.Hour || d > 90*24*time.Hour {
		t.Fatalf("default lifetime %v, want 90 days", d)
	}

	for _, body := range []string{
		`{"name":"ci","scopes":["root"],"password":"` + pw + `"}`,
		`{"name":"ci","scopes":[],"password":"` + pw + `"}`,
		`{"name":"","scopes":["devices:read"],"password":"` + pw + `"}`,
		`{"name":"ci","scopes":["devices:read"],"expires_in_days":0,"password":"` + pw + `"}`,
		`{"name":"ci","scopes":["devices:read"],"expires_in_days":366,"password":"` + pw + `"}`,
		`{"name":"ci","scopes":["devices:read"],"expires_in_days":9223372036854775807,"password":"` + pw + `"}`,
	} {
		if res := create(cookie, csrf, body); res.status != http.StatusBadRequest || res.body["code"] != "invalid_request" {
			t.Errorf("create %s: %d %v, want 400 invalid_request", body, res.status, res.body)
		}
	}
	if res := create(cookie, "", `{"name":"ci","scopes":["devices:read"]}`); res.status != http.StatusForbidden {
		t.Fatalf("create without CSRF: %d, want 403", res.status)
	}

	b := "Bearer " + secret
	if res := bearerCall(t, srv, "GET", "/thing", b); res.status != http.StatusNoContent {
		t.Fatalf("token GET: %d %v", res.status, res.body)
	}
	if res := bearerCall(t, srv, "POST", "/thing", b); res.status != http.StatusForbidden || res.body["code"] != "insufficient_scope" {
		t.Fatalf("token POST without scope: %d %v", res.status, res.body)
	}
	for i, authz := range []string{"Bearer iot_unknown", "Basic " + secret, "Bearer ", secret} {
		if res := bearerCall(t, srv, "GET", "/thing", authz); res.status != http.StatusUnauthorized || res.body["code"] != "unauthenticated" {
			t.Errorf("bad Authorization #%d: %d %v, want 401", i, res.status, res.body) // never print the secret
		}
	}
	if res := bearerCall(t, srv, "GET", "/tokens", b); res.status != http.StatusUnauthorized {
		t.Fatalf("token on a cookie-only route: %d, want 401", res.status)
	}

	// commands:write may POST, and needs no CSRF header.
	res = create(cookie, csrf, `{"name":"cmd","scopes":["commands:write"],"expires_in_days":1,"password":"`+pw+`"}`)
	if res := bearerCall(t, srv, "POST", "/thing", "Bearer "+res.body["secret"].(string)); res.status != http.StatusNoContent {
		t.Fatalf("token POST: %d %v", res.status, res.body)
	}

	// A token never goes beyond its user's role.
	vc, vcsrf := login(t, srv, "viewer@example.com")
	res = create(vc, vcsrf, `{"name":"v","scopes":["devices:read"],"password":"`+pw+`"}`)
	vid := res.body["token"].(map[string]any)["id"].(string)
	if res := bearerCall(t, srv, "GET", "/thing", "Bearer "+res.body["secret"].(string)); res.status != http.StatusForbidden || res.body["code"] != "forbidden" {
		t.Fatalf("viewer token: %d %v, want 403 forbidden", res.status, res.body)
	}

	// Cookies still work on Allow routes, with CSRF on writes.
	if res := call(t, srv, "GET", "/thing", cookie, "", ""); res.status != http.StatusNoContent {
		t.Fatalf("cookie GET: %d", res.status)
	}
	if res := call(t, srv, "POST", "/thing", cookie, "", ""); res.status != http.StatusForbidden || res.body["code"] != "csrf_failed" {
		t.Fatalf("cookie POST without CSRF: %d %v", res.status, res.body)
	}

	res = call(t, srv, "GET", "/tokens", cookie, "", "")
	if list, _ := res.body["tokens"].([]any); res.status != http.StatusOK || len(list) != 2 {
		t.Fatalf("list: %d %v, want op's two tokens", res.status, res.body)
	}
	if raw, _ := json.Marshal(res.body); strings.Contains(string(raw), secret) || strings.Contains(string(raw), "hash") {
		t.Fatalf("list leaks a secret: %s", raw)
	}

	if res := call(t, srv, "DELETE", "/tokens/"+vid, cookie, csrf, ""); res.status != http.StatusNotFound {
		t.Fatalf("revoke another user's token: %d, want 404", res.status)
	}
	if res := call(t, srv, "DELETE", "/tokens/"+id, cookie, csrf, ""); res.status != http.StatusNoContent {
		t.Fatalf("revoke: %d %v", res.status, res.body)
	}
	if res := bearerCall(t, srv, "GET", "/thing", b); res.status != http.StatusUnauthorized {
		t.Fatalf("revoked token: %d, want 401", res.status)
	}
	if res := call(t, srv, "DELETE", "/tokens/"+id, cookie, csrf, ""); res.status != http.StatusNotFound || res.body["code"] != "not_found" {
		t.Fatalf("revoke twice: %d %v", res.status, res.body)
	}
}

// TestAllowRequire2FA sets Require2FA before the server starts: handlers
// read it on other goroutines, so it must not change while they run.
func TestAllowRequire2FA(t *testing.T) {
	ctx := context.Background()
	s, org := testService(t)
	s.Require2FA = true
	if _, err := s.Add(ctx, org, "op@example.com", pw, Operator); err != nil {
		t.Fatal(err)
	}
	_, sess, err := s.Login(ctx, "op@example.com", pw, "")
	if err != nil {
		t.Fatal(err)
	}
	_, secret, err := s.CreateToken(ctx, sess, "old", []Scope{ScopeDevicesRead}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	srv := tokenServer(t, s)
	cookie, _ := login(t, srv, "op@example.com")

	for name, res := range map[string]reply{
		"cookie":      call(t, srv, "GET", "/thing", cookie, "", ""),
		"token":       bearerCall(t, srv, "GET", "/thing", "Bearer "+secret),
		"token route": call(t, srv, "GET", "/tokens", cookie, "", ""),
	} {
		if res.status != http.StatusForbidden || res.body["code"] != "totp_setup_required" {
			t.Errorf("%s: %d %v, want 403 totp_setup_required", name, res.status, res.body)
		}
	}
}

// TestCreateTokenNeedsPassword: a token is minted only with the password, and
// after the account's wrong-password budget runs out, not even then.
func TestCreateTokenNeedsPassword(t *testing.T) {
	ctx := context.Background()
	s, org := testService(t)
	if _, err := s.Add(ctx, org, "op@example.com", pw, Operator); err != nil {
		t.Fatal(err)
	}
	srv := tokenServer(t, s)
	cookie, csrf := login(t, srv, "op@example.com")
	const head = `{"name":"ci","scopes":["devices:read"]`
	s.TOTPFails = httpserver.NewLimiter(1, 2)

	if r := call(t, srv, "POST", "/tokens", cookie, csrf, head+`,"password":"`+pw+`"}`); r.status != http.StatusCreated {
		t.Fatalf("create with the password: %d %v", r.status, r.body)
	}
	for _, tail := range []string{`,"password":"wrong password!!"}`, `}`} {
		if r := call(t, srv, "POST", "/tokens", cookie, csrf, head+tail); r.status != http.StatusUnauthorized || r.body["code"] != "invalid_credentials" {
			t.Fatalf("create with %s: %d %v, want 401 invalid_credentials", tail, r.status, r.body)
		}
	}
	if r := call(t, srv, "POST", "/tokens", cookie, csrf, head+`,"password":"`+pw+`"}`); r.status != http.StatusTooManyRequests {
		t.Fatalf("correct password after two wrong: %d %v, want 429", r.status, r.body)
	}
	if r := call(t, srv, "GET", "/tokens", cookie, "", ""); len(r.body["tokens"].([]any)) != 1 {
		t.Fatalf("refused creates left %v, want only the first token", r.body["tokens"])
	}
}

// tokenOnlyFixture returns a service and the secret of a viewer's token with
// devices:read.
func tokenOnlyFixture(t *testing.T) (*Service, string) {
	t.Helper()
	ctx := context.Background()
	s, org := testService(t)
	if _, err := s.Add(ctx, org, "viewer@example.com", pw, Viewer); err != nil {
		t.Fatal(err)
	}
	_, sess, err := s.Login(ctx, "viewer@example.com", pw, "")
	if err != nil {
		t.Fatal(err)
	}
	_, secret, err := s.CreateToken(ctx, sess, "t", []Scope{ScopeDevicesRead}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return s, secret
}

func TestTokenOnly(t *testing.T) {
	s, tok := tokenOnlyFixture(t)
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if sess, _ := FromContext(r.Context()); sess.TokenID == "" {
			t.Error("no token session in context")
		}
		w.WriteHeader(http.StatusNoContent)
	})
	r := chi.NewRouter()
	r.Use(httpserver.WithClientIP)
	r.Method("POST", "/mcp", s.TokenOnly(Viewer, ScopeDevicesRead, ok))
	r.Method("POST", "/write", s.TokenOnly(Viewer, ScopeCommandsWrite, ok))
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)

	cases := []struct {
		name, path, authz string
		want              int
	}{
		{"token", "/mcp", "Bearer " + tok, http.StatusNoContent},
		{"no header", "/mcp", "", http.StatusUnauthorized},
		{"not bearer", "/mcp", "Basic abc", http.StatusUnauthorized},
		{"unknown token", "/mcp", "Bearer iot_nope", http.StatusUnauthorized},
		{"missing scope", "/write", "Bearer " + tok, http.StatusForbidden},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			req, _ := http.NewRequest("POST", srv.URL+c.path, nil)
			if c.authz != "" {
				req.Header.Set("Authorization", c.authz)
			}
			res, err := srv.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			res.Body.Close()
			if res.StatusCode != c.want {
				t.Fatalf("status %d, want %d", res.StatusCode, c.want)
			}
		})
	}
}

// TestTokenOnlySkipsAPILimit: with a one-request budget Allow refuses the
// second call, TokenOnly never counts.
func TestTokenOnlySkipsAPILimit(t *testing.T) {
	s, tok := tokenOnlyFixture(t)
	s.APILimit = httpserver.NewLimiter(1, 1)
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	r := chi.NewRouter()
	r.Use(httpserver.WithClientIP)
	r.Method("POST", "/mcp", s.TokenOnly(Viewer, ScopeDevicesRead, ok))
	r.Method("POST", "/api", s.Allow(Viewer, ScopeDevicesRead, ok))
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	b := "Bearer " + tok

	// Allow's budget is spent on the token's own bucket; TokenOnly goes first
	// so a counted call would have used it up.
	for i := range 3 {
		if got := bearerCall(t, srv, "POST", "/mcp", b); got.status != http.StatusNoContent {
			t.Fatalf("TokenOnly call %d: status %d", i, got.status)
		}
	}
	if got := bearerCall(t, srv, "POST", "/api", b); got.status != http.StatusNoContent {
		t.Fatalf("Allow call 1: status %d, want 204", got.status)
	}
	if got := bearerCall(t, srv, "POST", "/api", b); got.status != http.StatusTooManyRequests {
		t.Fatalf("Allow call 2: status %d, want 429", got.status)
	}
}
