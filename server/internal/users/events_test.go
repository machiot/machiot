package users

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/machiot/machiot/server/internal/audit"
)

func TestLoginEvents(t *testing.T) {
	ctx := context.Background()
	s, org := testService(t)
	s.Events = audit.New(s.pool, slog.New(slog.DiscardHandler))
	u, err := s.Add(ctx, org, "ev@example.com", pw, Viewer)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Login(ctx, "ev@example.com", pw+"x", ""); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("wrong password: %v", err)
	}
	if _, _, err := s.Login(ctx, "nobody@example.com", pw, ""); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("unknown email: %v", err)
	}
	if _, _, err := s.Login(ctx, "ev@example.com", pw, ""); err != nil {
		t.Fatal(err)
	}
	evs, err := s.Events.List(ctx, org, "", 3) // the two login events, then user_added
	if err != nil {
		t.Fatal(err)
	}
	// Newest first; the unknown email left no row (it has no organisation).
	if len(evs) != 3 || evs[0].Kind != audit.LoginSucceeded || evs[1].Kind != audit.LoginFailed || evs[2].Kind != audit.UserAdded {
		t.Fatalf("events: %+v", evs)
	}
	if evs[1].ActorID != u.ID || evs[1].Detail != "password" || evs[0].ActorID != u.ID {
		t.Fatalf("event fields: %+v", evs)
	}
}

// A page that is exactly full has no next: next only means more rows exist.
func TestEventsNextOnlyWhenMore(t *testing.T) {
	ctx := context.Background()
	s, org := testService(t)
	s.Events = audit.New(s.pool, slog.New(slog.DiscardHandler))
	for _, email := range []string{"a@example.com", "b@example.com", "c@example.com"} {
		if _, err := s.Add(ctx, org, email, pw, Viewer); err != nil {
			t.Fatal(err)
		}
	}
	page := func(query string) map[string]any {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/security-events"+query, nil)
		req = req.WithContext(context.WithValue(req.Context(), ctxKey{}, Session{User: User{OrgID: org}}))
		rec := httptest.NewRecorder()
		EventsHandler(s.Events).ServeHTTP(rec, req)
		var m map[string]any
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &m) != nil {
			t.Fatalf("%s: status %d %s", query, rec.Code, rec.Body)
		}
		return m
	}
	if m := page("?limit=3"); len(m["events"].([]any)) != 3 || m["next"] != "" {
		t.Fatalf("exactly full page: events %d next %q, want 3 and no next", len(m["events"].([]any)), m["next"])
	}
	if m := page("?limit=2"); len(m["events"].([]any)) != 2 || m["next"] == "" {
		t.Fatalf("short page: %v, want 2 events and a next", m)
	}
}
