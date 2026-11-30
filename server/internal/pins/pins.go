// Package pins stores desired and reported pin state (docs/protocol.md §6.1).
// The server is the authority for desired state, the device for reported
// state. Every write checks the device belongs to the organisation.
package pins

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/machiot/machiot/server/internal/audit"
	"github.com/machiot/machiot/server/internal/live"
	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/store"
)

var ErrNotFound = errors.New("device not found")

// Pin is one pin's desired and reported state. Mode is the desired mode, ""
// when nothing is desired. Value is the desired output value or PWM duty.
type Pin struct {
	Pin           int
	Mode          msg.Mode
	Value         *int
	FailSafe      *int
	ReportedMode  msg.Mode
	ReportedValue *int
	UpdatedAt     time.Time
}

// Pending reports whether the device has not yet reported the desired mode
// or value, so a dashboard can show the pin as "pending".
func (p Pin) Pending() bool {
	if p.Mode == "" {
		return false
	}
	if p.ReportedMode != p.Mode {
		return true
	}
	return p.Value != nil && (p.ReportedValue == nil || *p.ReportedValue != *p.Value)
}

// Service reads and writes pin state.
type Service struct {
	pool *pgxpool.Pool
	// Live receives pin changes; nil publishes nothing.
	Live *live.Hub
	// Events receives bus changes; nil records nothing.
	Events *audit.Log
}

func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

// List returns the device's stored pins in pin order.
func (s *Service) List(ctx context.Context, orgID, deviceID string) ([]Pin, error) {
	var out []Pin
	err := store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT pin, coalesce(mode, ''), desired_value, failsafe_value,
			coalesce(reported_mode, ''), reported_value, updated_at
			FROM pins WHERE device_id = $1 AND org_id = $2 ORDER BY pin`, deviceID, orgID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var p Pin
			var mode, reported string
			if err := rows.Scan(&p.Pin, &mode, &p.Value, &p.FailSafe, &reported, &p.ReportedValue, &p.UpdatedAt); err != nil {
				return err
			}
			p.Mode, p.ReportedMode = msg.Mode(mode), msg.Mode(reported)
			out = append(out, p)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("pins: list: %w", err)
	}
	return out, nil
}

// Desired returns the full desired state sent in the server hello.
func (s *Service) Desired(ctx context.Context, orgID, deviceID string) (msg.Desired, error) {
	list, err := s.List(ctx, orgID, deviceID)
	if err != nil {
		return msg.Desired{}, err
	}
	var d msg.Desired // encodes as {"pins":[],"config":{}} when empty
	for _, p := range list {
		if p.Mode == "" {
			continue
		}
		ps := msg.PinState{P: p.Pin, M: p.Mode, FS: p.FailSafe}
		if p.Value != nil {
			ps.V = *p.Value
		}
		d.Pins = append(d.Pins, ps)
	}
	err = store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		b, err := GetBus(ctx, tx, orgID, deviceID)
		if err != nil || b.Desired == nil {
			return err // nil leaves i2c out: the bus is off (protocol §3.2)
		}
		d.I2C = b.Desired
		d.I2C.Jobs, err = streamJobs(ctx, tx, orgID, deviceID) // none: jobs is left out
		return err
	})
	if err != nil {
		return msg.Desired{}, fmt.Errorf("pins: desired: %w", err)
	}
	return d, nil
}

// Report stores a full state snapshot: pins missing from st lose their
// reported mode and value.
func (s *Service) Report(ctx context.Context, orgID, deviceID string, st msg.State) error {
	err := store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE pins SET reported_mode = NULL, reported_value = NULL, updated_at = now()
			WHERE device_id = $1 AND org_id = $2`, deviceID, orgID); err != nil {
			return err
		}
		for _, p := range st.Pins {
			if err := SetReported(ctx, tx, orgID, deviceID, p.P, p.M, &p.V); err != nil {
				return err
			}
		}
		return reportBus(ctx, tx, orgID, deviceID, st.I2C)
	})
	if err != nil {
		return fmt.Errorf("pins: report: %w", err)
	}
	s.Live.Publish(orgID, live.Event{Type: live.TypePins, DeviceID: deviceID})
	return nil
}

