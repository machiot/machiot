package telemetry

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/machiot/machiot/server/internal/store"
)

const partitionPrefix = "telemetry_y" // telemetry_y2026m03 holds March 2026, UTC

// partitionLock serialises partition DDL across nodes: two nodes racing
// CREATE TABLE ... PARTITION OF would abort startup.
const partitionLock = 0x74656c65

func monthStart(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
}

// Partitions creates the partitions for the months of now-24h (the oldest
// ts Ingest accepts), now, and next month, and drops every partition whose
// month ended at least telemetry.retention ago. Partitions not named
// telemetry_yYYYYmMM are left alone.
func (s *Service) Partitions(ctx context.Context) error {
	now := s.Now().UTC()
	cur := monthStart(now)
	return store.System(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, int64(partitionLock)); err != nil {
			return fmt.Errorf("telemetry: partition lock: %w", err)
		}
		for _, m := range []time.Time{monthStart(now.Add(-24 * time.Hour)), cur, cur.AddDate(0, 1, 0)} {
			name := pgx.Identifier{partitionPrefix + m.Format("2006m01")}.Sanitize()
			q := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s PARTITION OF telemetry FOR VALUES FROM ('%s') TO ('%s')`,
				name, m.Format(time.RFC3339), m.AddDate(0, 1, 0).Format(time.RFC3339))
			if _, err := tx.Exec(ctx, q); err != nil {
				return fmt.Errorf("telemetry: create partition: %w", err)
			}
		}
		rows, err := tx.Query(ctx, `SELECT c.relname FROM pg_inherits i JOIN pg_class c ON c.oid = i.inhrelid
			WHERE i.inhparent = 'telemetry'::regclass`)
		if err != nil {
			return err
		}
		names, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		for _, n := range names {
			rest, ok := strings.CutPrefix(n, partitionPrefix)
			m, err := time.Parse("2006m01", rest)
			if !ok || err != nil {
				continue
			}
			if m.AddDate(0, 1, 0).After(now.Add(-s.cfg.Retention)) {
				continue
			}
			// ponytail: DROP takes a brief lock on the parent; upgrade path is
			// DETACH PARTITION ... CONCURRENTLY, then DROP.
			if _, err := tx.Exec(ctx, "DROP TABLE "+pgx.Identifier{n}.Sanitize()); err != nil {
				return fmt.Errorf("telemetry: drop partition: %w", err)
			}
		}
		return nil
	})
}
