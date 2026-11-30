// Package telemetry stores device readings in
// the monthly-partitioned telemetry table and serves them back.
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

// ErrInvalid: the message has a key that is malformed or reserved. Nothing
// of it is stored.
var ErrInvalid = errors.New("telemetry: invalid message")

var keyRE = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)

// ValidKey reports whether k may be stored or queried.
func ValidKey(k string) bool { return keyRE.MatchString(k) }

// alertKeys are stored past the key cap, because the watchdog and assertion
// alerts compare them. Fixed names only, so the cap still bounds a device.
var alertKeys = map[string]bool{"sys.health.wdn": true, "sys.health.asr": true}

// Service stores and reads telemetry. Safe for concurrent use.
type Service struct {
	Events *live.Hub
	Now    func() time.Time

	pool *pgxpool.Pool
	cfg  config.Telemetry
	rows prometheus.Counter

	mu sync.Mutex
	// ponytail: the cache grows with devices × keys, and a deleted device's
	// entry lingers until restart. Upgrade: evict on device delete, or cap it
	// with an LRU.
	keys map[string]map[string]struct{} // device ID → its keys in telemetry_keys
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

// Collectors returns machiotd_telemetry_rows_total.
func (s *Service) Collectors() []prometheus.Collector { return []prometheus.Collector{s.rows} }

// Ingest stores one telem message of deviceID, sent at ts:
//   - readings keep their key; health values are stored as sys.<name>;
//   - a malformed key, or a reading under sys., fails the whole message
//     with ErrInvalid.
//
// Stored by put. A nil *Service stores nothing, like a nil *live.Hub.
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
		if !ValidKey(k) || len(k) > 60 { // 60 + len("sys.") = 64
			return fmt.Errorf("%w: health key %q", ErrInvalid, k)
		}
		vals["sys."+k] = v
	}
	return s.put(ctx, orgID, deviceID, ts, vals, live.TypeTelemetry)
}

// Sample is values read at one time.
type Sample struct {
	T      time.Time
	Values map[string]float64
}

// IngestAt stores samples of deviceID from a message sent at ts, each at its
// own time to the millisecond. A sample time outside
// now-24h..now+1m becomes ts, and a ts outside it becomes now. Keys are
// already valid. It publishes one telemetry event per sample. A nil *Service
// stores nothing.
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

// sane is ts, or fallback when ts is outside now-24h..now+1m (a device with
// a bad clock), so every row lands in a partition that exists.
func sane(ts, now, fallback time.Time) time.Time {
	if ts.Before(now.Add(-24*time.Hour)) || ts.After(now.Add(time.Minute)) {
		return fallback
	}
	return ts
}

// put stores vals at ts, made sane and truncated to the second, and publishes
// them as an event of type typ.
func (s *Service) put(ctx context.Context, orgID, deviceID string, ts time.Time, vals map[string]float64, typ string) error {
	now := s.Now()
	return s.putAll(ctx, orgID, deviceID, []Sample{{T: sane(ts, now, now).Truncate(time.Second), Values: vals}}, typ)
}

// putAll stores samples in one transaction and publishes one event of type
// typ per sample that kept a value. Once the device has
// telemetry.max_keys_per_device keys, values under new keys are skipped; the
// rest is stored. Keys are already valid.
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
		// machiotd_telemetry_rows_total stalls under load.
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

// known loads deviceID's keys into the cache on first use.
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

// admit splits vals into what may be stored and the new keys among them.
// New keys are admitted in sorted order while the device is under its cap.
//
// ponytail: two nodes, or two sessions of one device, can each admit a key
// at once and pass the cap by a few; a per-device advisory lock fixes that
// if it ever matters.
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
