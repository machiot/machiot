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

// Attached is a device on the I²C bus. Inited is true once
// the display acked its power-on sequence since the device last said hello.
// StreamMS is the stream period, nil when the chip does not stream; Range is
// the ADS1115 PGA code.
type Attached struct {
	Addr      int
	Driver    string
	Inited    bool
	StreamMS  *int
	Range     int
	CreatedAt time.Time
}

var (
	// ErrAddrTaken means a device is already attached at that address.
	ErrAddrTaken = errors.New("I2C address taken")
	// ErrAttachInvalid means an address outside 8-119 or an unknown driver.
	ErrAttachInvalid = errors.New("invalid I2C device")
)

const attachedCols = `addr, driver, inited, stream_ms, "range", created_at`

func scanAttached(row pgx.Row) (Attached, error) {
	var a Attached
	err := row.Scan(&a.Addr, &a.Driver, &a.Inited, &a.StreamMS, &a.Range, &a.CreatedAt)
	return a, err
}

// Attach records driver at addr on an active device of orgID.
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

// Detach removes the device at addr. The display keeps what it shows; a
// stream ends, so its job leaves desired state.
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

// ListAttached returns the device's attached devices in address order.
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

// AttachedAt returns the device attached at addr, or ErrNotFound.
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

// SetInited marks the display at addr inited if it has driver, inside tx. Nothing attached
// there is not an error: the init write may go to any address.
func SetInited(ctx context.Context, tx pgx.Tx, orgID, deviceID string, addr int, driver string) error {
	_, err := tx.Exec(ctx, `UPDATE device_i2c_devices SET inited = true
		WHERE org_id = $1 AND device_id = $2 AND addr = $3 AND driver = $4`, orgID, deviceID, addr, driver)
	return err
}

// ResetInited clears inited for every device attached to deviceID, so the
// next text sends the power-on sequence again.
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
