package devices

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/machiot/machiot/server/internal/audit"
	"github.com/machiot/machiot/server/internal/live"
	"github.com/machiot/machiot/server/internal/orgs"
	"github.com/machiot/machiot/server/internal/store"
	"github.com/machiot/machiot/server/internal/store/storetest"
)

var ctx = context.Background()

// newService returns a registry on a fresh database and the default org's ID.
func newService(t *testing.T) (*Service, string) {
	t.Helper()
	pool := storetest.New(t)
	org, err := orgs.EnsureDefault(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	return NewService(pool, 15*time.Minute), org.ID
}

func mustToken(t *testing.T, s *Service, org, board, name string) Token {
	t.Helper()
	tok, err := s.CreateToken(ctx, org, board, name)
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func mustProvision(t *testing.T, s *Service, org, name string) Provisioned {
	t.Helper()
	p, err := s.Provision(ctx, mustToken(t, s, org, "esp32-devkit", name).Value, "esp32-devkit", "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestProvisionHappyPath(t *testing.T) {
	s, org := newService(t)
	tok := mustToken(t, s, org, "esp32-devkit", "lab-1")
	if len(tok.Value) != 43 {
		t.Fatalf("token %q is not 43 base64url characters", tok.Value)
	}
	if d := time.Until(tok.ExpiresAt); d < 14*time.Minute || d > 15*time.Minute {
		t.Fatalf("token expires in %v, want about 15m", d)
	}
	p, err := s.Provision(ctx, tok.Value, "esp32-devkit", "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	if p.OrgID != org || len(p.DeviceID) != 26 || len(p.Secret) != 43 {
		t.Fatalf("unexpected result %+v", p)
	}
	d, err := s.Authenticate(ctx, p.DeviceID, p.Secret)
	if err != nil {
		t.Fatal(err)
	}
	if d.Name != "lab-1" || d.Board != "esp32-devkit" || d.FWVersion != "1.0.0" || d.Status != "active" || d.OrgID != org {
		t.Fatalf("unexpected device %+v", d)
	}
}

func TestTokenIsSingleUse(t *testing.T) {
	s, org := newService(t)
	tok := mustToken(t, s, org, "esp32-devkit", "")
	if _, err := s.Provision(ctx, tok.Value, "esp32-devkit", "1.0.0"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Provision(ctx, tok.Value, "esp32-devkit", "1.0.0"); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("reuse: got %v, want ErrInvalidToken", err)
	}
}

func TestExpiredTokenIsRejected(t *testing.T) {
	s, org := newService(t)
	tok := mustToken(t, s, org, "esp32-devkit", "")
	s.now = func() time.Time { return time.Now().Add(16 * time.Minute) }
	if _, err := s.Provision(ctx, tok.Value, "esp32-devkit", "1.0.0"); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("got %v, want ErrInvalidToken", err)
	}
}

func TestUnknownTokenIsRejected(t *testing.T) {
	s, _ := newService(t)
	if _, err := s.Provision(ctx, "not-a-real-token", "esp32-devkit", "1.0.0"); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("got %v, want ErrInvalidToken", err)
	}
}

func TestUnknownBoard(t *testing.T) {
	s, org := newService(t)
	if _, err := s.CreateToken(ctx, org, "no-such-board", ""); !errors.Is(err, ErrUnknownBoard) {
		t.Fatalf("CreateToken: got %v, want ErrUnknownBoard", err)
	}
	tok := mustToken(t, s, org, "esp32-devkit", "")
	if _, err := s.Provision(ctx, tok.Value, "no-such-board", "1.0.0"); !errors.Is(err, ErrUnknownBoard) {
		t.Fatalf("Provision: got %v, want ErrUnknownBoard", err)
	}
}

func TestBoardMismatchLeavesTokenUsable(t *testing.T) {
	s, org := newService(t)
	tok := mustToken(t, s, org, "esp32-devkit", "")
	if _, err := s.Provision(ctx, tok.Value, "esp8266-nodemcu", "1.0.0"); !errors.Is(err, ErrBoardMismatch) {
		t.Fatalf("got %v, want ErrBoardMismatch", err)
	}
	if _, err := s.Provision(ctx, tok.Value, "esp32-devkit", "1.0.0"); err != nil {
		t.Fatalf("token must still work after a mismatch: %v", err)
	}
}

func TestNameDefaultsToDeviceID(t *testing.T) {
	s, org := newService(t)
	p := mustProvision(t, s, org, "")
	d, err := s.Authenticate(ctx, p.DeviceID, p.Secret)
	if err != nil {
		t.Fatal(err)
	}
	if d.Name != p.DeviceID {
		t.Fatalf("name = %q, want the device id", d.Name)
	}
}

func TestAuthenticateRejects(t *testing.T) {
	s, org := newService(t)
	p := mustProvision(t, s, org, "")
	if _, err := s.Authenticate(ctx, p.DeviceID, "wrong"); !errors.Is(err, ErrUnauthorized) {
		t.Errorf("wrong secret: got %v", err)
	}
	if _, err := s.Authenticate(ctx, "01JC6Z7Q8M2W3X4Y5Z6A7B8C9D", p.Secret); !errors.Is(err, ErrUnauthorized) {
		t.Errorf("unknown device: got %v", err)
	}
	if err := s.Revoke(ctx, org, p.DeviceID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Authenticate(ctx, p.DeviceID, p.Secret); !errors.Is(err, ErrUnauthorized) {
		t.Errorf("revoked device: got %v", err)
	}
}

func TestListAndRevokeAreOrgScoped(t *testing.T) {
	s, org := newService(t)
	a := mustProvision(t, s, org, "a")
	b := mustProvision(t, s, org, "b")
	list, err := s.List(ctx, org)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].ID != a.DeviceID || list[1].ID != b.DeviceID {
		t.Fatalf("list = %+v, want a then b", list)
	}
	if err := s.Revoke(ctx, org, "01JC6Z7Q8M2W3X4Y5Z6A7B8C9D"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("revoke unknown: got %v", err)
	}

	err = store.System(ctx, s.pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO orgs (id, name) VALUES ('other', 'Other')`)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if other, err := s.List(ctx, "other"); err != nil || len(other) != 0 {
		t.Fatalf("other org sees %d devices (err %v), want 0", len(other), err)
	}
	if err := s.Revoke(ctx, "other", a.DeviceID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("revoking another org's device: got %v, want ErrNotFound", err)
	}

	if err := s.Revoke(ctx, org, a.DeviceID); err != nil {
		t.Fatal(err)
	}
	list, _ = s.List(ctx, org)
	if list[0].Status != "revoked" || list[1].Status != "active" {
		t.Fatalf("statuses = %s, %s", list[0].Status, list[1].Status)
	}
}

func TestMarkOnlineRefusesRevoked(t *testing.T) {
	s, org := newService(t)
	p := mustProvision(t, s, org, "")
	if err := s.Revoke(ctx, org, p.DeviceID); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkOnline(ctx, org, p.DeviceID, "1.2.0", 1, nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("MarkOnline on revoked device: got %v, want ErrNotFound", err)
	}
	if list, _ := s.List(ctx, org); list[0].Online {
		t.Fatal("revoked device was marked online")
	}
}

func TestPresence(t *testing.T) {
	s, org := newService(t)
	p := mustProvision(t, s, org, "")
	if err := s.MarkOnline(ctx, org, p.DeviceID, "1.2.0", 1, nil); err != nil {
		t.Fatal(err)
	}
	d, err := s.Authenticate(ctx, p.DeviceID, p.Secret)
	if err != nil {
		t.Fatal(err)
	}
	if !d.Online || d.FWVersion != "1.2.0" || d.LastSeen == nil {
		t.Fatalf("after MarkOnline: %+v", d)
	}
	if err := s.MarkOffline(ctx, org, p.DeviceID); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.List(ctx, org); list[0].Online {
		t.Fatal("still online after MarkOffline")
	}
	if err := s.MarkOnline(ctx, "other-org", p.DeviceID, "1.2.0", 1, nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("MarkOnline in another org: got %v, want ErrNotFound", err)
	}
	if err := s.MarkOnline(ctx, org, p.DeviceID, "1.2.0", 1, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkAllOffline(ctx); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.List(ctx, org); list[0].Online {
		t.Fatal("still online after MarkAllOffline")
	}
}

func TestRevokeNotifies(t *testing.T) {
	s, org := newService(t)
	p := mustProvision(t, s, org, "")
	lctx, cancel := context.WithCancel(ctx)
	defer cancel()
	got := make(chan string, 1)
	wait, err := store.Listen(lctx, s.pool, RevokedChannel, func(id string) {
		select {
		case got <- id:
		default:
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	defer wait()
	defer cancel()
	if err := s.Revoke(ctx, org, p.DeviceID); err != nil {
		t.Fatal(err)
	}
	select {
	case id := <-got:
		if id != p.DeviceID {
			t.Fatalf("notified %q, want %q", id, p.DeviceID)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no revocation notification")
	}
}

func TestGet(t *testing.T) {
	s, org := newService(t)
	p := mustProvision(t, s, org, "lab-1")
	d, err := s.Get(ctx, org, p.DeviceID)
	if err != nil {
		t.Fatal(err)
	}
	if d.ID != p.DeviceID || d.Name != "lab-1" || d.Board != "esp32-devkit" || d.Status != "active" {
		t.Fatalf("Get = %+v", d)
	}
	if _, err := s.Get(ctx, org, "01NOSUCHDEVICE0000000000000"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing device: %v, want ErrNotFound", err)
	}
	if _, err := s.Get(ctx, "other-org", p.DeviceID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("other org: %v, want ErrNotFound", err)
	}
}

func TestRename(t *testing.T) {
	s, org := newService(t)
	s.Events = audit.New(s.pool, slog.New(slog.DiscardHandler))
	s.Live = live.NewHub()
	ch, stop := s.Live.Subscribe(org)
	defer stop()
	p := mustProvision(t, s, org, "lamp")

	d, err := s.Rename(ctx, org, p.DeviceID, "Porch lamp")
	if err != nil || d.Name != "Porch lamp" || d.ID != p.DeviceID {
		t.Fatalf("rename = %+v, %v", d, err)
	}
	select {
	case e := <-ch:
		if e.Type != live.TypeDevice || e.DeviceID != p.DeviceID {
			t.Fatalf("event %+v", e)
		}
	case <-time.After(time.Second):
		t.Fatal("no live event for the rename")
	}
	evs, _ := s.Events.List(ctx, org, "", 10)
	if len(evs) != 2 || evs[0].Kind != audit.DeviceRenamed || evs[0].Detail != "lamp->Porch lamp" {
		t.Fatalf("events: %+v", evs)
	}

	// The same name again changes nothing: no audit event, no live event.
	if _, err := s.Rename(ctx, org, p.DeviceID, "Porch lamp"); err != nil {
		t.Fatal(err)
	}
	if evs, _ := s.Events.List(ctx, org, "", 10); len(evs) != 2 {
		t.Fatalf("a no-op rename was recorded: %+v", evs)
	}
	select {
	case e := <-ch:
		t.Fatalf("a no-op rename published %+v", e)
	default:
	}

	if _, err := s.Rename(ctx, org, "01JC6Z7Q8M2W3X4Y5Z6A7B8C9D", "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("rename unknown: got %v, want ErrNotFound", err)
	}
	if err := store.System(ctx, s.pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO orgs (id, name) VALUES ('other', 'Other')`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Rename(ctx, "other", p.DeviceID, "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("renaming another org's device: got %v, want ErrNotFound", err)
	}
}

func TestDeviceEvents(t *testing.T) {
	s, org := newService(t)
	s.Events = audit.New(s.pool, slog.New(slog.DiscardHandler))
	p := mustProvision(t, s, org, "lamp")
	if err := s.Revoke(audit.WithActor(ctx, "u1"), org, p.DeviceID); err != nil {
		t.Fatal(err)
	}
	evs, err := s.Events.List(ctx, org, "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) != 2 || evs[0].Kind != audit.DeviceRevoked || evs[1].Kind != audit.DeviceProvisioned {
		t.Fatalf("events: %+v", evs)
	}
	if evs[0].SubjectID != p.DeviceID || evs[0].ActorID != "u1" || evs[1].SubjectID != p.DeviceID || evs[1].ActorID != "" {
		t.Fatalf("event fields: %+v", evs)
	}
	// A failed revoke records nothing.
	if err := s.Revoke(ctx, org, p.DeviceID+"x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("revoke unknown: %v", err)
	}
	if evs, _ := s.Events.List(ctx, org, "", 10); len(evs) != 2 {
		t.Fatalf("events after failed revoke: %d", len(evs))
	}
}

// Revoking a revoked device succeeds quietly: one event, one notification.
func TestRevokeTwice(t *testing.T) {
	s, org := newService(t)
	s.Events = audit.New(s.pool, slog.New(slog.DiscardHandler))
	p := mustProvision(t, s, org, "")
	lctx, cancel := context.WithCancel(ctx)
	defer cancel()
	got := make(chan string, 10)
	wait, err := store.Listen(lctx, s.pool, RevokedChannel, func(id string) { got <- id })
	if err != nil {
		t.Fatal(err)
	}
	defer wait()
	defer cancel()
	if err := s.Revoke(ctx, org, p.DeviceID); err != nil {
		t.Fatal(err)
	}
	if err := s.Revoke(ctx, org, p.DeviceID); err != nil {
		t.Fatalf("second revoke: %v", err)
	}
	evs, err := s.Events.List(ctx, org, "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) != 2 || evs[0].Kind != audit.DeviceRevoked {
		t.Fatalf("events after two revokes: %+v", evs)
	}
	select {
	case <-got:
	case <-time.After(5 * time.Second):
		t.Fatal("no revocation notification")
	}
	select {
	case id := <-got:
		t.Fatalf("second revoke notified %q", id)
	case <-time.After(300 * time.Millisecond):
	}
}
