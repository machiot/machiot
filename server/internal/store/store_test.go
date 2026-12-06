package store_test

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/machiot/machiot/server/internal/store"
	"github.com/machiot/machiot/server/internal/store/storetest"
)

func count(t *testing.T, run func(func(pgx.Tx) error) error, query string) int {
	t.Helper()
	var n int
	if err := run(func(tx pgx.Tx) error { return tx.QueryRow(context.Background(), query).Scan(&n) }); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestInOrgAppliesRowLevelSecurity(t *testing.T) {
	ctx := context.Background()
	pool := storetest.New(t)
	err := store.System(ctx, pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO orgs (id, name) VALUES ('orgA', 'A'), ('orgB', 'B');
			INSERT INTO devices (id, org_id, name, board_profile, secret_hash) VALUES
				('devA', 'orgA', 'a', 'esp32-devkit', '\x00'),
				('devB', 'orgB', 'b', 'esp32-devkit', '\x00');`)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	inA := func(fn func(pgx.Tx) error) error { return store.InOrg(ctx, pool, "orgA", fn) }
	system := func(fn func(pgx.Tx) error) error { return store.System(ctx, pool, fn) }

	if n := count(t, inA, "SELECT count(*) FROM devices"); n != 1 {
		t.Errorf("org A sees %d devices without a WHERE clause, want 1", n)
	}
	if n := count(t, inA, "SELECT count(*) FROM orgs"); n != 1 {
		t.Errorf("org A sees %d orgs, want 1", n)
	}
	if n := count(t, system, "SELECT count(*) FROM devices"); n != 2 {
		t.Errorf("system sees %d devices, want 2", n)
	}

	err = inA(func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO devices (id, org_id, name, board_profile, secret_hash)
			VALUES ('devX', 'orgB', 'x', 'esp32-devkit', '\x00')`)
		return err
	})
	if err == nil || !strings.Contains(err.Error(), "row-level security") {
		t.Fatalf("writing another org's row must be refused, got %v", err)
	}
}

func TestInOrgRequiresOrg(t *testing.T) {
	if err := store.InOrg(context.Background(), nil, "", func(pgx.Tx) error { return nil }); err == nil {
		t.Fatal("want error for empty org id")
	}
}

