package audit

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/machiot/machiot/server/internal/orgs"
	"github.com/machiot/machiot/server/internal/store"
	"github.com/machiot/machiot/server/internal/store/storetest"
)

func TestRecordAndList(t *testing.T) {
	ctx := context.Background()
	pool := storetest.New(t)
	org, err := orgs.EnsureDefault(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.System(ctx, pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO orgs (id, name) VALUES ('other', 'Other')`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	l := New(pool, slog.New(slog.NewTextHandler(&logs, nil)))

	l.Record(ctx, Event{OrgID: org.ID, Kind: LoginFailed, ActorID: "u1", Detail: "password", IP: "192.0.2.1"})
	l.Record(WithActor(ctx, "u1"), Event{OrgID: org.ID, Kind: LoginSucceeded})
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	l.Record(cancelled, Event{OrgID: org.ID, Kind: TokenCreated, ActorID: "u1", SubjectID: "t1"})
	l.Record(ctx, Event{OrgID: "other", Kind: DeviceRevoked, SubjectID: "d9"})

	page, err := l.List(ctx, org.ID, "", 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(page) != 2 || page[0].Kind != TokenCreated || page[1].Kind != LoginSucceeded {
		t.Fatalf("first page: %+v", page)
	}
	if page[1].ActorID != "u1" {
		t.Errorf("actor from context: %q", page[1].ActorID)
	}
	rest, err := l.List(ctx, org.ID, page[1].ID, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(rest) != 1 || rest[0].Kind != LoginFailed || rest[0].IP != "192.0.2.1" || rest[0].Detail != "password" {
		t.Fatalf("second page: %+v", rest)
	}
	other, err := l.List(ctx, "other", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(other) != 1 || other[0].SubjectID != "d9" {
		t.Fatalf("other org sees: %+v", other)
	}

	// An event for a missing org fails the insert: logged, not returned.
	l.Record(ctx, Event{OrgID: "missing", Kind: LoginFailed})
	if !strings.Contains(logs.String(), "security event not recorded") {
		t.Errorf("failed insert not logged: %q", logs.String())
	}
	var nilLog *Log
	nilLog.Record(ctx, Event{OrgID: org.ID, Kind: LoginFailed}) // must not panic
}

func TestLogIsAppendOnly(t *testing.T) {
	ctx := context.Background()
	pool := storetest.New(t)
	org, err := orgs.EnsureDefault(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	New(pool, slog.New(slog.DiscardHandler)).Record(ctx, Event{OrgID: org.ID, Kind: LoginFailed})
	err = store.InOrg(ctx, pool, org.ID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `DELETE FROM security_events WHERE org_id = $1`, org.ID)
		return err
	})
	if err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Fatalf("delete as iotd_rls: %v, want permission denied", err)
	}
}
