package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/machiot/machiot/profiles"
	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/pins"
)

// ErrDevice means a well-formed command that the device cannot run: its
// board, its I²C bus or its envelope limit forbids it.
var ErrDevice = errors.New("command does not fit the device")

func unfit(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrDevice, fmt.Sprintf(format, a...))
}

// pinCommands take a pin number in p.
var pinCommands = map[string]bool{"pin.read": true, "pin.write": true, "pin.mode": true, "pwm.set": true}

// fits checks a validated command against the board profile p and the
// desired bus (nil: off). The device would reject the same commands
// (protocol §3.2, §4), so refusing them here saves a round trip.
func fits(p profiles.Profile, bus *msg.I2CBus, name string, a Args) error {
	if pinCommands[name] && bus != nil && (a.P == bus.SDA || a.P == bus.SCL) {
		return unfit("pin %d is used by the I2C bus", a.P)
	}
	if !strings.HasPrefix(name, "i2c.") {
		return nil
	}
	if !p.HasCap("i2c") || p.I2C == nil {
		return unfit("board %s has no I2C bus", p.ID)
	}
	if bus == nil {
		return unfit("the I2C bus is off; turn it on with PUT /api/v1/devices/{id}/i2c")
	}
	if name == "i2c.xfer" {
		if err := (msg.I2CXfer{A: a.A, Ops: a.Ops}).Check(p.I2C.MaxXfer); err != nil {
			return unfit("%v (board %s max_xfer %d)", err, p.ID, p.I2C.MaxXfer)
		}
	}
	return nil
}

// fitsEnvelope checks that c, as the gateway sends it, is at most max bytes
// (the board's max_envelope). TS and Seq get their widest values, so the
// gateway's stamp can never push an accepted command over.
func fitsEnvelope(c Command, max int) error {
	e, err := c.Envelope()
	if err != nil {
		return err
	}
	e.TS, e.Seq = c.Exp.Unix(), math.MaxUint64
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	if len(b) > max {
		return unfit("the command envelope is %d bytes, over the board's max_envelope of %d", len(b), max)
	}
	return nil
}

// board returns the profile of an active device of orgID, its desired bus
// (nil: off) and its caps: the hello caps, or the profile's before the first
// hello. Read inside tx. ErrNotFound when the device is not one.
func board(ctx context.Context, tx pgx.Tx, orgID, deviceID string) (profiles.Profile, *msg.I2CBus, []string, error) {
	var id string
	var caps []string
	err := tx.QueryRow(ctx, `SELECT board_profile, caps FROM devices WHERE id = $1 AND org_id = $2 AND status = 'active'`,
		deviceID, orgID).Scan(&id, &caps)
	if errors.Is(err, pgx.ErrNoRows) {
		return profiles.Profile{}, nil, nil, ErrNotFound
	}
	if err != nil {
		return profiles.Profile{}, nil, nil, err
	}
	p, err := profiles.Load(id)
	if err != nil {
		return profiles.Profile{}, nil, nil, err
	}
	if caps == nil {
		caps = p.Caps // never said hello: what the board can do
	}
	bus, err := pins.GetBus(ctx, tx, orgID, deviceID)
	return p, bus.Desired, caps, err
}