func TestMigrationsAreRepeatableAndReversible(t *testing.T) {
	ctx := context.Background()
	pool := storetest.New(t)
	if err := store.Migrate(ctx, pool); err != nil {
		t.Fatalf("second migrate: %v", err)
	}
	columns := func(table string, names ...string) int {
		t.Helper()
		var n int
		err := pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns
			WHERE table_name = $1 AND column_name = ANY($2)`, table, names).Scan(&n)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := columns("commands", "attempts", "sent_at"); n != 2 {
		t.Fatalf("retry columns before down = %d, want 2", n)
	}

	// 00021 (built firmware), 00022 (deploys), 00023 (compiled loops), 00024 (device caps), 00025 (loop i2c), 00026 (panels) and 00027 (loop tune) are newer still.
	for _, v := range []string{"00027", "00026", "00025", "00024", "00023", "00022", "00021"} {
		if err := store.MigrateDown(ctx, pool); err != nil {
			t.Fatalf("down %s: %v", v, err)
		}
	}
	// 00020 (i2c streams) is the newest step: undo it first.
	if err := store.MigrateDown(ctx, pool); err != nil {
		t.Fatalf("down 00020: %v", err)
	}
	// 00019 (loop relay) is next.
	if err := store.MigrateDown(ctx, pool); err != nil {
		t.Fatalf("down 00019: %v", err)
	}
	// 00018 (loops) is next.
	if err := store.MigrateDown(ctx, pool); err != nil {
		t.Fatalf("down 00018: %v", err)
	}
	// 00017 (ds3231, at24c32) and 00016 (grafana reader) are the newest steps: undo them first.
	if err := store.MigrateDown(ctx, pool); err != nil {
		t.Fatalf("down 00017: %v", err)
	}
	if err := store.MigrateDown(ctx, pool); err != nil {
		t.Fatalf("down 00016: %v", err)
	}
	// The newest step down removes 00015 (the ads1115 driver), 00014 (the hd44780 driver), then 00013 (device_i2c_devices).
	if err := store.MigrateDown(ctx, pool); err != nil {
		t.Fatalf("down 00015: %v", err)
	}
	if err := store.MigrateDown(ctx, pool); err != nil {
		t.Fatalf("down 00014: %v", err)
	}
	if err := store.MigrateDown(ctx, pool); err != nil {
		t.Fatalf("down 00013: %v", err)
	}
	// The next step down removes 00012 (device_i2c).
	if err := store.MigrateDown(ctx, pool); err != nil {
		t.Fatalf("down 00012: %v", err)
	}
	// The next step down removes 00011 (forced RLS).
	if err := store.MigrateDown(ctx, pool); err != nil {
		t.Fatalf("down 00011: %v", err)
	}
	// The next step down removes 00010 and the rollout tables.
	if err := store.MigrateDown(ctx, pool); err != nil {
		t.Fatalf("down 00010: %v", err)
	}
	// The next step down removes 00009 and the firmware table.
	if err := store.MigrateDown(ctx, pool); err != nil {
		t.Fatalf("down 00009: %v", err)
	}
	// The next step down removes 00008 and the alerts table.
	if err := store.MigrateDown(ctx, pool); err != nil {
		t.Fatalf("down 00008: %v", err)
	}
	// The next step down removes 00007 and the telemetry tables.
	if err := store.MigrateDown(ctx, pool); err != nil {
		t.Fatalf("down 00007: %v", err)
	}
	// The next step down removes 00006 and its security_events table.
	if err := store.MigrateDown(ctx, pool); err != nil {
		t.Fatalf("down 00006: %v", err)
	}
	var eventsGone bool
	if err := pool.QueryRow(ctx, `SELECT to_regclass('security_events') IS NULL`).Scan(&eventsGone); err != nil || !eventsGone {
		t.Fatalf("security_events should be gone after down 00006: gone=%v err=%v", eventsGone, err)
	}

	// The next step down removes 00005 and keeps users.
	if err := store.MigrateDown(ctx, pool); err != nil {
		t.Fatalf("down 00005: %v", err)
	}
	var tokensGone, totpGone, usersKept bool
	if err := pool.QueryRow(ctx, `SELECT to_regclass('api_tokens') IS NULL,
		NOT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_name = 'users' AND column_name LIKE 'totp_%'),
		to_regclass('users') IS NOT NULL`).Scan(&tokensGone, &totpGone, &usersKept); err != nil {
		t.Fatal(err)
	}
	if !tokensGone || !totpGone || !usersKept {
		t.Fatalf("after down 00005: api_tokens gone %v, totp columns gone %v, users kept %v", tokensGone, totpGone, usersKept)
	}

	// The next step down removes 00004 and keeps the devices tables.
	if err := store.MigrateDown(ctx, pool); err != nil {
		t.Fatalf("down 00004: %v", err)
	}
	var usersGone, devicesStill bool
	if err := pool.QueryRow(ctx, `SELECT to_regclass('users') IS NULL AND to_regclass('sessions') IS NULL,
		to_regclass('devices') IS NOT NULL`).Scan(&usersGone, &devicesStill); err != nil {
		t.Fatal(err)
	}
	if !usersGone || !devicesStill {
		t.Fatalf("after down 00004: users and sessions gone %v, devices kept %v", usersGone, devicesStill)
	}

	// One step down removes only 00003.
	if err := store.MigrateDown(ctx, pool); err != nil {
		t.Fatalf("down 00003: %v", err)
	}
	if n := columns("commands", "attempts", "sent_at"); n != 0 {
		t.Fatalf("retry columns after down 00003 = %d, want 0", n)
	}
	if n := columns("commands", "id"); n != 1 {
		t.Fatal("down 00003 removed the commands table")
	}

	// The next step removes 00002 and leaves 00001.
	if err := store.MigrateDown(ctx, pool); err != nil {
		t.Fatalf("down 00002: %v", err)
	}
	var pinsGone, commandsGone, devicesKept bool
	err := pool.QueryRow(ctx, `SELECT to_regclass('pins') IS NULL, to_regclass('commands') IS NULL,
		to_regclass('devices') IS NOT NULL`).Scan(&pinsGone, &commandsGone, &devicesKept)
	if err != nil {
		t.Fatal(err)
	}
	if !pinsGone || !commandsGone || !devicesKept || columns("devices", "online") != 0 {
		t.Fatalf("after down 00002: pins gone %v, commands gone %v, devices kept %v",
			pinsGone, commandsGone, devicesKept)
	}
	if err := store.Migrate(ctx, pool); err != nil {
		t.Fatalf("migrate after down: %v", err)
	}
}

func TestPinsAndCommandsHaveRowLevelSecurity(t *testing.T) {
	ctx := context.Background()
	pool := storetest.New(t)
	err := store.System(ctx, pool, func(tx pgx.Tx) error {
		for _, q := range []string{
			`INSERT INTO orgs (id, name) VALUES ('a', 'A'), ('b', 'B')`,
			`INSERT INTO devices (id, org_id, name, board_profile, secret_hash)
				VALUES ('da', 'a', 'da', 'esp32-devkit', '\x00'), ('db', 'b', 'db', 'esp32-devkit', '\x00')`,
			`INSERT INTO pins (org_id, device_id, pin) VALUES ('a', 'da', 2), ('b', 'db', 2)`,
			`INSERT INTO commands (id, org_id, device_id, name, args, exp)
				VALUES ('ca', 'a', 'da', 'ping', '{}', now()), ('cb', 'b', 'db', 'ping', '{}', now())`,
		} {
			if _, err := tx.Exec(ctx, q); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"pins", "commands"} {
		var n int
		err := store.InOrg(ctx, pool, "a", func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, "SELECT count(*) FROM "+table).Scan(&n)
		})
		if err != nil || n != 1 {
			t.Errorf("org a sees %d %s rows (err %v), want 1", n, table, err)
		}
	}
	var status string
	if err := pool.QueryRow(ctx, `SELECT status FROM commands WHERE id = 'ca'`).Scan(&status); err != nil || status != "pending" {
		t.Errorf("default status = %q (err %v), want pending", status, err)
	}
}

func TestConcurrentMigrationsDoNotRace(t *testing.T) {
	ctx := context.Background()
	url := storetest.URL(t)
	const n = 4
	errs := make(chan error, n)
	var wg sync.WaitGroup
	for range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			pool, err := store.Open(ctx, url, 1)
			if err != nil {
				errs <- err
				return
			}
			defer pool.Close()
			errs <- store.Migrate(ctx, pool)
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("concurrent migrate: %v", err)
		}
	}
}

func TestUsersMigration(t *testing.T) {
	ctx := context.Background()
	pool := storetest.New(t)
	err := store.System(ctx, pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO orgs (id, name) VALUES ('orgA', 'A'), ('orgB', 'B');
			INSERT INTO users (id, org_id, email, password_hash, role) VALUES
				('uA', 'orgA', 'a@example.com', 'x', 'owner'),
				('uB', 'orgB', 'b@example.com', 'x', 'viewer');
			INSERT INTO sessions (token_hash, user_id, org_id, csrf_token, expires_at) VALUES
				('\x01', 'uA', 'orgA', 'c', now() + interval '1 hour'),
				('\x02', 'uB', 'orgB', 'c', now() + interval '1 hour');`)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	inA := func(fn func(pgx.Tx) error) error { return store.InOrg(ctx, pool, "orgA", fn) }
	if n := count(t, inA, "SELECT count(*) FROM users"); n != 1 {
		t.Errorf("org A sees %d users, want 1", n)
	}
	if n := count(t, inA, "SELECT count(*) FROM sessions"); n != 1 {
		t.Errorf("org A sees %d sessions, want 1", n)
	}

	bad := map[string]string{
		"unknown role":     `INSERT INTO users (id, org_id, email, password_hash, role) VALUES ('u1', 'orgA', 'c@example.com', 'x', 'root')`,
		"email case clash": `INSERT INTO users (id, org_id, email, password_hash, role) VALUES ('u2', 'orgB', 'A@Example.com', 'x', 'viewer')`,
		"second owner":     `INSERT INTO users (id, org_id, email, password_hash, role) VALUES ('u3', 'orgA', 'd@example.com', 'x', 'owner')`,
	}
	for name, q := range bad {
		err := store.System(ctx, pool, func(tx pgx.Tx) error { _, err := tx.Exec(ctx, q); return err })
		if err == nil {
			t.Errorf("%s: insert accepted", name)
		}
	}

	// Deleting a user deletes their sessions.
	if err := store.System(ctx, pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "DELETE FROM users WHERE id = 'uA'")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	system := func(fn func(pgx.Tx) error) error { return store.System(ctx, pool, fn) }
	if n := count(t, system, "SELECT count(*) FROM sessions"); n != 1 {
		t.Errorf("%d sessions left, want 1", n)
	}

	// 00021 (built firmware), 00022 (deploys), 00023 (compiled loops), 00024 (device caps), 00025 (loop i2c), 00026 (panels) and 00027 (loop tune) are newer still.
	for _, v := range []string{"00027", "00026", "00025", "00024", "00023", "00022", "00021"} {
		if err := store.MigrateDown(ctx, pool); err != nil {
			t.Fatalf("down %s: %v", v, err)
		}
	}
	// 00020 (i2c streams) is the newest step: undo it first.
	if err := store.MigrateDown(ctx, pool); err != nil {
		t.Fatalf("down 00020: %v", err)
	}
	// 00019 (loop relay) is next.
	if err := store.MigrateDown(ctx, pool); err != nil {
		t.Fatalf("down 00019: %v", err)
	}
	// 00018 (loops) is next.
	if err := store.MigrateDown(ctx, pool); err != nil {
		t.Fatalf("down 00018: %v", err)
	}
	// 00017 (ds3231, at24c32) and 00016 (grafana reader) are the newest steps: undo them first.
	if err := store.MigrateDown(ctx, pool); err != nil {
		t.Fatalf("down 00017: %v", err)
	}
	if err := store.MigrateDown(ctx, pool); err != nil {
		t.Fatalf("down 00016: %v", err)
	}
	// 00015 (ads1115), 00014 (hd44780), 00013 (device_i2c_devices), 00012 (device_i2c) and 00011 (forced RLS) are the newest steps: undo them first.
	if err := store.MigrateDown(ctx, pool); err != nil {
		t.Fatalf("down 00015: %v", err)
	}
	if err := store.MigrateDown(ctx, pool); err != nil {
		t.Fatalf("down 00014: %v", err)
	}
	if err := store.MigrateDown(ctx, pool); err != nil {
		t.Fatalf("down 00013: %v", err)
	}
	if err := store.MigrateDown(ctx, pool); err != nil {
		t.Fatalf("down 00012: %v", err)
	}
	if err := store.MigrateDown(ctx, pool); err != nil {
		t.Fatalf("down 00011: %v", err)
	}
	if err := store.MigrateDown(ctx, pool); err != nil {
		t.Fatalf("MigrateDown 00010: %v", err)
	}
	if err := store.MigrateDown(ctx, pool); err != nil {
		t.Fatalf("MigrateDown 00009: %v", err)
	}
	if err := store.MigrateDown(ctx, pool); err != nil {
		t.Fatalf("MigrateDown 00008: %v", err)
	}
	if err := store.MigrateDown(ctx, pool); err != nil {
		t.Fatalf("MigrateDown 00007: %v", err)
	}
	if err := store.MigrateDown(ctx, pool); err != nil {
		t.Fatalf("MigrateDown 00006: %v", err)
	}
	if err := store.MigrateDown(ctx, pool); err != nil {
		t.Fatalf("MigrateDown 00005: %v", err)
	}
	if err := store.MigrateDown(ctx, pool); err != nil {
		t.Fatalf("MigrateDown 00004: %v", err)
	}
	var gone bool
	if err := pool.QueryRow(ctx, "SELECT to_regclass('users') IS NULL AND to_regclass('sessions') IS NULL").Scan(&gone); err != nil || !gone {
		t.Fatalf("users and sessions should be gone after one down: gone=%v err=%v", gone, err)
	}
	if err := store.Migrate(ctx, pool); err != nil {
		t.Fatalf("Migrate after down: %v", err)
	}
}

