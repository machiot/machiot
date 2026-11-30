package ota

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/machiot/machiot/server/internal/commands"
	"github.com/machiot/machiot/server/internal/devices"
	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/store"
)

// TickEvery is how often queued jobs are started and stuck ones failed.
const TickEvery = 5 * time.Second

// StartArgs are ota.start's arguments (protocol §4).
type StartArgs struct {
	URL    string `json:"url"`
	Ver    string `json:"ver"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"` // hex
	Sig    string `json:"sig"`    // base64 ASN.1 DER
}

// lockSQL serialises Tick and Cancel: Cancel takes it before it changes a
// job, so a cancelled job is never started by a Tick that raced it.
const lockSQL = `SELECT pg_advisory_xact_lock(hashtext('ota_rollouts'))`

const (
	failRefused = `UPDATE ota_jobs j SET status = 'failed', finished_at = now(),
		reason = CASE WHEN c.status = 'pending' THEN 'expired'
		              WHEN c.reason = '' THEN c.status
		              ELSE c.status || ': ' || c.reason END
		FROM commands c
		WHERE j.status = 'sent' AND c.id = j.command_id
		  AND (c.status IN ('rejected', 'error', 'expired') OR (c.status = 'pending' AND c.exp < now()))
		RETURNING ` + jobCols
	failLate = `UPDATE ota_jobs j SET status = 'failed', reason = 'timeout', finished_at = now()
		WHERE j.status = 'sent' AND j.started_at < now() - make_interval(secs => $1) RETURNING ` + jobCols
	failRevoked = `UPDATE ota_jobs j SET status = 'failed', reason = 'device revoked', finished_at = now()
		FROM devices d WHERE j.status = 'queued' AND d.id = j.device_id AND d.status <> 'active'
		RETURNING ` + jobCols
	// startable lists queued jobs on online devices, oldest first, up to
	// $1 minus the jobs already sent, per organisation.
	startable = `WITH busy AS (
		    SELECT org_id, count(*) AS n FROM ota_jobs WHERE status = 'sent' GROUP BY org_id),
		cand AS (
		    SELECT j.id, j.org_id, j.rollout_id, j.device_id, j.firmware_id,
		           row_number() OVER (PARTITION BY j.org_id ORDER BY j.id) AS rn
		    FROM ota_jobs j JOIN devices d ON d.id = j.device_id
		    WHERE j.status = 'queued' AND d.online AND d.status = 'active')
		SELECT c.id, c.org_id, c.rollout_id, c.device_id, f.id, f.version, f.size, f.sha256, f.signature
		FROM cand c JOIN firmware f ON f.id = c.firmware_id LEFT JOIN busy b ON b.org_id = c.org_id
		WHERE c.rn <= $1 - coalesce(b.n, 0)
		ORDER BY c.id`
)

// Tick advances every organisation's rollouts.
//
// ponytail: one transaction under one global advisory lock, so several
// machiotd instances do not start the same job twice. Fine for thousands of
// jobs a tick; split per organisation if a tick grows slow.
func (r *Rollouts) Tick(ctx context.Context) error {
	var changed []Job
	err := store.System(ctx, r.pool, func(tx pgx.Tx) error {
		changed = nil
		if _, err := tx.Exec(ctx, lockSQL); err != nil {
			return err
		}
		for _, q := range []struct {
			sql  string
			args []any
		}{{failRefused, nil}, {failLate, []any{r.deadline.Seconds()}}, {failRevoked, nil}} {
			js, err := collectJobs(tx.Query(ctx, q.sql, q.args...))
			if err != nil {
				return err
			}
			changed = append(changed, js...)
		}
		started, err := r.start(ctx, tx)
		if err != nil {
			return err
		}
		changed = append(changed, started...)
		return finishRollouts(ctx, tx, "")
	})
	if err != nil {
		return fmt.Errorf("ota: tick: %w", err)
	}
	r.publish(changed)
	return nil
}

