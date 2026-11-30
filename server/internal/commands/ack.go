package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"

	"github.com/jackc/pgx/v5"

	"github.com/machiot/machiot/server/internal/i2c/hd44780"
	"github.com/machiot/machiot/server/internal/i2c/ssd1306"
	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/pins"
	"github.com/machiot/machiot/server/internal/store"
)

var ErrDuplicate = errors.New("command already acked")

// rejectReasons are the rejection reasons of protocol v1 (§3.8). Any status
// may carry one.
var rejectReasons = map[msg.Reason]bool{
	msg.ReasonUnsupported: true, msg.ReasonReservedPin: true, msg.ReasonInputOnly: true,
	msg.ReasonOutOfRange: true, msg.ReasonInvalid: true, msg.ReasonBusy: true,
	msg.ReasonUnsupportedVersion: true,
}

// errorReasons are the I²C failures (protocol §3.8). They come only with s:"error".
var errorReasons = map[msg.Reason]bool{msg.ReasonNack: true, msg.ReasonBusError: true, msg.ReasonStorage: true}

func checkAck(a msg.Ack) error {
	switch a.S {
	case msg.StatusOK, msg.StatusExpired:
	case msg.StatusRejected, msg.StatusError:
		if a.R == "" {
			return invalid("ack %q needs a reason", a.S)
		}
	default:
		return invalid("ack status %q", a.S)
	}
	if a.R != "" && !rejectReasons[a.R] && !(a.S == msg.StatusError && errorReasons[a.R]) {
		return invalid("ack reason %q with status %q", a.R, a.S)
	}
	if len(a.D) > 0 && !json.Valid(a.D) {
		return invalid("ack data is not JSON")
	}
	return nil
}

// Ack records the device's first ack of one of its commands. A later ack of
// the same command returns the stored command and ErrDuplicate.
func (s *Service) Ack(ctx context.Context, orgID, deviceID string, a msg.Ack) (Command, error) {
	if err := checkAck(a); err != nil {
		return Command{}, fmt.Errorf("commands: ack: %w", err)
	}
	var result *string
	if len(a.D) > 0 && string(a.D) != "null" {
		r := string(a.D)
		result = &r
	}
	var c Command
	var after func()
	err := store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		var err error
		c, err = scan(tx.QueryRow(ctx, `UPDATE commands
			SET status = $4, reason = $5, result = $6::jsonb, acked_at = $7
			WHERE id = $1 AND org_id = $2 AND device_id = $3 AND acked_at IS NULL
			RETURNING `+cols, a.Ref, orgID, deviceID, string(a.S), string(a.R), result, s.now()))
		if errors.Is(err, pgx.ErrNoRows) {
			c, err = scan(tx.QueryRow(ctx, `SELECT `+cols+` FROM commands
				WHERE id = $1 AND org_id = $2 AND device_id = $3`, a.Ref, orgID, deviceID))
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			if err != nil {
				return err
			}
			return ErrDuplicate
		}
		if err != nil {
			return err
		}
		if _, ok := serviceOnly[c.Name]; ok && s.OnAck != nil {
			after, err = s.OnAck(ctx, tx, c)
			return err
		}
		return report(ctx, tx, c)
	})
	switch {
	case errors.Is(err, ErrDuplicate):
		return c, fmt.Errorf("commands: ack %s: %w", a.Ref, err)
	case err != nil:
		return Command{}, fmt.Errorf("commands: ack %s: %w", a.Ref, err)
	}
	s.publish(c)
	if after != nil {
		after()
	}
	return c, nil
}

// report records the pin state an ok ack confirms: the value the device
// returned in d.v, or else the value the command asked for.
func report(ctx context.Context, tx pgx.Tx, c Command) error {
	if _, ok := serviceOnly[c.Name]; ok { // the sending service checked it; validate refuses these
		return nil
	}
	switch c.Status {
	case msg.StatusOK:
	case msg.StatusRejected, msg.StatusError:
		return rollBack(ctx, tx, c)
	default: // expired keeps the desired state
		return nil
	}
	a, _, err := validate(c.Name, c.Args)
	if err != nil {
		return err // cannot happen: Create stored only valid arguments
	}
	var d struct {
		V json.RawMessage `json:"v"`
	}
	_ = json.Unmarshal(c.Result, &d) // a result that is not an object has no v
	// d.v is untrusted: a value outside the command's range is ignored, never
	// an error, or the ack would roll back and the command stay pending.
	v, ok := number(d.V)
	switch c.Name {
	case "pin.write":
		if !ok || v < 0 || v > 1 {
			v, _ = binary(a.V)
		}
		return pins.SetReported(ctx, tx, c.OrgID, c.DeviceID, a.P, "", &v)
	case "pwm.set":
		if !ok || v < 0 || v > maxDuty {
			v = a.Duty
		}
		return pins.SetReported(ctx, tx, c.OrgID, c.DeviceID, a.P, msg.ModePWM, &v)
	case "pin.read":
		if !ok || v < 0 || v > math.MaxInt32 {
			return nil
		}
		return pins.SetReported(ctx, tx, c.OrgID, c.DeviceID, a.P, "", &v)
	case "pin.mode":
		return pins.SetReported(ctx, tx, c.OrgID, c.DeviceID, a.P, a.M, nil)
	case "i2c.xfer":
		// The display is inited once its power-on sequence acks ok.
		switch {
		case len(a.Ops) == 0:
		case ssd1306.IsInit(a.Ops[0]):
			return pins.SetInited(ctx, tx, c.OrgID, c.DeviceID, *a.A, "ssd1306")
		case hd44780.IsInit(a.Ops[0]):
			return pins.SetInited(ctx, tx, c.OrgID, c.DeviceID, *a.A, "hd44780")
		}
	}
	return nil
}

// rollBack undoes the desired pin state a refused command asked for. Kept, it would go out with the full desired state on every hello and
// be refused again.
func rollBack(ctx context.Context, tx pgx.Tx, c Command) error {
	a, _, err := validate(c.Name, c.Args)
	if err != nil {
		return err // cannot happen: Create stored only valid arguments
	}
	switch c.Name {
	case "pin.write":
		v, _ := binary(a.V)
		return pins.RollBack(ctx, tx, c.OrgID, c.DeviceID, a.P, msg.ModeOutput, &v)
	case "pwm.set":
		return pins.RollBack(ctx, tx, c.OrgID, c.DeviceID, a.P, msg.ModePWM, &a.Duty)
	case "pin.mode":
		return pins.RollBack(ctx, tx, c.OrgID, c.DeviceID, a.P, a.M, nil)
	}
	return nil
}

// number reads an integer. Absent, null and any other type are not numbers.
func number(raw json.RawMessage) (int, bool) {
	if len(raw) == 0 || string(raw) == "null" {
		return 0, false
	}
	var n int
	if json.Unmarshal(raw, &n) != nil {
		return 0, false
	}
	return n, true
}
