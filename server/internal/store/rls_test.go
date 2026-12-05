package store_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/machiot/machiot/server/internal/store"
	"github.com/machiot/machiot/server/internal/store/storetest"
)

// TestTenantTablesHaveRLS fails for a tenant table that a migration added
// without row security enabled, its org_isolation policy, or a SELECT grant
// to iotd_rls.
func TestTenantTablesHaveRLS(t *testing.T) {
	pool := storetest.New(t)
	tables := storetest.TenantTables(t, pool)
	for _, must := range []string{"orgs", "devices", "users", "security_events", "telemetry", "telemetry_keys", "alerts", "firmware", "ota_rollouts", "ota_jobs", "device_i2c", "device_i2c_devices"} {
		if !slices.Contains(tables, must) {
			t.Fatalf("TenantTables = %v, missing %s", tables, must)
		}
	}
	for _, tbl := range tables {
		var rls, force, policy, system, grant bool
		err := pool.QueryRow(context.Background(), `
			SELECT c.relrowsecurity, c.relforcerowsecurity,
			       EXISTS (SELECT 1 FROM pg_policy p WHERE p.polrelid = c.oid AND p.polname = 'org_isolation'
			               AND p.polqual IS NOT NULL AND p.polwithcheck IS NOT NULL),
			       EXISTS (SELECT 1 FROM pg_policy p WHERE p.polrelid = c.oid AND p.polname = 'system_access'),
			       has_table_privilege($2, c.oid, 'SELECT')
			FROM pg_class c WHERE c.oid = $1::text::regclass`, tbl, store.RLSRole).Scan(&rls, &force, &policy, &system, &grant)
		if err != nil {
			t.Fatalf("%s: %v", tbl, err)
		}
		if !rls || !force || !policy || !system || !grant {
			t.Errorf("%s: row security %v, forced %v, org_isolation %v, system_access %v, SELECT for %s %v; want all true",
				tbl, rls, force, policy, system, store.RLSRole, grant)
		}
	}
}

const orgA, orgB = "org-a", "org-b"

// seeds holds one row of organisation a for every tenant table, inserted
// without RLS. A new tenant table needs a row here, or TestRLSCrossOrg fails.
var seeds = map[string]string{
	"orgs":                `INSERT INTO orgs (id, name) VALUES ('org-a', 'A'), ('org-b', 'B')`,
	"devices":             `INSERT INTO devices (id, org_id, name, board_profile, secret_hash) VALUES ('dev-a', 'org-a', 'a', 'esp32-devkit', '\x00'), ('dev-b', 'org-b', 'b', 'esp32-devkit', '\x00')`,
	"provisioning_tokens": `INSERT INTO provisioning_tokens (token_hash, org_id, board_profile, name, expires_at) VALUES ('\x01', 'org-a', 'esp32-devkit', 'p', now() + interval '1 hour')`,
	"pins":                `INSERT INTO pins (org_id, device_id, pin) VALUES ('org-a', 'dev-a', 2)`,
	"device_i2c":          `INSERT INTO device_i2c (org_id, device_id, sda, scl, hz) VALUES ('org-a', 'dev-a', 21, 22, 400000)`,
	"device_i2c_devices":  `INSERT INTO device_i2c_devices (org_id, device_id, addr, driver) VALUES ('org-a', 'dev-a', 60, 'ssd1306')`,
	"loops":               `INSERT INTO loops (device_id, org_id, graph) VALUES ('dev-a', 'org-a', '{}')`,
	"deploys":             `INSERT INTO deploys (id, org_id, device_id, recipe, version) VALUES ('dep-a', 'org-a', 'dev-a', '{}', '1.0.0')`,
		"panels":              `INSERT INTO panels (id, org_id, name, doc) VALUES ('pan-a', 'org-a', 'a', '{"widgets":[]}')`,
	"loop_links":          `INSERT INTO loop_links (org_id, dst_device, remote_idx, src_device, src_kind, src_ref) VALUES ('org-a', 'dev-a', 0, 'dev-a', 'pin', '2')`,
	"commands":            `INSERT INTO commands (id, org_id, device_id, name, args, exp) VALUES ('cmd-a', 'org-a', 'dev-a', 'ping', '{}', now() + interval '1 hour')`,
	"users":               `INSERT INTO users (id, org_id, email, password_hash, role) VALUES ('user-a', 'org-a', 'a@example.com', 'x', 'owner')`,
	"sessions":            `INSERT INTO sessions (token_hash, user_id, org_id, csrf_token, expires_at) VALUES ('\x02', 'user-a', 'org-a', 'c', now() + interval '1 hour')`,
	"api_tokens":          `INSERT INTO api_tokens (id, org_id, user_id, name, token_hash, scopes) VALUES ('tok-a', 'org-a', 'user-a', 't', '\x03', '{devices:read}')`,
	"security_events":     `INSERT INTO security_events (id, org_id, kind) VALUES ('ev-a', 'org-a', 'login_succeeded')`,
	// The partition is created here because the telemetry job does not run in
	// this test. Exec with no arguments uses the simple protocol, so the two
	// statements run as one.
	"telemetry": `CREATE TABLE IF NOT EXISTS telemetry_seed PARTITION OF telemetry FOR VALUES FROM ('2000-01-01') TO ('2000-02-01');
		INSERT INTO telemetry (org_id, device_id, ts, key, value) VALUES ('org-a', 'dev-a', '2000-01-15', 'adc.34', 1)`,
	"telemetry_keys": `INSERT INTO telemetry_keys (org_id, device_id, key) VALUES ('org-a', 'dev-a', 'adc.34')`,
	"alerts":         `INSERT INTO alerts (id, org_id, device_id, kind, value, message) VALUES ('al-a', 'org-a', 'dev-a', 'watchdog', 1, 'seed')`,
	"firmware":       `INSERT INTO firmware (id, org_id, board, version, sha256, signature, size) VALUES ('fw-a', 'org-a', 'esp32-devkit', '1.0.0', 'aa', '\x30', 1)`,
	"ota_rollouts":   `INSERT INTO ota_rollouts (id, org_id, firmware_id) VALUES ('ro-a', 'org-a', 'fw-a')`,
	"ota_jobs":       `INSERT INTO ota_jobs (id, org_id, rollout_id, device_id, firmware_id) VALUES ('job-a', 'org-a', 'ro-a', 'dev-a', 'fw-a')`,
}

