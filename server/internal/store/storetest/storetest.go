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

type Pool = *pgxpool.Pool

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
