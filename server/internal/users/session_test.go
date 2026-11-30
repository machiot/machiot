package users

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type reply struct {
	status int
	cookie *http.Cookie
	body   map[string]any
}

// call sends one request with an optional session cookie and CSRF token.
func call(t *testing.T, srv *httptest.Server, method, path, token, csrf, body string) reply {
	t.Helper()
	req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.AddCookie(&http.Cookie{Name: CookieName, Value: token})
	}
	if csrf != "" {
		req.Header.Set(CSRFHeader, csrf)
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	r := reply{status: resp.StatusCode}
	for _, c := range resp.Cookies() {
		if c.Name == CookieName {
			r.cookie = c
		}
	}
	raw, _ := io.ReadAll(resp.Body)
	_ = json.Unmarshal(raw, &r.body)
	return r
}

func login(t *testing.T, srv *httptest.Server, email string) (token, csrf string) {
	t.Helper()
	r := call(t, srv, "POST", "/login", "", "", `{"email":"`+email+`","password":"`+pw+`"}`)
	if r.status != 200 || r.cookie == nil {
		t.Fatalf("login %s: %d %v", email, r.status, r.body)
	}
	return r.cookie.Value, r.body["csrf_token"].(string)
}

func TestSessions(t *testing.T) {
	ctx := context.Background()
	s, org := testService(t)
	s.Grafana = true
	for email, role := range map[string]Role{"owner@example.com": Owner, "op@example.com": Operator} {
		if _, err := s.Add(ctx, org, email, pw, role); err != nil {
			t.Fatal(err)
		}
	}
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	mux := http.NewServeMux()
	mux.Handle("POST /login", LoginHandler(s, true, slog.Default()))
	mux.Handle("POST /logout", s.Require(Viewer, LogoutHandler(s, true)))
	mux.Handle("GET /me", s.Require(Viewer, MeHandler()))
	mux.Handle("POST /admin", s.Require(Admin, ok))
	srv := httptest.NewServer(mux)
	defer srv.Close()

	if r := call(t, srv, "POST", "/login", "", "", `{"email":"owner@example.com","password":"wrong password!"}`); r.status != 401 || r.body["code"] != "invalid_credentials" {
		t.Fatalf("wrong password: %d %v", r.status, r.body)
	}
	req, _ := http.NewRequest("POST", srv.URL+"/login", strings.NewReader(`email=owner@example.com`))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if resp, err := srv.Client().Do(req); err != nil || resp.StatusCode != http.StatusUnsupportedMediaType {
		t.Fatalf("form login must be refused with 415: %v %v", resp, err)
	}

	r := call(t, srv, "POST", "/login", "", "", `{"email":"owner@example.com","password":"`+pw+`"}`)
	if c := r.cookie; c == nil || !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode || c.Path != "/" {
		t.Fatalf("session cookie = %+v", c)
	}
	owner, ownerCSRF := r.cookie.Value, r.body["csrf_token"].(string)
	if user, _ := r.body["user"].(map[string]any); user["role"] != "owner" || ownerCSRF == "" {
		t.Fatalf("login body %v", r.body)
	}
	if r.body["grafana"] != true {
		t.Errorf("login body grafana = %v, want true", r.body["grafana"])
	}

	if r := call(t, srv, "GET", "/me", "", "", ""); r.status != 401 || r.body["code"] != "unauthenticated" {
		t.Fatalf("me without cookie: %d %v", r.status, r.body)
	}
	if r := call(t, srv, "GET", "/me", "bogus", "", ""); r.status != 401 {
		t.Fatalf("me with unknown token: %d", r.status)
	}
	if r := call(t, srv, "GET", "/me", owner, "", ""); r.status != 200 || r.body["csrf_token"] != ownerCSRF || r.body["grafana"] != true {
		t.Fatalf("me: %d %v", r.status, r.body)
	}

	if r := call(t, srv, "POST", "/admin", owner, "", ""); r.status != 403 || r.body["code"] != "csrf_failed" {
		t.Fatalf("POST without CSRF token: %d %v", r.status, r.body)
	}
	if r := call(t, srv, "POST", "/admin", owner, "wrong", ""); r.status != 403 || r.body["code"] != "csrf_failed" {
		t.Fatalf("POST with a wrong CSRF token: %d %v", r.status, r.body)
	}
	if r := call(t, srv, "POST", "/admin", owner, ownerCSRF, ""); r.status != 204 {
		t.Fatalf("owner on admin route: %d %v", r.status, r.body)
	}
	op, opCSRF := login(t, srv, "op@example.com")
	if r := call(t, srv, "POST", "/admin", op, opCSRF, ""); r.status != 403 || r.body["code"] != "forbidden" {
		t.Fatalf("operator on admin route: %d %v", r.status, r.body)
	}
	if r := call(t, srv, "POST", "/admin", owner, opCSRF, ""); r.status != 403 {
		t.Fatalf("another session's CSRF token must not work: %d", r.status)
	}

	if r := call(t, srv, "POST", "/logout", owner, ownerCSRF, ""); r.status != 204 || r.cookie == nil || r.cookie.MaxAge >= 0 {
		t.Fatalf("logout: %d cookie %+v", r.status, r.cookie)
	}
	if r := call(t, srv, "GET", "/me", owner, "", ""); r.status != 401 {
		t.Fatalf("me after logout: %d", r.status)
	}
	if r := call(t, srv, "GET", "/me", op, "", ""); r.status != 200 {
		t.Fatalf("logout must end only its own session: %d", r.status)
	}

	// A session past its expiry is gone.
	expired := NewService(s.pool, -time.Minute)
	tok, _, err := expired.Login(ctx, "op@example.com", pw, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Lookup(ctx, tok); err != ErrNoSession {
		t.Fatalf("expired session: %v, want ErrNoSession", err)
	}
}