// seedOrder respects the foreign keys.
var seedOrder = []string{"orgs", "devices", "provisioning_tokens", "pins", "device_i2c", "device_i2c_devices", "loops", "loop_links", "commands", "users", "sessions", "api_tokens", "security_events", "telemetry", "telemetry_keys", "alerts", "firmware", "ota_rollouts", "ota_jobs", "deploys", "panels"}

// TestRLSCrossOrg proves Row-Level Security alone, without the org_id filter
// the services add, keeps organisation b away from a's rows on every tenant
// table: reads see nothing, UPDATE and DELETE touch nothing, and rows cannot
// be written into a.
func TestRLSCrossOrg(t *testing.T) {
	pool := storetest.New(t)
	ctx := context.Background()

	tables := storetest.TenantTables(t, pool)
	if got, want := slices.Sorted(maps.Keys(seeds)), tables; !slices.Equal(got, want) {
		t.Fatalf("seeds cover %v, tenant tables are %v: add a seed row for each new table", got, want)
	}
	if err := store.System(ctx, pool, func(tx pgx.Tx) error {
		for _, tbl := range seedOrder {
			if _, err := tx.Exec(ctx, seeds[tbl]); err != nil {
				return fmt.Errorf("seed %s: %w", tbl, err)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	before := storetest.Fingerprint(t, pool, orgA)

	for _, tbl := range tables {
		col := "org_id"
		if tbl == "orgs" {
			col = "id"
		}
		name := pgx.Identifier{tbl}.Sanitize()

		// Positive control: a sees its own row, so the queries below are right.
		if n := countIn(t, pool, orgA, fmt.Sprintf(`SELECT count(*) FROM %s WHERE %s = 'org-a'`, name, col)); n == 0 {
			t.Errorf("%s: a cannot see its own row", tbl)
		}
		if n := countIn(t, pool, orgB, fmt.Sprintf(`SELECT count(*) FROM %s WHERE %s = 'org-a'`, name, col)); n != 0 {
			t.Errorf("%s: b sees %d of a's rows", tbl, n)
		}
		for _, q := range []string{
			fmt.Sprintf(`UPDATE %s SET %s = %s WHERE %s = 'org-a'`, name, col, col, col),
			fmt.Sprintf(`DELETE FROM %s WHERE %s = 'org-a'`, name, col),
		} {
			n, err := execIn(ctx, pool, orgB, q)
			switch {
			case tbl == "security_events":
				// Append-only: the tenant role may not UPDATE or DELETE at all.
				if !isCode(err, "42501") {
					t.Errorf("%s: %q: %v, want permission denied (42501)", tbl, q, err)
				}
			case err != nil || n != 0:
				t.Errorf("%s: %q as b: %d rows, %v; want 0 rows", tbl, q, n, err)
			}
		}
	}

	// WITH CHECK: b can neither insert a row for a nor move its own row to a.
	for _, q := range []string{
		`INSERT INTO devices (id, org_id, name, board_profile, secret_hash) VALUES ('dev-x', 'org-a', 'x', 'esp32-devkit', '\x00')`,
		`UPDATE devices SET org_id = 'org-a' WHERE id = 'dev-b'`,
	} {
		if _, err := execIn(ctx, pool, orgB, q); !isCode(err, "42501") {
			t.Errorf("%q as b: %v, want a row-level security violation (42501)", q, err)
		}
	}

	after := storetest.Fingerprint(t, pool, orgA)
	for tbl, h := range before {
		if after[tbl] != h {
			t.Errorf("%s: organisation a's rows changed", tbl)
		}
	}
}

func countIn(t *testing.T, pool storetest.Pool, org, q string) int {
	t.Helper()
	var n int
	if err := store.InOrg(context.Background(), pool, org, func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), q).Scan(&n)
	}); err != nil {
		t.Fatalf("%q in %s: %v", q, org, err)
	}
	return n
}

func execIn(ctx context.Context, pool storetest.Pool, org, q string) (int64, error) {
	var n int64
	err := store.InOrg(ctx, pool, org, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, q)
		n = tag.RowsAffected()
		return err
	})
	return n, err
}