func TestTOTPAndTokensMigration(t *testing.T) {
	ctx := context.Background()
	pool := storetest.New(t)
	err := store.System(ctx, pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO orgs (id, name) VALUES ('orgA', 'A'), ('orgB', 'B');
			INSERT INTO users (id, org_id, email, password_hash, role) VALUES
				('uA', 'orgA', 'a@example.com', 'x', 'owner'),
				('uB', 'orgB', 'b@example.com', 'x', 'owner');
			INSERT INTO api_tokens (id, org_id, user_id, name, token_hash, scopes) VALUES
				('tA', 'orgA', 'uA', 'ci', '\x01', '{devices:read}'),
				('tB', 'orgB', 'uB', 'ci', '\x02', '{devices:read}');`)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	inA := func(fn func(pgx.Tx) error) error { return store.InOrg(ctx, pool, "orgA", fn) }
	if n := count(t, inA, "SELECT count(*) FROM api_tokens"); n != 1 {
		t.Errorf("org A sees %d tokens, want 1", n)
	}
	if n := count(t, inA, "SELECT count(*) FROM users WHERE NOT totp_enabled AND totp_secret IS NULL AND totp_last_step = 0"); n != 1 {
		t.Errorf("new user TOTP defaults: %d rows match, want 1", n)
	}

	bad := map[string]string{
		"no scopes":  `INSERT INTO api_tokens (id, org_id, user_id, name, token_hash, scopes) VALUES ('t1', 'orgA', 'uA', 'x', '\x03', '{}')`,
		"empty name": `INSERT INTO api_tokens (id, org_id, user_id, name, token_hash, scopes) VALUES ('t2', 'orgA', 'uA', '', '\x04', '{devices:read}')`,
		"same hash":  `INSERT INTO api_tokens (id, org_id, user_id, name, token_hash, scopes) VALUES ('t3', 'orgA', 'uA', 'x', '\x01', '{devices:read}')`,
	}
	for name, q := range bad {
		err := store.System(ctx, pool, func(tx pgx.Tx) error { _, err := tx.Exec(ctx, q); return err })
		if err == nil {
			t.Errorf("%s: insert accepted", name)
		}
	}

	// Deleting a user deletes their tokens.
	system := func(fn func(pgx.Tx) error) error { return store.System(ctx, pool, fn) }
	if err := system(func(tx pgx.Tx) error { _, err := tx.Exec(ctx, "DELETE FROM users WHERE id = 'uA'"); return err }); err != nil {
		t.Fatal(err)
	}
	if n := count(t, system, "SELECT count(*) FROM api_tokens"); n != 1 {
		t.Errorf("%d tokens left, want 1", n)
	}

	// 00021 (built firmware), 00022 (deploys), 00023 (compiled loops), 00024 (device caps), 00025 (loop i2c), 00026 (panels) and 00027 (loop tune) are newer still.
	for _, v := range []string{"00027", "00026", "00025", "00024", "00023", "00022", "00021"} {
		if err := store.MigrateDown(ctx, pool); err != nil {
			t.Fatalf("down %s: %v", v, err)
		}
	}
	// 00020 (i2c streams) is the newest step: undo it first.
	if err := store.MigrateDown(ctx, pool); err != nil {
		t.Fatalf("down 00020: %v", err)
	}
	// 00019 (loop relay) is next.
	if err := store.MigrateDown(ctx, pool); err != nil {
		t.Fatalf("down 00019: %v", err)
	}
	// 00018 (loops) is next.
	if err := store.MigrateDown(ctx, pool); err != nil {
		t.Fatalf("down 00018: %v", err)
	}
	// 00017 (ds3231, at24c32) and 00016 (grafana reader) are the newest steps: undo them first.
	if err := store.MigrateDown(ctx, pool); err != nil {
		t.Fatalf("down 00017: %v", err)
	}
	if err := store.MigrateDown(ctx, pool); err != nil {
		t.Fatalf("down 00016: %v", err)
	}
	// 00015 (ads1115), 00014 (hd44780), 00013 (device_i2c_devices), 00012 (device_i2c) and 00011 (forced RLS) are the newest steps: undo them first.
	if err := store.MigrateDown(ctx, pool); err != nil {
		t.Fatalf("down 00015: %v", err)
	}
	if err := store.MigrateDown(ctx, pool); err != nil {
		t.Fatalf("down 00014: %v", err)
	}
	if err := store.MigrateDown(ctx, pool); err != nil {
		t.Fatalf("down 00013: %v", err)
	}
	if err := store.MigrateDown(ctx, pool); err != nil {
		t.Fatalf("down 00012: %v", err)
	}
	if err := store.MigrateDown(ctx, pool); err != nil {
		t.Fatalf("down 00011: %v", err)
	}
	if err := store.MigrateDown(ctx, pool); err != nil {
		t.Fatalf("MigrateDown 00010: %v", err)
	}
	if err := store.MigrateDown(ctx, pool); err != nil {
		t.Fatalf("MigrateDown 00009: %v", err)
	}
	if err := store.MigrateDown(ctx, pool); err != nil {
		t.Fatalf("MigrateDown 00008: %v", err)
	}
	if err := store.MigrateDown(ctx, pool); err != nil {
		t.Fatalf("MigrateDown 00007: %v", err)
	}
	if err := store.MigrateDown(ctx, pool); err != nil {
		t.Fatalf("MigrateDown 00006: %v", err)
	}
	if err := store.MigrateDown(ctx, pool); err != nil {
		t.Fatalf("MigrateDown: %v", err)
	}
	var gone bool
	if err := pool.QueryRow(ctx, `SELECT to_regclass('api_tokens') IS NULL AND NOT EXISTS (
		SELECT 1 FROM information_schema.columns WHERE table_name = 'users' AND column_name LIKE 'totp_%')`).Scan(&gone); err != nil || !gone {
		t.Fatalf("api_tokens and totp columns should be gone after one down: gone=%v err=%v", gone, err)
	}
	if err := store.Migrate(ctx, pool); err != nil {
		t.Fatalf("Migrate after down: %v", err)
	}
}
