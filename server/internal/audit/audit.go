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
	LoopSaved            = "loop_saved"
	PanelCreated         = "panel_created"
	PanelSaved           = "panel_saved"
	PanelDeleted         = "panel_deleted"
	PanelsOrdered        = "panels_ordered"
	PanelSharingSet      = "panel_sharing_set"
	PanelLinkRegenerated = "panel_link_regenerated"
	PanelPublicAct       = "panel_public_act"
	LoopRunSet           = "loop_run_set"
	LoopParamSet         = "loop_param_set"
	LoopInputForced      = "loop_input_forced"
	LoopDeleted          = "loop_deleted"
	DeployStarted        = "deploy_started"
	I2CBusSet            = "i2c_bus_set"
	I2CBusOff            = "i2c_bus_off"
	I2CDeviceAttached    = "i2c_device_attached"
	I2CDeviceDetached    = "i2c_device_detached"
	I2CStreamSet         = "i2c_stream_set"
)

const MaxPage = 100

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

type Log struct {
	pool *pgxpool.Pool
	log  *slog.Logger
}

func New(pool *pgxpool.Pool, log *slog.Logger) *Log {
	return &Log{pool: pool, log: log}
}

type actorKey struct{}

func WithActor(ctx context.Context, userID string) context.Context {
	return context.WithValue(ctx, actorKey{}, userID)
}

func ActorFrom(ctx context.Context) string {
	id, _ := ctx.Value(actorKey{}).(string)
	return id
}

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
