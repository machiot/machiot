package pins

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/machiot/machiot/loopfmt"
	"github.com/machiot/machiot/profiles"
	"github.com/machiot/machiot/server/internal/audit"
	"github.com/machiot/machiot/server/internal/live"
	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/store"
)

// ResyncChannel is the Postgres notification channel for a desired change
// that no command carries: the I²C bus. The payload is the device ID. The
// gateway closes that device's session, so the hello reply of its next
// connection carries the new desired state (protocol §3.2, §6.1).
const ResyncChannel = "device_resync"

// ErrBusInvalid means a bus setting the board cannot run, or one that would
// take a pin that has a desired mode.
var ErrBusInvalid = errors.New("invalid I2C bus")

func badBus(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrBusInvalid, fmt.Sprintf(format, a...))
}

// checkBus checks want against the board profile p.
func checkBus(p profiles.Profile, want msg.I2CBus) error {
	if !p.HasCap("i2c") || p.I2C == nil {
		return badBus("board %s has no I2C bus", p.ID)
	}
	if !p.I2C.Allows(want.SDA, want.SCL, want.HZ) {
		return badBus("sda %d, scl %d at %d Hz is not an I2C bus of board %s", want.SDA, want.SCL, want.HZ, p.ID)
	}
	return nil
}

// PutBus turns the device's bus on at want, on board p. Neither pin may have
// a desired mode other than input; a desired input (what the pin is anyway)
// is cleared, so the server never sends a pin entry on a bus pin.
func (s *Service) PutBus(ctx context.Context, orgID, deviceID string, p profiles.Profile, want msg.I2CBus) (Bus, error) {
	if err := checkBus(p, want); err != nil {
		return Bus{}, fmt.Errorf("pins: put bus: %w", err)
	}
	want.Err = "" // reported by the device, never desired
	b, err := s.changeBus(ctx, orgID, deviceID, &want)
	if err != nil {
		return Bus{}, fmt.Errorf("pins: put bus: %w", err)
	}
	s.Events.Record(ctx, audit.Event{OrgID: orgID, Kind: audit.I2CBusSet, SubjectID: deviceID,
		Detail: fmt.Sprintf("sda %d scl %d %d Hz", want.SDA, want.SCL, want.HZ)})
	return b, nil
}

// DeleteBus turns the device's bus off. The reported bus stays until the
// device's next state, so the result is pending until then.
func (s *Service) DeleteBus(ctx context.Context, orgID, deviceID string) (Bus, error) {
	b, err := s.changeBus(ctx, orgID, deviceID, nil)
	if err != nil {
		return Bus{}, fmt.Errorf("pins: delete bus: %w", err)
	}
	s.Events.Record(ctx, audit.Event{OrgID: orgID, Kind: audit.I2CBusOff, SubjectID: deviceID})
	return b, nil
}

// changeBus stores want (nil: off) after the pin check, asks the gateway to
// resync the device, and tells live sockets the pins changed.
func (s *Service) changeBus(ctx context.Context, orgID, deviceID string, want *msg.I2CBus) (Bus, error) {
	var b Bus
	err := store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		// The device row serialises this with a loop Save, which checks the bus and the bus pins.
		if _, err := tx.Exec(ctx, `SELECT 1 FROM devices WHERE id = $1 FOR UPDATE`, deviceID); err != nil {
			return err
		}
		if want != nil {
			var pin int
			var mode string
			err := tx.QueryRow(ctx, `SELECT pin, mode FROM pins
				WHERE org_id = $1 AND device_id = $2 AND pin IN ($3, $4) AND mode IS NOT NULL AND mode <> 'input'
				ORDER BY pin LIMIT 1`, orgID, deviceID, want.SDA, want.SCL).Scan(&pin, &mode)
			if err == nil {
				return badBus("pin %d is in %s mode; set it to input first", pin, mode)
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			var used []int32
			err = tx.QueryRow(ctx, `SELECT pins FROM loops WHERE device_id = $1`, deviceID).Scan(&used)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			for _, p := range used {
				if int(p) == want.SDA || int(p) == want.SCL {
					return badBus("pin %d is used by the device's loop; save and deploy a loop without it first", p)
				}
			}
			if _, err := tx.Exec(ctx, `UPDATE pins SET mode = NULL, desired_value = NULL, failsafe_value = NULL,
				updated_at = now() WHERE org_id = $1 AND device_id = $2 AND pin IN ($3, $4) AND mode = 'input'`,
				orgID, deviceID, want.SDA, want.SCL); err != nil {
				return err
			}
		}
		if want == nil { // the bus off ends every stream
			var i2c bool
			err := tx.QueryRow(ctx, `SELECT i2c FROM loops WHERE device_id = $1`, deviceID).Scan(&i2c)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			if i2c {
				return badBus("the device's loop uses the I2C bus; save and deploy a loop without I2C nodes first")
			}
			if _, err := tx.Exec(ctx, `UPDATE device_i2c_devices SET stream_ms = NULL
				WHERE org_id = $1 AND device_id = $2 AND stream_ms IS NOT NULL`, orgID, deviceID); err != nil {
				return err
			}
		}
		if err := SetBus(ctx, tx, orgID, deviceID, want); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `SELECT pg_notify($1, $2)`, ResyncChannel, deviceID); err != nil {
			return err
		}
		var err error
		b, err = GetBus(ctx, tx, orgID, deviceID)
		return err
	})
	if err != nil {
		return Bus{}, err
	}
	s.Live.Publish(orgID, live.Event{Type: live.TypePins, DeviceID: deviceID})
	return b, nil
}

// OnBus maps each pin node (by slot) that uses pin b.SDA or b.SCL to that pin.
func OnBus(nodes []loopfmt.Node, b msg.I2CBus) map[int]int {
	out := map[int]int{}
	for i, nd := range nodes {
		if p := int(nd.P[0]); loopfmt.PinMode(nd) != "" && (p == b.SDA || p == b.SCL) {
			out[i] = p
		}
	}
	return out
}
