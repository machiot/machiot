package commands

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/store"
)

// backoff is true when a command may be sent again: never sent, or sent at
// least min(2^attempts, 60) seconds before $1, the current time. The exponent
// is capped at 6 (2^6 > 60) because Postgres evaluates power() before least()
// and overflows near 1024 attempts.
const backoff = `(sent_at IS NULL OR sent_at + make_interval(secs => least(power(2, least(attempts, 6)), 60)) <= $1)`

// Envelope returns the command as a cmd envelope (protocol §3.7). The
// gateway sets TS and Seq when it sends it.
func (c Command) Envelope() (msg.Envelope, error) {
	return msg.WithBody(msg.Envelope{V: msg.Version, ID: c.ID, T: msg.TypeCmd, Exp: c.Exp.Unix()},
		msg.Cmd{N: c.Name, A: c.Args})
}

// Due returns the device's pending commands that should be sent now and
// records the send (attempts+1, sent_at = now) in the same statement. With
// reconnect every pending, unexpired command is due, whatever its back-off.
func (s *Service) Due(ctx context.Context, orgID, deviceID string, reconnect bool) ([]Command, error) {
	var out []Command
	err := store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `WITH due AS (
				UPDATE commands SET attempts = attempts + 1, sent_at = $1
				WHERE org_id = $2 AND device_id = $3 AND status = 'pending' AND exp > $1
				  AND ($4::boolean OR `+backoff+`)
				RETURNING `+cols+`)
			SELECT * FROM due ORDER BY id`, s.now(), orgID, deviceID, reconnect)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Command, error) { return scan(r) })
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("commands: due: %w", err)
	}
	return out, nil
}

// DueDevices returns the IDs of devices, in every organisation, that have a
// command due now. It marks nothing sent; the caller calls Due per device.
func (s *Service) DueDevices(ctx context.Context) ([]string, error) {
	var ids []string
	err := store.System(ctx, s.pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT DISTINCT device_id FROM commands
			WHERE status = 'pending' AND exp > $1 AND `+backoff+`
			ORDER BY device_id`, s.now())
		if err != nil {
			return err
		}
		ids, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("commands: due devices: %w", err)
	}
	return ids, nil
}

// ExpireDue marks every pending command whose exp has passed as expired, in
// all organisations, publishes each one and returns how many it marked.
// acked_at stays NULL, so a late ack from the device still replaces the status.
func (s *Service) ExpireDue(ctx context.Context) (int64, error) {
	var expired []Command
	err := store.System(ctx, s.pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `UPDATE commands SET status = 'expired'
			WHERE status = 'pending' AND exp <= $1 RETURNING `+cols, s.now())
		if err != nil {
			return err
		}
		expired, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Command, error) { return scan(r) })
		return err
	})
	if err != nil {
		return 0, fmt.Errorf("commands: expire: %w", err)
	}
	for _, c := range expired {
		s.publish(c)
	}
	return int64(len(expired)), nil
}

// RunSweeper calls ExpireDue every period until ctx ends.
func (s *Service) RunSweeper(ctx context.Context, every time.Duration, log *slog.Logger) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		n, err := s.ExpireDue(ctx)
		switch {
		case err != nil && ctx.Err() == nil:
			log.Error("command sweeper", "err", err)
		case n > 0:
			log.Debug("commands expired", "count", n)
		}
	}
}
