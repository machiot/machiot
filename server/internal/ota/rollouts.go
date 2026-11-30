package ota

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/oklog/ulid/v2"

	"github.com/machiot/machiot/server/internal/audit"
	"github.com/machiot/machiot/server/internal/commands"
	"github.com/machiot/machiot/server/internal/config"
	"github.com/machiot/machiot/server/internal/live"
	"github.com/machiot/machiot/server/internal/store"
)

// DownloadBudget is how long a device may take from ota.start to its first
// hello on the new image, before ota.rollback_window starts counting.
//
// ponytail: one budget for every board and link. A 1.9 MiB image over a
// poor link can take longer; make it ota.download_timeout if jobs fail
// with "timeout" while devices were still downloading.
const DownloadBudget = 10 * time.Minute

var (
	ErrBadTarget = errors.New("ota: every device must be an active device of the organisation on the image's board")
	ErrNoDevices = errors.New("ota: no device needs this image: all run it already or have an update in progress")
)

type Rollout struct {
	ID         string         `json:"id"`
	FirmwareID string         `json:"firmware_id"`
	Board      string         `json:"board"`
	Version    string         `json:"version"`
	Status     string         `json:"status"` // running, done, cancelled
	CreatedBy  string         `json:"created_by"`
	CreatedAt  time.Time      `json:"created_at"`
	FinishedAt *time.Time     `json:"finished_at,omitempty"`
	Jobs       map[string]int `json:"jobs"` // job status -> count
}

// Job is one device's part of a rollout.
type Job struct {
	ID          string     `json:"id"`
	OrgID       string     `json:"-"`
	RolloutID   string     `json:"rollout_id"`
	DeviceID    string     `json:"device_id"`
	Status      string     `json:"status"` // queued, sent, succeeded, rolled_back, failed, cancelled
	FromVersion string     `json:"from_version"`
	CommandID   string     `json:"command_id,omitempty"`
	Reason      string     `json:"reason,omitempty"`
	StartedAt   *time.Time `json:"started_at,omitempty"`
	FinishedAt  *time.Time `json:"finished_at,omitempty"`
}

// Rollouts sends images to devices and tracks the result per device.
type Rollouts struct {
	Audit    *audit.Log
	Live     *live.Hub
	pool     *pgxpool.Pool
	cmds     *commands.Service
	base     string // download URL prefix; the image ID follows
	max      int    // devices updating at once per organisation
	deadline time.Duration
}

// NewRollouts serves images from server.public_url, the address devices
// already use for the platform.
func NewRollouts(pool *pgxpool.Pool, cmds *commands.Service, cfg config.Config) *Rollouts {
	return &Rollouts{
		pool: pool, cmds: cmds,
		base:     strings.TrimSuffix(cfg.Server.PublicURL, "/") + "/v1/device/firmware/",
		max:      cfg.OTA.MaxConcurrent,
		deadline: DownloadBudget + cfg.OTA.RollbackWindow,
	}
}

func (r *Rollouts) Create(ctx context.Context, orgID, firmwareID string, deviceIDs []string, createdBy string) (Rollout, error) {
	id := ulid.Make().String()
	var board, version string
	var n int
	err := store.InOrg(ctx, r.pool, orgID, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT board, version FROM firmware WHERE org_id = $1 AND id = $2`,
			orgID, firmwareID).Scan(&board, &version)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		var ids []string // nil: every device of the board
		if len(deviceIDs) > 0 {
			ids = slices.Compact(slices.Sorted(slices.Values(deviceIDs)))
			var ok int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM devices
				WHERE org_id = $1 AND id = ANY($2) AND status = 'active' AND board_profile = $3`,
				orgID, ids, board).Scan(&ok); err != nil {
				return err
			}
			if ok != len(ids) {
				return ErrBadTarget
			}
		}
		rows, err := tx.Query(ctx, `SELECT d.id, coalesce(d.fw_version, '') FROM devices d
			WHERE d.org_id = $1 AND d.status = 'active' AND d.board_profile = $2
			  AND coalesce(d.fw_version, '') <> $3 AND ($4::text[] IS NULL OR d.id = ANY($4))
			  AND NOT EXISTS (SELECT 1 FROM ota_jobs j WHERE j.device_id = d.id AND j.status IN ('queued', 'sent'))
			ORDER BY d.id`, orgID, board, version, ids)
		if err != nil {
			return err
		}
		var jobIDs, devs, froms []string
		for rows.Next() {
			var dev, from string
			if err := rows.Scan(&dev, &from); err != nil {
				return err
			}
			jobIDs, devs, froms = append(jobIDs, ulid.Make().String()), append(devs, dev), append(froms, from)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if n = len(devs); n == 0 {
			return ErrNoDevices
		}
		if _, err := tx.Exec(ctx, `INSERT INTO ota_rollouts (id, org_id, firmware_id, created_by) VALUES ($1, $2, $3, $4)`,
			id, orgID, firmwareID, createdBy); err != nil {
			return err
		}
		// ponytail: a concurrent Create for the same device fails on
		// ota_jobs_active and answers 500; map 23505 to ErrNoDevices if
		// operators hit it.
		_, err = tx.Exec(ctx, `INSERT INTO ota_jobs (id, org_id, rollout_id, device_id, firmware_id, from_version)
			SELECT t.j, $1, $2, t.d, $3, t.v FROM unnest($4::text[], $5::text[], $6::text[]) AS t (j, d, v)`,
			orgID, id, firmwareID, jobIDs, devs, froms)
		return err
	})
	if errors.Is(err, ErrNotFound) || errors.Is(err, ErrBadTarget) || errors.Is(err, ErrNoDevices) {
		return Rollout{}, err
	}
	if err != nil {
		return Rollout{}, fmt.Errorf("ota: create rollout: %w", err)
	}
	r.Audit.Record(ctx, audit.Event{OrgID: orgID, Kind: audit.OTARolloutStarted, SubjectID: id,
		Detail: fmt.Sprintf("%s %s to %d devices by %s", board, version, n, createdBy)})
	// Start what can start now. On error, the loop retries within TickEvery.
	_ = r.Tick(ctx)
	return r.Get(ctx, orgID, id)
}

