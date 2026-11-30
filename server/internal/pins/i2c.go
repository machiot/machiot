package pins

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/store"
)

// Bus is a device's I²C bus. Desired nil is off. Reported nil
// means the device reports no bus; Reported.Err that it refused the setting.
type Bus struct {
	Desired   *msg.I2CBus
	Reported  *msg.I2CBus
	UpdatedAt time.Time // zero when the device has no bus row
}

// Pending reports whether the device has not yet reported the desired bus.
// A refused bus (Reported.Err set) is not pending: the device has answered.
func (b Bus) Pending() bool {
	if b.Desired == nil || b.Reported == nil {
		return (b.Desired == nil) != (b.Reported == nil)
	}
	return b.Desired.SDA != b.Reported.SDA || b.Desired.SCL != b.Reported.SCL || b.Desired.HZ != b.Reported.HZ
}

// Bus returns the device's bus. An unknown device, or another organisation's,
// has Bus{}: callers that must tell them apart check the device first.
func (s *Service) Bus(ctx context.Context, orgID, deviceID string) (Bus, error) {
	var b Bus
	err := store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		var err error
		b, err = GetBus(ctx, tx, orgID, deviceID)
		return err
	})
	if err != nil {
		return Bus{}, fmt.Errorf("pins: bus: %w", err)
	}
	return b, nil
}

// GetBus reads the device's bus inside tx. No row is Bus{}.
func GetBus(ctx context.Context, tx pgx.Tx, orgID, deviceID string) (Bus, error) {
	var b Bus
	var sda, scl, hz *int
	var reported *string
	err := tx.QueryRow(ctx, `SELECT sda, scl, hz, reported::text, updated_at FROM device_i2c
		WHERE org_id = $1 AND device_id = $2`, orgID, deviceID).Scan(&sda, &scl, &hz, &reported, &b.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Bus{}, nil
	}
	if err != nil {
		return Bus{}, err
	}
	if sda != nil { // the CHECK constraint sets all three or none
		b.Desired = &msg.I2CBus{SDA: *sda, SCL: *scl, HZ: *hz}
	}
	if reported != nil {
		var r msg.I2CBus
		if err := json.Unmarshal([]byte(*reported), &r); err != nil {
			return Bus{}, err
		}
		b.Reported = &r
	}
	return b, nil
}

// SetBus records the desired bus inside tx; nil turns it off. The reported
// bus is kept. ErrNotFound when the device is not one of orgID's. The caller
// has checked want against the board profile.
func SetBus(ctx context.Context, tx pgx.Tx, orgID, deviceID string, want *msg.I2CBus) error {
	var sda, scl, hz *int
	if want != nil {
		sda, scl, hz = &want.SDA, &want.SCL, &want.HZ
	}
	tag, err := tx.Exec(ctx, `INSERT INTO device_i2c (org_id, device_id, sda, scl, hz)
		SELECT org_id, id, $3::int, $4::int, $5::int FROM devices WHERE id = $2 AND org_id = $1
		ON CONFLICT (org_id, device_id) DO UPDATE SET
			sda = excluded.sda, scl = excluded.scl, hz = excluded.hz, updated_at = now()`,
		orgID, deviceID, sda, scl, hz)
	return written(tag.RowsAffected(), err)
}

// reportBus stores the bus a state snapshot reports inside tx; nil means the
// device runs none. A device with no row and no bus gets no row.
func reportBus(ctx context.Context, tx pgx.Tx, orgID, deviceID string, got *msg.I2CBus) error {
	if got == nil {
		_, err := tx.Exec(ctx, `UPDATE device_i2c SET reported = NULL, updated_at = now()
			WHERE org_id = $1 AND device_id = $2 AND reported IS NOT NULL`, orgID, deviceID)
		return err
	}
	b, err := json.Marshal(got)
	if err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `INSERT INTO device_i2c (org_id, device_id, reported)
		SELECT org_id, id, $3::jsonb FROM devices WHERE id = $2 AND org_id = $1
		ON CONFLICT (org_id, device_id) DO UPDATE SET reported = excluded.reported, updated_at = now()`,
		orgID, deviceID, string(b))
	return written(tag.RowsAffected(), err)
}
