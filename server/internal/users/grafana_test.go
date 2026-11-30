package users

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestGrafanaProxy(t *testing.T) {
	ctx := context.Background()
	s, org := testService(t)
	for email, role := range map[string]Role{"admin@example.com": Admin, "op@example.com": Operator} {
		if _, err := s.Add(ctx, org, email, pw, role); err != nil {
			t.Fatal(err)
		}
	}
	var got *http.Request
	grafana := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r
		w.WriteHeader(http.StatusTeapot)
	}))
	defer grafana.Close()
	target, _ := url.Parse(grafana.URL)
	mux := http.NewServeMux()
	mux.Handle("POST /login", LoginHandler(s, true, slog.New(slog.DiscardHandler)))
	mux.Handle("/grafana/", GrafanaHandler(s, target))
	srv := httptest.NewServer(mux)
	defer srv.Close()

	send := func(method, token string, hdr map[string]string) int {
		t.Helper()
		got = nil
		req, _ := http.NewRequest(method, srv.URL+"/grafana/api/user?x=1", nil)
		if token != "" {
			req.AddCookie(&http.Cookie{Name: CookieName, Value: token})
			req.AddCookie(&http.Cookie{Name: "grafana_session", Value: "g1"})
		}
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		resp, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}

	if c := send("GET", "", nil); c != 401 || got != nil {
		t.Fatalf("no cookie: %d forwarded=%v", c, got != nil)
	}
	if c := send("GET", "bogus", nil); c != 401 || got != nil {
		t.Fatalf("bad cookie: %d", c)
	}
	admin, _ := login(t, srv, "admin@example.com")
	if c := send("GET", admin, map[string]string{"Authorization": "Bearer x"}); c != 401 || got != nil {
		t.Fatalf("authorization header: %d", c)
	}
	if c := send("POST", admin, map[string]string{"Sec-Fetch-Site": "cross-site"}); c != 403 || got != nil {
		t.Fatalf("cross-site post: %d", c)
	}
	if c := send("GET", admin, map[string]string{"Sec-Fetch-Site": "cross-site"}); c != 418 {
		t.Fatalf("cross-site get (navigation) should pass: %d", c)
	}
	if c := send("POST", admin, map[string]string{"Sec-Fetch-Site": "same-origin", "X-Webauth-User": "evil@example.com", "X-WEBAUTH-ROLE": "Admin"}); c != 418 {
		t.Fatalf("admin post: %d", c)
	}
	if got.URL.Path != "/grafana/api/user" || got.URL.RawQuery != "x=1" {
		t.Errorf("path not kept: %s?%s", got.URL.Path, got.URL.RawQuery)
	}
	if u, r := got.Header.Values("X-Webauth-User"), got.Header.Values("X-Webauth-Role"); len(u) != 1 || u[0] != "admin@example.com" || len(r) != 1 || r[0] != "Editor" {
		t.Errorf("admin headers: user=%v role=%v", u, r)
	}
	if _, err := got.Cookie(CookieName); err == nil {
		t.Error("machiotd session cookie forwarded to Grafana")
	}
	if c, err := got.Cookie("grafana_session"); err != nil || c.Value != "g1" {
		t.Errorf("grafana cookie lost: %v", err)
	}
	if got.Host != req0Host(srv) {
		t.Errorf("Host = %q, want the machiotd host %q", got.Host, req0Host(srv))
	}
	if c := send("GET", admin, map[string]string{"Connection": "X-Webauth-Role, X-Webauth-User"}); c != 418 || got.Header.Get("X-Webauth-Role") != "Editor" || got.Header.Get("X-Webauth-User") != "admin@example.com" {
		t.Fatalf("Connection hop-by-hop strip: %d %v", c, got.Header)
	}
	op, _ := login(t, srv, "op@example.com")
	if c := send("GET", op, nil); c != 418 || got.Header.Get("X-Webauth-Role") != "Viewer" {
		t.Fatalf("operator: %d role=%q", c, got.Header.Get("X-Webauth-Role"))
	}
	s.Require2FA = true
	if c := send("GET", op, nil); c != 403 || got != nil {
		t.Fatalf("2fa setup required: %d", c)
	}
}

func req0Host(srv *httptest.Server) string {
	u, _ := url.Parse(srv.URL)
	return u.Host
}