func (r *Rollouts) start(ctx context.Context, tx pgx.Tx) ([]Job, error) {
	type next struct {
		job, org, rollout, device string
		args                      StartArgs
	}
	rows, err := tx.Query(ctx, startable, r.max)
	if err != nil {
		return nil, err
	}
	ns, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (next, error) {
		var n next
		var fwID string
		var sig []byte
		err := row.Scan(&n.job, &n.org, &n.rollout, &n.device, &fwID, &n.args.Ver, &n.args.Size, &n.args.SHA256, &sig)
		n.args.URL, n.args.Sig = r.base+fwID, base64.StdEncoding.EncodeToString(sig)
		return n, err
	})
	if err != nil {
		return nil, err
	}
	var out []Job
	for _, n := range ns {
		args, err := json.Marshal(n.args)
		if err != nil {
			return nil, err
		}
		c, err := r.cmds.CreateOTA(ctx, tx, n.org, n.device, args, "rollout:"+n.rollout)
		if errors.Is(err, commands.ErrNotFound) {
			continue // revoked since the query; the next tick fails the job
		}
		if err != nil {
			return nil, err
		}
		js, err := collectJobs(tx.Query(ctx, `UPDATE ota_jobs j SET status = 'sent', command_id = $2, started_at = now()
			WHERE j.id = $1 AND j.status = 'queued' RETURNING `+jobCols, n.job, c.ID))
		if err != nil {
			return nil, err
		}
		if len(js) == 0 {
			// Unreachable under lockSQL. Failing the tick rolls back the
			// command too, so no ota.start is sent for a job that moved on.
			return nil, fmt.Errorf("job %s left the queue during the tick", n.job)
		}
		out = append(out, js...)
	}
	return out, nil
}

// finishRollouts marks running rollouts with no queued or sent job done;
// rolloutID "" checks all of them.
func finishRollouts(ctx context.Context, tx pgx.Tx, rolloutID string) error {
	_, err := tx.Exec(ctx, `UPDATE ota_rollouts r SET status = 'done', finished_at = now()
		WHERE r.status = 'running' AND ($1 = '' OR r.id = $1)
		  AND NOT EXISTS (SELECT 1 FROM ota_jobs j WHERE j.rollout_id = r.id AND j.status IN ('queued', 'sent'))`, rolloutID)
	return err
}

// Hello records the outcome of d's update from its hello. A nil r does
// nothing, for gateway tests without rollouts.
//
// The verdict counts only if the device booted after the job was sent
// (now - up > started_at), so a reconnect that reports the reset of an
// earlier update leaves the job sent. A failed job whose ota.start expired
// is settled the same way when the device runs the target version.
//
// ponytail: rolled_back needs the ota.start ack committed before the next
// hello (the device acks on the old connection, then reboots). The sim's
// 200 ms reboot delay covers it; a real device that reboots faster loses
// the verdict and the job times out as failed.
func (r *Rollouts) Hello(ctx context.Context, d devices.Device, h msg.Hello) error {
	if r == nil {
		return nil
	}
	var changed []Job
	err := store.InOrg(ctx, r.pool, d.OrgID, func(tx pgx.Tx) error {
		var err error
		changed, err = collectJobs(tx.Query(ctx, `UPDATE ota_jobs j SET finished_at = now(),
			status = CASE WHEN f.version = $3 THEN 'succeeded' ELSE 'rolled_back' END,
			reason = CASE WHEN f.version = $3 THEN '' ELSE 'reverted to ' || $3 END
			FROM firmware f, commands c
			WHERE j.org_id = $1 AND j.device_id = $2
			  AND (j.status = 'sent' OR (j.status = 'failed' AND j.reason = 'expired'))
			  AND f.id = j.firmware_id AND c.id = j.command_id
			  AND now() - make_interval(secs => $5) > j.started_at
			  AND (f.version = $3 OR (j.status = 'sent' AND c.status = 'ok' AND $4 = 'ota'))
			RETURNING `+jobCols, d.OrgID, d.ID, h.FW, h.Reset, float64(h.Up)))
		if err != nil || len(changed) == 0 {
			return err
		}
		return finishRollouts(ctx, tx, changed[0].RolloutID)
	})
	if err != nil {
		return fmt.Errorf("ota: hello from %s: %w", d.ID, err)
	}
	r.publish(changed)
	return nil
}

// Run ticks every interval until ctx ends.
func (r *Rollouts) Run(ctx context.Context, every time.Duration, log *slog.Logger) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if err := r.Tick(ctx); err != nil && ctx.Err() == nil {
			log.Error("ota rollouts", "err", err)
		}
	}
}
