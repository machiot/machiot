// Package alerts raises, lists and acknowledges device alerts computed from
// task-manager stats (docs/firmware/task-manager.md, "Alerts").
package alerts

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/oklog/ulid/v2"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/machiot/machiot/profiles"
	"github.com/machiot/machiot/server/internal/devices"
	"github.com/machiot/machiot/server/internal/live"
	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/store"
	"github.com/machiot/machiot/server/internal/telemetry"
)

// Kind is what an alert is about.
type Kind string

const (
	KindTaskOverrun Kind = "task_overrun" // subject: the task name
	KindLowMemory   Kind = "low_memory"
	KindWatchdog    Kind = "watchdog"
	KindAssertion   Kind = "assertion"
	KindLoopFault   Kind = "loop_fault"   // subject: "budget" or "assert"
	KindLoopInvalid Kind = "loop_invalid" // the stored loop did not load
	KindI2CRead     Kind = "i2c_read"     // subject: the chip address, such as 0x48
)

// OverrunThreshold is taskman.overrun_alert's default.
//
// ponytail: the server does not know a device's configured value until
// desired configuration is stored (in the device_config table); read it from there when that lands.
const OverrunThreshold = 5

// MaxPage is the largest number of alerts List returns.
const MaxPage = 100

var ErrNotFound = errors.New("alerts: not found")

// Alert is one raised condition of a device.
type Alert struct {
	ID        string     `json:"id"`
	DeviceID  string     `json:"device_id"`
	Kind      Kind       `json:"kind"`
	Subject   string     `json:"subject,omitempty"`
	Value     float64    `json:"value"`
	Message   string     `json:"message"`
	CreatedAt time.Time  `json:"created_at"`
	AckedAt   *time.Time `json:"acked_at,omitempty"`
	AckedBy   string     `json:"acked_by,omitempty"`
}

// Service raises, lists and acknowledges alerts. A nil *Service raises nothing.
type Service struct {
	Events *live.Hub
	pool   *pgxpool.Pool
	raised *prometheus.CounterVec
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool, raised: prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "machiotd_alerts_raised_total", Help: "Alerts raised, by kind.",
	}, []string{"kind"})}
}

func (s *Service) Collectors() []prometheus.Collector { return []prometheus.Collector{s.raised} }

const cols = `id, device_id, kind, subject, value, message, created_at, acked_at, acked_by`

func scan(r pgx.Row) (Alert, error) {
	var a Alert
	err := r.Scan(&a.ID, &a.DeviceID, &a.Kind, &a.Subject, &a.Value, &a.Message, &a.CreatedAt, &a.AckedAt, &a.AckedBy)
	return a, err
}

