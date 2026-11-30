package users

import (
	"context"
	"errors"
	"log/slog"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/machiot/machiot/server/internal/audit"
	"github.com/machiot/machiot/server/internal/store"
)

func TestManageUsers(t *testing.T) {
	ctx := context.Background()
	s, org := testService(t)
	s.Events = audit.New(s.pool, slog.New(slog.DiscardHandler))
	add := func(email string, r Role) User {
		t.Helper()
		u, err := s.Add(ctx, org, email, pw, r)
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	owner, admin, op := add("owner@example.com", Owner), add("admin@example.com", Admin), add("op@example.com", Operator)
	as := func(u User) Session { return Session{User: u} }

	list, err := s.List(ctx, org)
	if err != nil || len(list) != 3 || list[0].ID != owner.ID || list[2].ID != op.ID {
		t.Fatalf("List = %v, %v", list, err)
	}
	if list, err := s.List(ctx, "other-org"); err != nil || list == nil || len(list) != 0 {
		t.Fatalf("List of another org = %v, %v; want empty, not nil", list, err)
	}

	for _, c := range []struct {
		name  string
		actor User
		id    string
		role  Role
		want  error
	}{
		{"yourself", admin, admin.ID, Viewer, ErrNotAllowed},
		{"operator acting", op, admin.ID, Viewer, ErrNotAllowed},
		{"admin on the owner", admin, owner.ID, Admin, ErrNotAllowed},
		{"admin giving owner", admin, op.ID, Owner, ErrNotAllowed},
		{"missing user", admin, "01NOSUCHUSER00000000000000", Viewer, ErrNoUser},
		{"actor in another org", User{ID: admin.ID, OrgID: "other-org", Role: Admin}, op.ID, Viewer, ErrNoUser},
		{"unknown role", admin, op.ID, "root", ErrInvalidRole},
	} {
		if _, err := s.SetRole(ctx, as(c.actor), c.id, c.role); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", c.name, err, c.want)
		}
	}

	if u, err := s.SetRole(ctx, as(admin), op.ID, Admin); err != nil || u.Role != Admin {
		t.Fatalf("admin promotes operator: %+v, %v", u, err)
	}
	if _, err := s.SetRole(ctx, as(admin), op.ID, Admin); err != nil {
		t.Fatalf("same role again: %v", err)
	}
	if _, err := s.SetRole(ctx, as(owner), admin.ID, Owner); err != nil {
		t.Fatalf("transfer: %v", err)
	}
	roles := map[string]Role{}
	list, _ = s.List(ctx, org)
	for _, u := range list {
		roles[u.ID] = u.Role
	}
	if roles[owner.ID] != Admin || roles[admin.ID] != Owner {
		t.Fatalf("after transfer: %v", roles)
	}

	// The session still says admin, but the rules read the row: now owner.
	if err := s.Delete(ctx, as(admin), owner.ID); err != nil {
		t.Fatalf("new owner deletes the old one: %v", err)
	}
	if err := s.Delete(ctx, as(admin), owner.ID); !errors.Is(err, ErrNoUser) {
		t.Fatalf("delete twice: %v, want ErrNoUser", err)
	}
	if err := s.Delete(ctx, as(admin), admin.ID); !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("delete yourself: %v, want ErrNotAllowed", err)
	}

	sysExec(t, s, `UPDATE users SET totp_enabled = true, totp_secret = decode('01', 'hex'), totp_last_step = 5 WHERE id = $1`, op.ID)
	if u, err := s.ResetTOTP(ctx, org, " OP@example.com "); err != nil || u.ID != op.ID || u.TOTPEnabled {
		t.Fatalf("ResetTOTP = %+v, %v", u, err)
	}
	var cleared bool
	if err := store.System(ctx, s.pool, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT totp_secret IS NULL AND totp_last_step = 0 FROM users WHERE id = $1`, op.ID).Scan(&cleared)
	}); err != nil || !cleared {
		t.Fatalf("TOTP columns not cleared: %v %v", cleared, err)
	}
	if _, err := s.ResetTOTP(ctx, org, "nobody@example.com"); !errors.Is(err, ErrNoUser) {
		t.Fatalf("ResetTOTP unknown: %v, want ErrNoUser", err)
	}

	evs, err := s.Events.List(ctx, org, "", audit.MaxPage)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for _, e := range evs {
		got[e.Kind+" "+e.SubjectID+" "+e.Detail]++
	}
	for _, want := range []string{
		"user_added " + op.ID + " operator",
		"role_changed " + op.ID + " operator->admin",
		"role_changed " + admin.ID + " admin->owner",
		"role_changed " + owner.ID + " owner->admin",
		"user_deleted " + owner.ID + " admin",
		"totp_disabled " + op.ID + " reset",
	} {
		if got[want] != 1 {
			t.Errorf("event %q recorded %d times, want 1; all: %v", want, got[want], got)
		}
	}
}
