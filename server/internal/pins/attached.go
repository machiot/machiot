package pins

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/machiot/machiot/server/internal/audit"
	"github.com/machiot/machiot/server/internal/live"
	"github.com/machiot/machiot/server/internal/store"
)

type Attached struct {
	Addr      int
	Driver    string
	Inited    bool
	StreamMS  *int
	Range     int
	CreatedAt time.Time
}

var (
	ErrAddrTaken     = errors.New("I2C address taken")
	ErrAttachInvalid = errors.New("invalid I2C device")
)

const attachedCols = `addr, driver, inited, stream_ms, "range", created_at`

func scanAttached(row pgx.Row) (Attached, error) {
	var a Attached
	err := row.Scan(&a.Addr, &a.Driver, &a.Inited, &a.StreamMS, &a.Range, &a.CreatedAt)
	return a, err
}

func (s *Service) Attach(ctx context.Context, orgID, deviceID string, addr int, driver string) (Attached, error) {
	if addr < 8 || addr > 119 {
		return Attached{}, fmt.Errorf("pins: attach: %w: address %d is outside 8-119", ErrAttachInvalid, addr)
	}
	switch driver {
	case "ssd1306", "hd44780", "ads1115", "ds3231", "at24c32":
	default:
		return Attached{}, fmt.Errorf("pins: attach: %w: unknown driver %q", ErrAttachInvalid, driver)
	}
	var a Attached
	err := store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		var err error
		a, err = scanAttached(tx.QueryRow(ctx, `INSERT INTO device_i2c_devices (org_id, device_id, addr, driver)
			SELECT org_id, id, $3, $4 FROM devices WHERE id = $1 AND org_id = $2 AND status = 'active'
			ON CONFLICT DO NOTHING RETURNING `+attachedCols, deviceID, orgID, addr, driver))
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM devices WHERE id = $1 AND org_id = $2 AND status = 'active')`,
			deviceID, orgID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return ErrNotFound
		}
		return ErrAddrTaken
	})
	if err != nil {
		return Attached{}, fmt.Errorf("pins: attach: %w", err)
	}
	s.Events.Record(ctx, audit.Event{OrgID: orgID, Kind: audit.I2CDeviceAttached, SubjectID: deviceID,
		Detail: fmt.Sprintf("%s at %d", driver, addr)})
	s.Live.Publish(orgID, live.Event{Type: live.TypePins, DeviceID: deviceID})
	return a, nil
}

func (s *Service) Detach(ctx context.Context, orgID, deviceID string, addr int) error {
	var driver string
	var streamed *int
	err := store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `DELETE FROM device_i2c_devices WHERE org_id = $1 AND device_id = $2 AND addr = $3
			RETURNING driver, stream_ms`, orgID, deviceID, addr).Scan(&driver, &streamed)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil || streamed == nil {
			return err
		}
		_, err = tx.Exec(ctx, `SELECT pg_notify($1, $2)`, ResyncChannel, deviceID)
		return err
	})
	if err != nil {
		return fmt.Errorf("pins: detach: %w", err)
	}
	s.Events.Record(ctx, audit.Event{OrgID: orgID, Kind: audit.I2CDeviceDetached, SubjectID: deviceID,
		Detail: fmt.Sprintf("%s at %d", driver, addr)})
	s.Live.Publish(orgID, live.Event{Type: live.TypePins, DeviceID: deviceID})
	return nil
}

func (s *Service) ListAttached(ctx context.Context, orgID, deviceID string) ([]Attached, error) {
	out := []Attached{}
	err := store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+attachedCols+` FROM device_i2c_devices
			WHERE org_id = $1 AND device_id = $2 ORDER BY addr`, orgID, deviceID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			a, err := scanAttached(rows)
			if err != nil {
				return err
			}
			out = append(out, a)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("pins: list attached: %w", err)
	}
	return out, nil
}

func (s *Service) AttachedAt(ctx context.Context, orgID, deviceID string, addr int) (Attached, error) {
	var a Attached
	err := store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		var err error
		a, err = scanAttached(tx.QueryRow(ctx, `SELECT `+attachedCols+` FROM device_i2c_devices
			WHERE org_id = $1 AND device_id = $2 AND addr = $3`, orgID, deviceID, addr))
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return err
	})
	if err != nil {
		return Attached{}, fmt.Errorf("pins: attached at: %w", err)
	}
	return a, nil
}

func SetInited(ctx context.Context, tx pgx.Tx, orgID, deviceID string, addr int, driver string) error {
	_, err := tx.Exec(ctx, `UPDATE device_i2c_devices SET inited = true
		WHERE org_id = $1 AND device_id = $2 AND addr = $3 AND driver = $4`, orgID, deviceID, addr, driver)
	return err
}

func (s *Service) ResetInited(ctx context.Context, orgID, deviceID string) error {
	err := store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE device_i2c_devices SET inited = false
			WHERE org_id = $1 AND device_id = $2 AND inited`, orgID, deviceID)
		return err
	})
	if err != nil {
		return fmt.Errorf("pins: reset inited: %w", err)
	}
	return nil
}
