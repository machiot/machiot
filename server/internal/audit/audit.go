// Package audit is the security event log (docs/security.md).
package audit

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/oklog/ulid/v2"

	"github.com/machiot/machiot/server/internal/httpserver"
	"github.com/machiot/machiot/server/internal/store"
)

// Event kinds. Detail says more: the reason for login_failed ("password" or
// "totp"), the name of a created token.
const (
	LoginSucceeded       = "login_succeeded"
	LoginFailed          = "login_failed"
	TOTPEnabled          = "totp_enabled"
	TOTPDisabled         = "totp_disabled"
	PasswordChanged      = "password_changed"
	PasswordChangeFailed = "password_change_failed"
	TokenCreated         = "token_created"
	TokenRevoked         = "token_revoked"
	DeviceProvisioned    = "device_provisioned"
	DeviceRevoked        = "device_revoked"
	DeviceRenamed        = "device_renamed"
	UserAdded            = "user_added"
	RoleChanged          = "role_changed"
	UserDeleted          = "user_deleted"
	FirmwareUploaded     = "firmware_uploaded"
	OTARolloutStarted    = "ota_rollout_started"
	OTARolloutCancelled  = "ota_rollout_cancelled"
	LoopSaved            = "loop_saved" // Detail: the source id
	PanelCreated         = "panel_created"
	PanelSaved           = "panel_saved"
	PanelDeleted         = "panel_deleted"
	PanelsOrdered        = "panels_ordered"
	PanelSharingSet      = "panel_sharing_set"
	PanelLinkRegenerated = "panel_link_regenerated"
	PanelPublicAct       = "panel_public_act"
	LoopRunSet           = "loop_run_set"   // Detail: run or stop
	LoopParamSet         = "loop_param_set" // Detail: name=value
	LoopInputForced      = "loop_input_forced" // Detail: pin=value, or pin=released
	LoopDeleted          = "loop_deleted"
	DeployStarted        = "deploy_started" // Detail: the image version
	I2CBusSet            = "i2c_bus_set"
	I2CBusOff            = "i2c_bus_off"
	I2CDeviceAttached    = "i2c_device_attached"
	I2CDeviceDetached    = "i2c_device_detached"
	I2CStreamSet         = "i2c_stream_set"
)

// MaxPage is the most events List returns at once.
const MaxPage = 100

// Event is one row of the log. It never holds a secret.
type Event struct {
	ID        string    `json:"id"`
	OrgID     string    `json:"-"`
	Kind      string    `json:"kind"`
	ActorID   string    `json:"actor_id,omitempty"`
	SubjectID string    `json:"subject_id,omitempty"`
	IP        string    `json:"ip,omitempty"`
	Detail    string    `json:"detail,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// Log writes and reads security events.
type Log struct {
	pool *pgxpool.Pool
	log  *slog.Logger
}

func New(pool *pgxpool.Pool, log *slog.Logger) *Log {
	return &Log{pool: pool, log: log}
}

type actorKey struct{}

// WithActor marks ctx as acting for userID; users.Require and users.Allow
// call it, so services deeper down record who acted without being told.
func WithActor(ctx context.Context, userID string) context.Context {
	return context.WithValue(ctx, actorKey{}, userID)
}

// ActorFrom returns the user ID WithActor stored, or "".
func ActorFrom(ctx context.Context) string {
	id, _ := ctx.Value(actorKey{}).(string)
	return id
}

// Record stores e. A nil Log records nothing. A failed write is logged, not
// returned: a broken log must not stop sign-ins. It runs even when the
// request was cancelled, so an attacker cannot hang up to skip the record.
func (l *Log) Record(ctx context.Context, e Event) {
	if l == nil {
		return
	}
	if e.IP == "" {
		e.IP = httpserver.ClientIP(ctx)
	}
	if e.ActorID == "" {
		e.ActorID = ActorFrom(ctx)
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	err := store.InOrg(ctx, l.pool, e.OrgID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO security_events (id, org_id, kind, actor_id, subject_id, ip, detail)
			VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			ulid.Make().String(), e.OrgID, e.Kind, e.ActorID, e.SubjectID, e.IP, e.Detail)
		return err
	})
	if err != nil {
		l.log.Error("security event not recorded", "kind", e.Kind, "org_id", e.OrgID, "err", err)
	}
}

// List returns orgID's events newest first: at most limit (1..MaxPage+1, else
// MaxPage), and only those older than the event ID before when it is set.
// MaxPage+1 leaves room for the HTTP handler's look-ahead row.
func (l *Log) List(ctx context.Context, orgID, before string, limit int) ([]Event, error) {
	if limit < 1 || limit > MaxPage+1 {
		limit = MaxPage
	}
	out := []Event{}
	err := store.InOrg(ctx, l.pool, orgID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, org_id, kind, actor_id, subject_id, ip, detail, created_at
			FROM security_events WHERE org_id = $1 AND ($2 = '' OR id < $2)
			ORDER BY id DESC LIMIT $3`, orgID, before, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var e Event
			if err := rows.Scan(&e.ID, &e.OrgID, &e.Kind, &e.ActorID, &e.SubjectID, &e.IP, &e.Detail, &e.CreatedAt); err != nil {
				return err
			}
			out = append(out, e)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("audit: list %s: %w", orgID, err)
	}
	return out, nil
}