func isCode(err error, code string) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == code
}

// TestTelemetryPartitionsNotGranted: the tenant role reaches telemetry only
// through the parent, where RLS applies. A partition carries no policy of
// its own, so a grant on one would bypass isolation.
func TestTelemetryPartitionsNotGranted(t *testing.T) {
	pool := storetest.New(t)
	ctx := context.Background()
	if err := store.System(ctx, pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `CREATE TABLE telemetry_y2000m01 PARTITION OF telemetry FOR VALUES FROM ('2000-01-01') TO ('2000-02-01')`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := execIn(ctx, pool, orgA, `SELECT * FROM telemetry_y2000m01`); !isCode(err, "42501") {
		t.Errorf("tenant read of a partition: %v, want permission denied (42501)", err)
	}
	if n := countIn(t, pool, orgA, `SELECT count(*) FROM telemetry`); n != 0 {
		t.Errorf("parent: %d rows, want 0 (and no error)", n) // positive control: the parent is readable
	}
	for _, tbl := range storetest.TenantTables(t, pool) {
		if tbl == "telemetry_y2000m01" {
			t.Error("TenantTables lists a partition")
		}
	}
}

// TestOwnerIsBoundByRLS shows that FORCE binds the role that owns the tables
// once it is not a superuser: it sees no rows unless app.system is on, which
// only store.System sets. The test database user is a superuser (superusers
// ignore RLS), so a NOLOGIN role stands in for a managed-PostgreSQL owner.
func TestOwnerIsBoundByRLS(t *testing.T) {
	ctx := context.Background()
	pool := storetest.New(t)
	for _, q := range []string{
		// Roles are cluster-wide and tests run in parallel: create it once.
		`DO $$ BEGIN CREATE ROLE machiotd_owner_test NOLOGIN; EXCEPTION WHEN duplicate_object THEN NULL; END $$`,
		seeds["orgs"],
		seeds["devices"],
		`ALTER TABLE devices OWNER TO machiotd_owner_test`,
		// As if machiotd_owner_test had run the migrations (TO CURRENT_USER).
		`ALTER POLICY system_access ON devices TO machiotd_owner_test`,
	} {
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatalf("%q: %v", q, err)
		}
	}
	count := func(system bool) int {
		var n int
		err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, "SET LOCAL ROLE machiotd_owner_test"); err != nil {
				return err
			}
			if system {
				if _, err := tx.Exec(ctx, "SELECT set_config('app.system', 'on', true)"); err != nil {
					return err
				}
			}
			return tx.QueryRow(ctx, "SELECT count(*) FROM devices").Scan(&n)
		})
		if err != nil {
			t.Fatalf("count (system %v): %v", system, err)
		}
		return n
	}
	if n := count(false); n != 0 {
		t.Errorf("owner without app.system sees %d devices, want 0", n)
	}
	if n := count(true); n != 2 {
		t.Errorf("owner with app.system sees %d devices, want 2", n)
	}
}
