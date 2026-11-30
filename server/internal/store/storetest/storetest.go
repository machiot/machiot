// Package storetest provides throwaway PostgreSQL databases for tests. One
// container is started per test binary; each test gets its own database.
// It needs a running Docker daemon.
package storetest

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/machiot/machiot/server/internal/store"
)

var (
	once     sync.Once
	baseURL  string
	errStart error
	seq      atomic.Int64
)

// start runs the shared container. testcontainers' reaper removes it when the
// test binary exits.
func start() {
	ctx := context.Background()
	ctr, err := postgres.Run(ctx, "postgres:16-alpine",
		postgres.WithDatabase("machiotd"),
		postgres.WithUsername("machiotd"),
		postgres.WithPassword("machiotd"),
		postgres.BasicWaitStrategies(),
	)
	if err != nil {
		errStart = err
		return
	}
	baseURL, errStart = ctr.ConnectionString(ctx, "sslmode=disable")
}

// URL returns the connection URL of a fresh, empty database.
func URL(t *testing.T) string {
	t.Helper()
	once.Do(start)
	if errStart != nil {
		t.Fatalf("storetest: start postgres (is Docker running?): %v", errStart)
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, baseURL)
	if err != nil {
		t.Fatalf("storetest: connect: %v", err)
	}
	defer conn.Close(ctx)
	name := fmt.Sprintf("test_%d_%d", os.Getpid(), seq.Add(1))
	if _, err := conn.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatalf("storetest: create database: %v", err)
	}
	u, err := url.Parse(baseURL)
	if err != nil {
		t.Fatalf("storetest: %v", err)
	}
	u.Path = "/" + name
	return u.String()
}

// New returns a pool on a fresh, migrated database, closed when the test ends.
func New(t *testing.T) *pgxpool.Pool {
	t.Helper()
	ctx := context.Background()
	pool, err := store.Open(ctx, URL(t), 5)
	if err != nil {
		t.Fatalf("storetest: %v", err)
	}
	t.Cleanup(pool.Close)
	if err := store.Migrate(ctx, pool); err != nil {
		t.Fatalf("storetest: %v", err)
	}
	return pool
}

// Pool is the pool type New returns, so tests need not import pgxpool.
type Pool = *pgxpool.Pool

// TenantTables lists the tables that hold organisation data: orgs and every
// ordinary or partitioned table in the current schema with an org_id column.
// Partitions are left out: they are reached only through their parent. It
// reads the catalog, so a table added by a later migration is included without
// being named anywhere. Names are sorted in byte order, as Go's sort does.
func TenantTables(t *testing.T, pool *pgxpool.Pool) []string {
	t.Helper()
	rows, err := pool.Query(context.Background(), `
		SELECT c.relname FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = current_schema() AND c.relkind IN ('r', 'p') AND NOT c.relispartition
		  AND (c.relname = 'orgs' OR EXISTS (SELECT 1 FROM pg_attribute a
		       WHERE a.attrelid = c.oid AND a.attname = 'org_id' AND NOT a.attisdropped))
		ORDER BY c.relname COLLATE "C"`)
	if err != nil {
		t.Fatalf("storetest: tenant tables: %v", err)
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatalf("storetest: tenant tables: %v", err)
	}
	return names
}

// Fingerprint returns, per tenant table, a hash of orgID's rows, read
// without Row-Level Security. Equal fingerprints taken before and after an
// attack show that none of the organisation's rows was added, changed or
// removed.
func Fingerprint(t *testing.T, pool *pgxpool.Pool, orgID string) map[string]string {
	t.Helper()
	fp := map[string]string{}
	for _, tbl := range TenantTables(t, pool) {
		col := "org_id"
		if tbl == "orgs" {
			col = "id"
		}
		q := fmt.Sprintf(`SELECT coalesce(md5(string_agg(r::text, '|' ORDER BY r::text)), '') FROM %s r WHERE %s = $1`,
			pgx.Identifier{tbl}.Sanitize(), col)
		var h string
		if err := pool.QueryRow(context.Background(), q, orgID).Scan(&h); err != nil {
			t.Fatalf("storetest: fingerprint %s: %v", tbl, err)
		}
		fp[tbl] = h
	}
	return fp
}
