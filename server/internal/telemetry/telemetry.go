package telemetry

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/machiot/machiot/server/internal/config"
	"github.com/machiot/machiot/server/internal/live"
	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/store"
)

var ErrInvalid = errors.New("telemetry: invalid message")

var keyRE = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)

func ValidKey(k string) bool { return keyRE.MatchString(k) }

var alertKeys = map[string]bool{"sys.health.wdn": true, "sys.health.asr": true}

type Service struct {
	Events *live.Hub
	Now    func() time.Time

	pool *pgxpool.Pool
	cfg  config.Telemetry
	rows prometheus.Counter

	mu sync.Mutex
	// ponytail: the cache grows with devices × keys, and a deleted device's
	keys map[string]map[string]struct{}
}

func NewService(pool *pgxpool.Pool, cfg config.Telemetry) *Service {
	return &Service{
		Now:  time.Now,
		pool: pool,
		cfg:  cfg,
		rows: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "machiotd_telemetry_rows_total", Help: "Telemetry values stored, on every device.",
		}),
		keys: map[string]map[string]struct{}{},
	}
}

func (s *Service) Collectors() []prometheus.Collector { return []prometheus.Collector{s.rows} }

func (s *Service) Ingest(ctx context.Context, orgID, deviceID string, ts time.Time, t msg.Telem) error {
	if s == nil {
		return nil
	}
	vals := make(map[string]float64, len(t.R)+len(t.H))
	for _, r := range t.R {
		if !ValidKey(r.K) || strings.HasPrefix(r.K, "sys.") {
			return fmt.Errorf("%w: reading key %q", ErrInvalid, r.K)
		}
		vals[r.K] = r.V
	}
	for k, v := range t.H {
		if !ValidKey(k) || len(k) > 60 {
			return fmt.Errorf("%w: health key %q", ErrInvalid, k)
		}
		vals["sys."+k] = v
	}
	return s.put(ctx, orgID, deviceID, ts, vals, live.TypeTelemetry)
}

type Sample struct {
	T      time.Time
	Values map[string]float64
}

func (s *Service) IngestAt(ctx context.Context, orgID, deviceID string, ts time.Time, samples []Sample) error {
	if s == nil {
		return nil
	}
	now := s.Now()
	env := sane(ts, now, now)
	out := make([]Sample, len(samples))
	for i, x := range samples {
		out[i] = Sample{T: sane(x.T, now, env), Values: x.Values}
	}
	return s.putAll(ctx, orgID, deviceID, out, live.TypeTelemetry)
}

func sane(ts, now, fallback time.Time) time.Time {
	if ts.Before(now.Add(-24*time.Hour)) || ts.After(now.Add(time.Minute)) {
		return fallback
	}
	return ts
}

func (s *Service) put(ctx context.Context, orgID, deviceID string, ts time.Time, vals map[string]float64, typ string) error {
	now := s.Now()
	return s.putAll(ctx, orgID, deviceID, []Sample{{T: sane(ts, now, now).Truncate(time.Second), Values: vals}}, typ)
}

func (s *Service) putAll(ctx context.Context, orgID, deviceID string, samples []Sample, typ string) error {
	all := map[string]float64{}
	for _, x := range samples {
		maps.Copy(all, x.Values)
	}
	if len(all) == 0 {
		return nil
	}
	var admitted map[string]float64
	var fresh []string
	var ts []time.Time
	var ks []string
	var vs []float64
	err := store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		known, err := s.known(ctx, tx, orgID, deviceID)
		if err != nil {
			return err
		}
		admitted, fresh = s.admit(known, all)
		if len(fresh) > 0 {
			if _, err := tx.Exec(ctx, `INSERT INTO telemetry_keys (org_id, device_id, key)
				SELECT $1, $2, k FROM unnest($3::text[]) AS u(k) ON CONFLICT DO NOTHING`, orgID, deviceID, fresh); err != nil {
				return err
			}
		}
		ts, ks, vs = nil, nil, nil
		for _, x := range samples {
			for _, k := range slices.Sorted(maps.Keys(x.Values)) {
				if _, ok := admitted[k]; ok {
					ts, ks, vs = append(ts, x.T), append(ks, k), append(vs, x.Values[k])
				}
			}
		}
		// ponytail: one transaction per message; batch across devices if
		_, err = tx.Exec(ctx, `INSERT INTO telemetry (org_id, device_id, ts, key, value)
			SELECT $1, $2, t, k, v FROM unnest($3::timestamptz[], $4::text[], $5::float8[]) AS u(t, k, v)`,
			orgID, deviceID, ts, ks, vs)
		return err
	})
	if err != nil {
		return fmt.Errorf("telemetry: ingest: %w", err)
	}
	s.mu.Lock()
	for _, k := range fresh {
		s.keys[deviceID][k] = struct{}{}
	}
	s.mu.Unlock()
	s.rows.Add(float64(len(ks)))
	for _, x := range samples {
		vals := make(map[string]float64, len(x.Values))
		for k, v := range x.Values {
			if _, ok := admitted[k]; ok {
				vals[k] = v
			}
		}
		if len(vals) > 0 {
			s.Events.Publish(orgID, live.Event{Type: typ, DeviceID: deviceID,
				Data: live.Telemetry{TS: x.T.Unix(), Values: vals}})
		}
	}
	return nil
}

func (s *Service) known(ctx context.Context, tx pgx.Tx, orgID, deviceID string) (map[string]struct{}, error) {
	s.mu.Lock()
	k, ok := s.keys[deviceID]
	s.mu.Unlock()
	if ok {
		return k, nil
	}
	rows, err := tx.Query(ctx, `SELECT key FROM telemetry_keys WHERE org_id = $1 AND device_id = $2`, orgID, deviceID)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.keys[deviceID] == nil {
		s.keys[deviceID] = map[string]struct{}{}
		for _, key := range list {
			s.keys[deviceID][key] = struct{}{}
		}
	}
	return s.keys[deviceID], nil
}

// ponytail: two nodes, or two sessions of one device, can each admit a key
func (s *Service) admit(known map[string]struct{}, vals map[string]float64) (map[string]float64, []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	stored := make(map[string]float64, len(vals))
	var fresh []string
	for _, k := range slices.Sorted(maps.Keys(vals)) {
		if _, ok := known[k]; !ok {
			if len(known)+len(fresh) >= s.cfg.MaxKeysPerDevice && !alertKeys[k] {
				continue
			}
			fresh = append(fresh, k)
		}
		stored[k] = vals[k]
	}
	return stored, fresh
}
