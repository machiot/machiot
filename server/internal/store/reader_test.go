package store_test

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/machiot/machiot/server/internal/store/storetest"
)

// TestReaderBoundToOneOrg proves iotd_reader (Grafana's datasource) sees only
// the organisation iotd_bind_reader bound it to, even after it sets
// app.org_id itself, and cannot rebind itself.
func TestReaderBoundToOneOrg(t *testing.T) {
	ctx := context.Background()
	pool := storetest.New(t)
	for _, k := range []string{"orgs", "devices", "pins", "telemetry"} {
		if _, err := pool.Exec(ctx, seeds[k]); err != nil {
			t.Fatalf("seed %s: %v", k, err)
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO pins (org_id, device_id, pin) VALUES ('org-b', 'dev-b', 4);
		INSERT INTO telemetry (org_id, device_id, ts, key, value) VALUES ('org-b', 'dev-b', '2000-01-15', 'adc.34', 2)`); err != nil {
		t.Fatalf("seed org-b: %v", err)
	}
	asReader := func(org, sql string) (n int64, err error) {
		err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, "SET LOCAL ROLE iotd_reader"); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, "SELECT set_config('app.org_id', $1, true)", org); err != nil {
				return err
			}
			return tx.QueryRow(ctx, sql).Scan(&n)
		})
		return n, err
	}
	const rows = `SELECT (SELECT count(*) FROM telemetry) + (SELECT count(*) FROM pins) + (SELECT count(*) FROM devices)`
	count := func(org string) int64 {
		t.Helper()
		n, err := asReader(org, rows)
		if err != nil {
			t.Fatalf("reader with app.org_id %s: %v", org, err)
		}
		return n
	}

	if n := count(orgA); n != 0 {
		t.Fatalf("unbound reader sees %d rows, want 0", n)
	}
	if _, err := pool.Exec(ctx, "CALL iotd_bind_reader('org-a')"); err != nil {
		t.Fatalf("bind: %v", err)
	}
	if n := count(orgA); n != 3 {
		t.Fatalf("reader bound to org-a sees %d rows, want 3 (one telemetry row, pin, device)", n)
	}
	if n := count(orgB); n != 0 {
		t.Fatalf("reader bound to org-a with app.org_id = org-b sees %d rows, want 0", n)
	}
	for _, sql := range []string{
		"CALL iotd_bind_reader('org-b')",
		"CREATE OR REPLACE FUNCTION iotd_reader_org() RETURNS text LANGUAGE sql STABLE AS $$ SELECT 'org-b'::text $$",
		"INSERT INTO telemetry (org_id, device_id, ts, key, value) VALUES ('org-a', 'dev-a', '2000-01-16', 'x', 1)",
	} {
		err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, "SET LOCAL ROLE iotd_reader"); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, sql)
			return err
		})
		if err == nil {
			t.Errorf("reader may run %q", sql)
		} else if !strings.Contains(err.Error(), "permission denied") && !strings.Contains(err.Error(), "must be owner") {
			t.Errorf("%q: %v, want permission denied or must be owner", sql, err)
		}
	}
}
