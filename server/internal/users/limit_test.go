package users

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/machiot/machiot/server/internal/httpserver"
)

func TestTokenFailureLimit(t *testing.T) {
	s, _ := testService(t)
	s.TokenFails = httpserver.NewLimiter(1, 2)
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	srv := httptest.NewServer(httpserver.WithClientIP(s.Allow(Viewer, ScopeDevicesRead, ok)))
	defer srv.Close()
	want := []int{http.StatusUnauthorized, http.StatusUnauthorized, http.StatusTooManyRequests}
	for i, st := range want {
		if res := bearerCall(t, srv, "GET", "/", "Bearer iot_guess"); res.status != st {
			t.Fatalf("guess %d: %d %v, want %d", i, res.status, res.body, st)
		}
	}
	// Cookie requests are not limited by token failures.
	if res := bearerCall(t, srv, "GET", "/", ""); res.status != http.StatusUnauthorized {
		t.Fatalf("no credentials: %d, want 401", res.status)
	}
}

func TestAPILimit(t *testing.T) {
	s, org := testService(t)
	s.APILimit = httpserver.NewLimiter(1, 2)
	ctx := context.Background()
	for _, email := range []string{"a@example.com", "b@example.com"} {
		if _, err := s.Add(ctx, org, email, pw, Viewer); err != nil {
			t.Fatal(err)
		}
	}
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	srv := httptest.NewServer(httpserver.WithClientIP(s.Allow(Viewer, ScopeDevicesRead, ok)))
	defer srv.Close()

	tokA, sessA, err := s.Login(ctx, "a@example.com", pw, "")
	if err != nil {
		t.Fatal(err)
	}
	tokB, _, err := s.Login(ctx, "b@example.com", pw, "")
	if err != nil {
		t.Fatal(err)
	}
	_, secret, err := s.CreateToken(ctx, sessA, "ci", []Scope{ScopeDevicesRead}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	// User A's cookie: two at once, then refused.
	for i, want := range []int{http.StatusNoContent, http.StatusNoContent, http.StatusTooManyRequests} {
		res := call(t, srv, "GET", "/", tokA, "", "")
		if res.status != want {
			t.Fatalf("A cookie request %d: %d %v, want %d", i+1, res.status, res.body, want)
		}
		if want == http.StatusTooManyRequests && res.body["code"] != "rate_limited" {
			t.Fatalf("refusal body %v, want code rate_limited", res.body)
		}
	}
	// User B and A's API token have their own buckets.
	if res := call(t, srv, "GET", "/", tokB, "", ""); res.status != http.StatusNoContent {
		t.Fatalf("B cookie: %d, want 204", res.status)
	}
	if res := bearerCall(t, srv, "GET", "/", "Bearer "+secret); res.status != http.StatusNoContent {
		t.Fatalf("A token: %d, want 204", res.status)
	}
}