const rolloutQuery = `SELECT r.id, r.firmware_id, f.board, f.version, r.status, r.created_by, r.created_at, r.finished_at,
	(SELECT coalesce(jsonb_object_agg(s.status, s.n), '{}'::jsonb)
	 FROM (SELECT status, count(*) AS n FROM ota_jobs WHERE rollout_id = r.id GROUP BY status) s)
	FROM ota_rollouts r JOIN firmware f ON f.id = r.firmware_id WHERE r.org_id = $1`

func scanRollout(row pgx.Row) (Rollout, error) {
	var ro Rollout
	err := row.Scan(&ro.ID, &ro.FirmwareID, &ro.Board, &ro.Version, &ro.Status, &ro.CreatedBy, &ro.CreatedAt, &ro.FinishedAt, &ro.Jobs)
	return ro, err
}

func (r *Rollouts) List(ctx context.Context, orgID string) ([]Rollout, error) {
	out := []Rollout{}
	err := store.InOrg(ctx, r.pool, orgID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, rolloutQuery+` ORDER BY r.id DESC LIMIT 100`, orgID)
		if err != nil {
			return err
		}
		list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Rollout, error) { return scanRollout(row) })
		out = append(out, list...)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("ota: list rollouts: %w", err)
	}
	return out, nil
}

func (r *Rollouts) Get(ctx context.Context, orgID, id string) (Rollout, error) {
	var ro Rollout
	err := store.InOrg(ctx, r.pool, orgID, func(tx pgx.Tx) error {
		var err error
		ro, err = scanRollout(tx.QueryRow(ctx, rolloutQuery+` AND r.id = $2`, orgID, id))
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Rollout{}, ErrNotFound
	}
	if err != nil {
		return Rollout{}, fmt.Errorf("ota: get rollout: %w", err)
	}
	return ro, nil
}

const jobCols = `j.id, j.org_id, j.rollout_id, j.device_id, j.status, j.from_version, j.command_id, j.reason, j.started_at, j.finished_at`

// collectJobs reads jobCols rows; it takes Query's results as they are.
func collectJobs(rows pgx.Rows, err error) ([]Job, error) {
	if err != nil {
		return nil, err
	}
	return pgx.AppendRows([]Job{}, rows, func(row pgx.CollectableRow) (Job, error) {
		var j Job
		err := row.Scan(&j.ID, &j.OrgID, &j.RolloutID, &j.DeviceID, &j.Status, &j.FromVersion, &j.CommandID, &j.Reason, &j.StartedAt, &j.FinishedAt)
		return j, err
	})
}

func (r *Rollouts) Jobs(ctx context.Context, orgID, id string) ([]Job, error) {
	var out []Job
	err := store.InOrg(ctx, r.pool, orgID, func(tx pgx.Tx) error {
		var err error
		out, err = collectJobs(tx.Query(ctx, `SELECT `+jobCols+` FROM ota_jobs j
			WHERE j.org_id = $1 AND j.rollout_id = $2 ORDER BY j.id`, orgID, id))
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("ota: list jobs: %w", err)
	}
	return out, nil
}

func (r *Rollouts) Cancel(ctx context.Context, orgID, id, by string) (Rollout, error) {
	var changed []Job
	cancelled := false
	err := store.InOrg(ctx, r.pool, orgID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, lockSQL); err != nil { // before Tick can start a job we cancel
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE ota_rollouts SET status = 'cancelled', finished_at = now()
			WHERE org_id = $1 AND id = $2 AND status = 'running'`, orgID, id)
		if err != nil || tag.RowsAffected() == 0 {
			return err // unknown or finished: Get below tells which
		}
		cancelled = true
		changed, err = collectJobs(tx.Query(ctx, `UPDATE ota_jobs j SET status = 'cancelled', finished_at = now()
			WHERE j.org_id = $1 AND j.rollout_id = $2 AND j.status = 'queued' RETURNING `+jobCols, orgID, id))
		return err
	})
	if err != nil {
		return Rollout{}, fmt.Errorf("ota: cancel rollout: %w", err)
	}
	if cancelled {
		r.Audit.Record(ctx, audit.Event{OrgID: orgID, Kind: audit.OTARolloutCancelled, SubjectID: id, Detail: "by " + by})
		r.publish(changed)
	}
	return r.Get(ctx, orgID, id)
}

// publish tells the organisation's live sockets about changed jobs. Call
// it after commit.
func (r *Rollouts) publish(js []Job) {
	for _, j := range js {
		r.Live.Publish(j.OrgID, live.Event{Type: live.TypeOTA, DeviceID: j.DeviceID, Data: j})
	}
}
