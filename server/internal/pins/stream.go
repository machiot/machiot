package pins

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/machiot/machiot/server/internal/audit"
	"github.com/machiot/machiot/server/internal/i2c"
	"github.com/machiot/machiot/server/internal/i2c/ads1115"
	"github.com/machiot/machiot/server/internal/live"
	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/store"
)

var Streamers = map[string]i2c.Streamer{"ads1115": ads1115.Driver{}}

var (
	ErrStreamInvalid = errors.New("invalid I2C stream")
	ErrNotStreamable = errors.New("I2C device cannot stream")
	ErrBusOff        = errors.New("I2C bus is off")
	ErrJobLimit      = errors.New("I2C job limit")
)

func (s *Service) SetStream(ctx context.Context, orgID, deviceID string, maxXfer, addr int, ms *int, setMS bool, rng *int) (Attached, error) {
	if (rng != nil && (*rng < 0 || *rng > 5)) || (ms != nil && (*ms < msg.I2CEveryMin || *ms > msg.I2CEveryMax)) {
		return Attached{}, fmt.Errorf("pins: set stream: %w: stream_ms must be null or %d-%d, range 0-5",
			ErrStreamInvalid, msg.I2CEveryMin, msg.I2CEveryMax)
	}
	var a Attached
	err := store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		old, err := scanAttached(tx.QueryRow(ctx, `SELECT `+attachedCols+` FROM device_i2c_devices
			WHERE org_id = $1 AND device_id = $2 AND addr = $3 FOR UPDATE`, orgID, deviceID, addr))
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if Streamers[old.Driver] == nil {
			return fmt.Errorf("%w: %s", ErrNotStreamable, old.Driver)
		}
		if !setMS {
			ms = old.StreamMS
		}
		r := old.Range
		if rng != nil {
			r = *rng
		}
		if ms != nil {
			b, err := GetBus(ctx, tx, orgID, deviceID)
			if err != nil {
				return err
			}
			if b.Desired == nil {
				return ErrBusOff
			}
		}
		a, err = scanAttached(tx.QueryRow(ctx, `UPDATE device_i2c_devices SET stream_ms = $4, "range" = $5
			WHERE org_id = $1 AND device_id = $2 AND addr = $3 RETURNING `+attachedCols, orgID, deviceID, addr, ms, r))
		if err != nil {
			return err
		}
		jobs, err := streamJobs(ctx, tx, orgID, deviceID)
		if err != nil {
			return err
		}
		if r := msg.CheckJobs(jobs, maxXfer); r != "" {
			return fmt.Errorf("%w: %s", ErrJobLimit, r)
		}
		if old.StreamMS == nil && ms == nil {
			return nil
		}
		_, err = tx.Exec(ctx, `SELECT pg_notify($1, $2)`, ResyncChannel, deviceID)
		return err
	})
	if err != nil {
		return Attached{}, fmt.Errorf("pins: set stream: %w", err)
	}
	every := "off"
	if ms != nil {
		every = fmt.Sprintf("every %d ms", *ms)
	}
	s.Events.Record(ctx, audit.Event{OrgID: orgID, Kind: audit.I2CStreamSet, SubjectID: deviceID,
		Detail: fmt.Sprintf("%s at %d: %s, range %d", a.Driver, a.Addr, every, a.Range)})
	s.Live.Publish(orgID, live.Event{Type: live.TypePins, DeviceID: deviceID})
	return a, nil
}

func streamJobs(ctx context.Context, tx pgx.Tx, orgID, deviceID string) ([]msg.I2CJob, error) {
	rows, err := tx.Query(ctx, `SELECT `+attachedCols+` FROM device_i2c_devices
		WHERE org_id = $1 AND device_id = $2 AND stream_ms IS NOT NULL ORDER BY addr`, orgID, deviceID)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Attached, error) { return scanAttached(r) })
	if err != nil {
		return nil, err
	}
	var jobs []msg.I2CJob
	for _, a := range list {
		if st := Streamers[a.Driver]; st != nil {
			jobs = append(jobs, msg.I2CJob{J: a.Addr, A: a.Addr, Every: *a.StreamMS,
				Ops: st.Job(a.Addr, i2c.Settings{Range: a.Range})})
		}
	}
	return jobs, nil
}
