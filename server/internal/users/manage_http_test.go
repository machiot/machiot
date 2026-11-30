package users

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
)

func TestUserRoutes(t *testing.T) {
	ctx := context.Background()
	s, org := testService(t)
	for email, role := range map[string]Role{"owner@example.com": Owner, "viewer@example.com": Viewer} {
		if _, err := s.Add(ctx, org, email, pw, role); err != nil {
			t.Fatal(err)
		}
	}
	r := chi.NewRouter()
	r.Method("POST", "/login", LoginHandler(s, false, slog.New(slog.DiscardHandler)))
	for _, rt := range manageRoutes(s) {
		r.Method(rt.Method, rt.Pattern, rt.Handler)
	}
	srv := httptest.NewServer(r)
	defer srv.Close()
	ot, oc := login(t, srv, "owner@example.com")
	vt, vc := login(t, srv, "viewer@example.com")

	if res := call(t, srv, "GET", "/api/v1/users", vt, vc, ""); res.status != http.StatusForbidden {
		t.Fatalf("viewer list: %d, want 403", res.status)
	}
	res := call(t, srv, "GET", "/api/v1/users", ot, "", "")
	if list, _ := res.body["users"].([]any); res.status != http.StatusOK || len(list) != 2 {
		t.Fatalf("list: %d %v", res.status, res.body)
	}

	body := `{"email":"op@example.com","password":"` + pw + `","role":"operator"}`
	if res := call(t, srv, "POST", "/api/v1/users", ot, "", body); res.status != http.StatusForbidden || res.body["code"] != "csrf_failed" {
		t.Fatalf("add without CSRF: %d %v", res.status, res.body)
	}
	res = call(t, srv, "POST", "/api/v1/users", ot, oc, body)
	if res.status != http.StatusCreated || res.body["email"] != "op@example.com" || res.body["role"] != "operator" {
		t.Fatalf("add: %d %v", res.status, res.body)
	}
	opID := res.body["id"].(string)
	for b, want := range map[string]string{
		body: "email_taken",
		`{"email":"x@example.com","password":"` + pw + `","role":"owner"}`: "owner_exists",
		`{"email":"x@example.com","password":"short","role":"viewer"}`:     "weak_password",
		`{"email":"not an email","password":"` + pw + `","role":"viewer"}`: "invalid_email",
		`{"email":"x@example.com","password":"` + pw + `","role":"root"}`:  "invalid_role",
		`{"email":"x@example.com","password":"` + pw + `","org_id":"y"}`:   "invalid_request",
	} {
		if res := call(t, srv, "POST", "/api/v1/users", ot, oc, b); res.body["code"] != want {
			t.Errorf("add %s: %d %v, want %s", b, res.status, res.body, want)
		}
	}

	if res := call(t, srv, "PATCH", "/api/v1/users/"+opID, ot, oc, `{"role":"admin"}`); res.status != http.StatusOK || res.body["role"] != "admin" {
		t.Fatalf("set role: %d %v", res.status, res.body)
	}
	opT, _ := login(t, srv, "op@example.com")
	if res := call(t, srv, "GET", "/api/v1/users", opT, "", ""); res.status != http.StatusOK {
		t.Fatalf("admin list: %d %v", res.status, res.body)
	}
	if res := call(t, srv, "PATCH", "/api/v1/users/"+opID, ot, oc, `{"role":"viewer"}`); res.status != http.StatusOK || res.body["role"] != "viewer" {
		t.Fatalf("demote op: %d %v", res.status, res.body)
	}
	// Demotion is immediate: the old session no longer passes Admin.
	if res := call(t, srv, "GET", "/api/v1/users", opT, "", ""); res.status != http.StatusForbidden {
		t.Fatalf("demoted session list: %d, want 403", res.status)
	}
	if res := call(t, srv, "PATCH", "/api/v1/users/"+opID, ot, oc, `{"role":"admin"}`); res.status != http.StatusOK {
		t.Fatalf("re-promote op: %d %v", res.status, res.body)
	}
	ids := map[string]string{} // email -> ID
	for _, u := range call(t, srv, "GET", "/api/v1/users", ot, "", "").body["users"].([]any) {
		m := u.(map[string]any)
		ids[m["email"].(string)] = m["id"].(string)
	}
	if res := call(t, srv, "PATCH", "/api/v1/users/"+ids["owner@example.com"], ot, oc, `{"role":"viewer"}`); res.status != http.StatusForbidden || res.body["code"] != "forbidden" {
		t.Fatalf("own role: %d %v", res.status, res.body)
	}
	if res := call(t, srv, "PATCH", "/api/v1/users/01NOSUCHUSER00000000000000", ot, oc, `{"role":"viewer"}`); res.status != http.StatusNotFound {
		t.Fatalf("missing user: %d, want 404", res.status)
	}

	// Deleting the viewer ends their session at once (ON DELETE CASCADE).
	viewerID := ids["viewer@example.com"]
	if res := call(t, srv, "DELETE", "/api/v1/users/"+viewerID, ot, oc, ""); res.status != http.StatusNoContent {
		t.Fatalf("delete: %d %v", res.status, res.body)
	}
	if res := call(t, srv, "GET", "/api/v1/users", vt, "", ""); res.status != http.StatusUnauthorized {
		t.Fatalf("deleted user's session: %d, want 401", res.status)
	}
	if res := call(t, srv, "DELETE", "/api/v1/users/"+viewerID, ot, oc, ""); res.status != http.StatusNotFound {
		t.Fatalf("delete twice: %d, want 404", res.status)
	}
}