// Check raises the alerts st calls for, at most one open alert per device,
// kind and subject. Call it before the stats are stored. Nil-safe.
func (s *Service) Check(ctx context.Context, d devices.Device, st msg.Stats) error {
	if s == nil {
		return nil
	}
	var found []Alert
	// Only the first MaxStatsTasks tasks with a storable name count, so a
	// device cannot raise unbounded alerts or put arbitrary text in Subject.
	for _, t := range st.Tasks[:min(len(st.Tasks), telemetry.MaxStatsTasks)] {
		if t.N == "" || !telemetry.ValidKey("sys.task."+t.N+".ovr") {
			continue
		}
		if t.Ovr >= OverrunThreshold {
			found = append(found, Alert{Kind: KindTaskOverrun, Subject: t.N, Value: float64(t.Ovr),
				Message: fmt.Sprintf("task %s overran its time budget %d times in one report window", t.N, t.Ovr)})
		}
	}
	if m := st.Mem; m != nil {
		if p, err := profiles.Load(d.Board); err == nil && int(m.Min) < p.RAM/10 {
			found = append(found, Alert{Kind: KindLowMemory, Value: float64(m.Min),
				Message: fmt.Sprintf("lowest free heap %d bytes is under 10%% of the board's %d bytes", m.Min, p.RAM)})
		}
	}
	if len(found) == 0 && st.Health == nil {
		return nil
	}
	var raised []Alert
	err := store.InOrg(ctx, s.pool, d.OrgID, func(tx pgx.Tx) error {
		if h := st.Health; h != nil {
			for _, c := range []struct {
				kind Kind
				key  string
				v    uint32
				what string
			}{{KindWatchdog, "sys.health.wdn", h.WDN, "watchdog near-misses"}, {KindAssertion, "sys.health.asr", h.ASR, "assertion faults"}} {
				var prev float64
				err := tx.QueryRow(ctx, `SELECT value FROM telemetry WHERE org_id = $1 AND device_id = $2 AND key = $3
					ORDER BY ts DESC LIMIT 1`, d.OrgID, d.ID, c.key).Scan(&prev)
				if errors.Is(err, pgx.ErrNoRows) {
					continue // first report: nothing to compare with
				}
				if err != nil {
					return err
				}
				if float64(c.v) > prev { // a reboot resets the counter; that is not an increase
					found = append(found, Alert{Kind: c.kind, Value: float64(c.v),
						Message: fmt.Sprintf("%s rose from %.0f to %d", c.what, prev, c.v)})
				}
			}
		}
		for _, a := range found {
			a.DeviceID = d.ID
			ok, err := insert(ctx, tx, d.OrgID, &a)
			if err != nil {
				return err
			}
			if ok {
				raised = append(raised, a)
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("alerts: check: %w", err)
	}
	for _, a := range raised {
		s.raised.WithLabelValues(string(a.Kind)).Inc()
		s.Events.Publish(d.OrgID, live.Event{Type: live.TypeAlert, DeviceID: d.ID, Data: a})
	}
	return nil
}

// insert stores a as open, unless one of its device, kind and subject is
// already open; ok is false then.
func insert(ctx context.Context, tx pgx.Tx, orgID string, a *Alert) (ok bool, err error) {
	a.ID = ulid.Make().String()
	err = tx.QueryRow(ctx, `INSERT INTO alerts (id, org_id, device_id, kind, subject, value, message)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (device_id, kind, subject) WHERE acked_at IS NULL DO NOTHING
		RETURNING created_at`, a.ID, orgID, a.DeviceID, a.Kind, a.Subject, a.Value, a.Message).Scan(&a.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// Raise stores one alert a device reported directly (a loop fault) and
// publishes it. An open alert of the same device, kind and subject wins.
func (s *Service) Raise(ctx context.Context, orgID string, a Alert) error {
	if s == nil {
		return nil
	}
	var ok bool
	err := store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		var err error
		ok, err = insert(ctx, tx, orgID, &a)
		return err
	})
	if err != nil {
		return fmt.Errorf("alerts: raise: %w", err)
	}
	if ok {
		s.raised.WithLabelValues(string(a.Kind)).Inc()
		s.Events.Publish(orgID, live.Event{Type: live.TypeAlert, DeviceID: a.DeviceID, Data: a})
	}
	return nil
}

// List returns orgID's alerts, newest first, optionally of one device, only
// open ones, and before the ID given. limit is capped at MaxPage.
func (s *Service) List(ctx context.Context, orgID, deviceID string, openOnly bool, before string, limit int) ([]Alert, error) {
	if limit < 1 || limit > MaxPage {
		limit = MaxPage
	}
	out := []Alert{}
	err := store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+cols+` FROM alerts
			WHERE org_id = $1 AND ($2 = '' OR device_id = $2) AND (NOT $3 OR acked_at IS NULL) AND ($4 = '' OR id < $4)
			ORDER BY id DESC LIMIT $5`, orgID, deviceID, openOnly, before, limit)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Alert, error) { return scan(r) })
		if out == nil {
			out = []Alert{}
		}
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("alerts: list: %w", err)
	}
	return out, nil
}

// Ack acknowledges alert id of orgID. The first acknowledgement wins; repeating
// it changes nothing.
func (s *Service) Ack(ctx context.Context, orgID, id, userID string) (Alert, error) {
	var a Alert
	err := store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		var err error
		// The SET list reads the old acked_at in both expressions, because
		// Postgres evaluates every SET expression against the row before the update.
		a, err = scan(tx.QueryRow(ctx, `UPDATE alerts
			SET acked_by = CASE WHEN acked_at IS NULL THEN $3 ELSE acked_by END, acked_at = coalesce(acked_at, now())
			WHERE org_id = $1 AND id = $2 RETURNING `+cols, orgID, id, userID))
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Alert{}, ErrNotFound
	}
	if err != nil {
		return Alert{}, fmt.Errorf("alerts: ack: %w", err)
	}
	s.Events.Publish(orgID, live.Event{Type: live.TypeAlert, DeviceID: a.DeviceID, Data: a})
	return a, nil
}
