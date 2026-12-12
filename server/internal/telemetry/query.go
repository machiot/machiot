package telemetry

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/machiot/machiot/server/internal/store"
)

const MaxPoints = 10000

type Point struct {
	TS  time.Time `json:"ts"`
	V   float64   `json:"v"`
	Min *float64  `json:"min,omitempty"`
	Max *float64  `json:"max,omitempty"`
}

type Series struct {
	Key    string  `json:"key"`
	Points []Point `json:"points"`
}

func (s *Service) Query(ctx context.Context, orgID, deviceID string, keys []string, from, to time.Time, step time.Duration) ([]Series, bool, error) {
	q := `SELECT key, ts, value, NULL::float8, NULL::float8 FROM telemetry
		WHERE org_id = $1 AND device_id = $2 AND key = ANY($3) AND ts >= $4 AND ts < $5
		ORDER BY key, ts LIMIT $6`
	args := []any{orgID, deviceID, keys, from, to, MaxPoints + 1}
	if step > 0 {
		q = `SELECT key, date_bin(make_interval(secs => $7), ts, 'epoch'::timestamptz) AS b, avg(value), min(value), max(value)
			FROM telemetry
			WHERE org_id = $1 AND device_id = $2 AND key = ANY($3) AND ts >= $4 AND ts < $5
			GROUP BY key, b ORDER BY key, b LIMIT $6`
		args = append(args, step.Seconds())
	}
	out := make([]Series, len(keys))
	at := make(map[string]int, len(keys))
	for i, k := range keys {
		out[i] = Series{Key: k, Points: []Point{}}
		at[k] = i
	}
	n := 0
	err := store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, q, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var k string
			var p Point
			if err := rows.Scan(&k, &p.TS, &p.V, &p.Min, &p.Max); err != nil {
				return err
			}
			if n++; n > MaxPoints {
				break
			}
			p.TS = p.TS.UTC()
			out[at[k]].Points = append(out[at[k]].Points, p)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, false, fmt.Errorf("telemetry: query: %w", err)
	}
	return out, n > MaxPoints, nil
}

func (s *Service) Keys(ctx context.Context, orgID, deviceID string) ([]string, error) {
	var ks []string
	err := store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT key FROM telemetry_keys WHERE org_id = $1 AND device_id = $2 ORDER BY key`, orgID, deviceID)
		if err != nil {
			return err
		}
		ks, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("telemetry: keys: %w", err)
	}
	if ks == nil {
		ks = []string{}
	}
	return ks, nil
}

func (s *Service) Latest(ctx context.Context, orgID, deviceID string, keys []string, since time.Time) (map[string]float64, error) {
	out := make(map[string]float64, len(keys))
	if len(keys) == 0 {
		return out, nil
	}
	err := store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT k.key, t.value FROM unnest($3::text[]) AS k(key)
			CROSS JOIN LATERAL (SELECT value FROM telemetry
				WHERE org_id = $1 AND device_id = $2 AND key = k.key AND ts >= $4
				ORDER BY ts DESC LIMIT 1) AS t`, orgID, deviceID, keys, since)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var k string
			var v float64
			if err := rows.Scan(&k, &v); err != nil {
				return err
			}
			out[k] = v
		}
		return rows.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("telemetry: latest: %w", err)
	}
	return out, nil
}