// ReportValue stores one reported value, as sent in an event.
func (s *Service) ReportValue(ctx context.Context, orgID, deviceID string, pin, v int) error {
	err := store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		return SetReported(ctx, tx, orgID, deviceID, pin, "", &v)
	})
	if err != nil {
		return fmt.Errorf("pins: report value: %w", err)
	}
	s.Live.Publish(orgID, live.Event{Type: live.TypePins, DeviceID: deviceID})
	return nil
}

// SetDesired records a desired change for one pin inside tx. A nil value or
// failSafe keeps the stored one, except that a mode change clears both.
func SetDesired(ctx context.Context, tx pgx.Tx, orgID, deviceID string, pin int, mode msg.Mode, value, failSafe *int) error {
	tag, err := tx.Exec(ctx, `INSERT INTO pins (org_id, device_id, pin, mode, desired_value, failsafe_value)
		SELECT org_id, id, $3::int, $4::text, $5::int, $6::int FROM devices WHERE id = $2 AND org_id = $1
		ON CONFLICT (device_id, pin) DO UPDATE SET
			mode = excluded.mode,
			desired_value = CASE
				WHEN excluded.desired_value IS NOT NULL THEN excluded.desired_value
				WHEN pins.mode IS DISTINCT FROM excluded.mode THEN NULL
				ELSE pins.desired_value END,
			failsafe_value = CASE
				WHEN excluded.failsafe_value IS NOT NULL THEN excluded.failsafe_value
				WHEN pins.mode IS DISTINCT FROM excluded.mode THEN NULL
				ELSE pins.failsafe_value END,
			updated_at = now()`, orgID, deviceID, pin, string(mode), value, failSafe)
	return written(tag.RowsAffected(), err)
}

// SetDesiredValue sets the desired value of a pin inside tx, only when the
// pin's stored desired mode is already mode. Otherwise it writes nothing.
func SetDesiredValue(ctx context.Context, tx pgx.Tx, orgID, deviceID string, pin int, mode msg.Mode, value int) error {
	_, err := tx.Exec(ctx, `UPDATE pins SET desired_value = $5, updated_at = now()
		WHERE device_id = $1 AND org_id = $2 AND pin = $3 AND mode = $4`, deviceID, orgID, pin, string(mode), value)
	return err
}

// SetReported records reported state for one pin inside tx. An empty mode or
// nil value keeps the stored one.
func SetReported(ctx context.Context, tx pgx.Tx, orgID, deviceID string, pin int, mode msg.Mode, value *int) error {
	var m *string
	if mode != "" {
		s := string(mode)
		m = &s
	}
	tag, err := tx.Exec(ctx, `INSERT INTO pins (org_id, device_id, pin, reported_mode, reported_value)
		SELECT org_id, id, $3::int, $4::text, $5::int FROM devices WHERE id = $2 AND org_id = $1
		ON CONFLICT (device_id, pin) DO UPDATE SET
			reported_mode = coalesce(excluded.reported_mode, pins.reported_mode),
			reported_value = coalesce(excluded.reported_value, pins.reported_value),
			updated_at = now()`, orgID, deviceID, pin, m, value)
	return written(tag.RowsAffected(), err)
}

// RollBack sets one pin's desired state back to its reported state inside tx,
// after the device refused a command. It does nothing once the desired state
// is no longer mode (and *value, when value is not nil): a newer command
// changed it, and that one stands.
func RollBack(ctx context.Context, tx pgx.Tx, orgID, deviceID string, pin int, mode msg.Mode, value *int) error {
	// The fail-safe belongs to the refused mode; it goes with it (SET reads the old row).
	_, err := tx.Exec(ctx, `UPDATE pins SET mode = reported_mode, desired_value = reported_value,
			failsafe_value = CASE WHEN mode IS DISTINCT FROM reported_mode THEN NULL ELSE failsafe_value END,
			updated_at = now()
		WHERE org_id = $1 AND device_id = $2 AND pin = $3 AND mode = $4
			AND ($5::int IS NULL OR desired_value = $5)`, orgID, deviceID, pin, string(mode), value)
	return err
}

func written(n int64, err error) error {
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
