// Package commands stores server-to-device commands and tracks each one until
// it is acked or expires (docs/protocol.md §6.2).
package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/oklog/ulid/v2"

	"github.com/machiot/machiot/server/internal/config"
	"github.com/machiot/machiot/server/internal/live"
	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/pins"
	"github.com/machiot/machiot/server/internal/store"
)

// NewChannel is the Postgres notification channel for new commands. The
// payload is the device ID.
const NewChannel = "command_new"

// Pending is the status of a command that is neither acked nor expired.
const Pending msg.Status = "pending"

var ErrNotFound = errors.New("command or device not found")

// ErrFeatureAbsent: the device's running image left out the module this command needs; it
// would ack unsupported. REST answers 409 feature_absent.
var ErrFeatureAbsent = errors.New("the device's firmware was built without this feature")

// capFor is the hello cap a command needs; "" for commands every build has.
func capFor(name string) string {
	switch {
	case name == "pwm.set":
		return "pwm"
	case strings.HasPrefix(name, "pin."):
		return "gpio"
	case strings.HasPrefix(name, "i2c."):
		return "i2c"
	case strings.HasPrefix(name, "task.") || strings.HasPrefix(name, "taskman."):
		return "taskman"
	case strings.HasPrefix(name, "loop."):
		return "loop"
	}
	return ""
}

// needCaps refuses name when caps, the device's hello caps, lack the feature it needs.
func needCaps(name string, caps []string) error {
	if c := capFor(name); c != "" && !slices.Contains(caps, c) {
		return fmt.Errorf("%w: %s needs %s", ErrFeatureAbsent, name, c)
	}
	return nil
}

// Command is a stored command and its outcome.
type Command struct {
	ID, OrgID, DeviceID, Name string
	Args                      json.RawMessage
	Status                    msg.Status
	Reason                    msg.Reason
	Result                    json.RawMessage
	Exp                       time.Time
	CreatedBy                 string
	CreatedAt                 time.Time
	AckedAt                   *time.Time
	Attempts                  int
	SentAt                    *time.Time
}

// cols are read as text where pgx's jsonb handling would add surprises.
const cols = `id, org_id, device_id, name, args::text, status, reason, result::text,
	exp, created_by, created_at, acked_at, attempts, sent_at`

func scan(row pgx.Row) (Command, error) {
	var c Command
	var args, status, reason string
	var result *string
	err := row.Scan(&c.ID, &c.OrgID, &c.DeviceID, &c.Name, &args, &status, &reason, &result,
		&c.Exp, &c.CreatedBy, &c.CreatedAt, &c.AckedAt, &c.Attempts, &c.SentAt)
	c.Args, c.Status, c.Reason = compact(args), msg.Status(status), msg.Reason(reason)
	if result != nil {
		c.Result = compact(*result)
	}
	return c, err
}

// compact removes the spaces Postgres puts in jsonb text output.
func compact(s string) json.RawMessage {
	var b bytes.Buffer
	if json.Compact(&b, []byte(s)) != nil {
		return json.RawMessage(s)
	}
	return b.Bytes()
}

// New describes a command to create. TTL 0 means commands.default_ttl.
type New struct {
	Name      string
	Args      json.RawMessage
	TTL       time.Duration
	CreatedBy string
}

// Service creates and tracks commands.
type Service struct {
	pool *pgxpool.Pool
	cfg  config.Commands
	now  func() time.Time
	// Live receives command status changes; nil publishes nothing.
	Live *live.Hub
	// OnAck, when set, sees the ack of every serviceOnly command inside the
	// ack's transaction (validate refuses these, so report skips them). The
	// func it returns, if any, runs after the commit. Set by the loop service.
	OnAck func(ctx context.Context, tx pgx.Tx, c Command) (func(), error)
}

func NewService(pool *pgxpool.Pool, cfg config.Commands) *Service {
	return &Service{pool: pool, cfg: cfg, now: time.Now}
}

// Create validates and stores a command for an active device of orgID,
// records the desired pin state it asks for, and notifies NewChannel when
// the transaction commits. ErrInvalid for a malformed command, ErrDevice for
// one the device's board, bus or envelope limit forbids.
func (s *Service) Create(ctx context.Context, orgID, deviceID string, n New) (Command, error) {
	a, args, err := validate(n.Name, n.Args)
	if err != nil {
		return Command{}, fmt.Errorf("commands: create: %w", err)
	}
	ttl, err := s.ttl(n.Name, n.TTL)
	if err != nil {
		return Command{}, fmt.Errorf("commands: create: %w", err)
	}
	exp := s.now().Add(ttl).Truncate(time.Second) // envelopes carry exp in whole seconds
	var c Command
	err = store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		p, bus, caps, err := board(ctx, tx, orgID, deviceID)
		if err != nil {
			return err
		}
		if err := needCaps(n.Name, caps); err != nil {
			return err
		}
		if err := fits(p, bus, n.Name, a); err != nil {
			return err
		}
		if c, err = s.insert(ctx, tx, orgID, deviceID, n.Name, args, exp, n.CreatedBy); err != nil {
			return err
		}
		if err := fitsEnvelope(c, p.Limits.MaxEnvelope); err != nil {
			return err // rolls back the insert and its notification
		}
		return desire(ctx, tx, orgID, deviceID, n.Name, a)
	})
	if err != nil {
		return Command{}, fmt.Errorf("commands: create: %w", err)
	}
	s.publish(c)
	return c, nil
}

// i2cTTL is the expiry of i2c.* commands: a late scan is no use.
const i2cTTL = 10 * time.Second

// ttl is the command's time to live. 0 means commands.default_ttl, or i2cTTL
// for i2c.*, which may not live longer than that either.
func (s *Service) ttl(name string, ttl time.Duration) (time.Duration, error) {
	limit := s.cfg.MaxTTL
	if strings.HasPrefix(name, "i2c.") {
		limit = min(i2cTTL, s.cfg.MaxTTL)
		if ttl == 0 {
			ttl = limit
		}
	}
	if ttl == 0 {
		ttl = s.cfg.DefaultTTL
	}
	if ttl < time.Second || ttl > limit {
		return 0, invalid("ttl %s is outside 1s to %s", ttl, limit)
	}
	return ttl, nil
}

// insert queues one command for an active device of orgID and notifies the
// gateway on commit. ErrNotFound when the device is not one.
func (s *Service) insert(ctx context.Context, tx pgx.Tx, orgID, deviceID, name string, args []byte, exp time.Time, createdBy string) (Command, error) {
	c, err := scan(tx.QueryRow(ctx, `INSERT INTO commands (id, org_id, device_id, name, args, exp, created_by)
		SELECT $1::text, org_id, id, $4::text, $5::jsonb, $6::timestamptz, $7::text FROM devices
		WHERE id = $3 AND org_id = $2 AND status = 'active'
		RETURNING `+cols, ulid.Make().String(), orgID, deviceID, name, string(args), exp, createdBy))
	if errors.Is(err, pgx.ErrNoRows) {
		return Command{}, ErrNotFound
	}
	if err != nil {
		return Command{}, err
	}
	_, err = tx.Exec(ctx, `SELECT pg_notify($1, $2)`, NewChannel, deviceID)
	return c, err
}

// CreateOTA queues ota.start for an OTA rollout, inside the rollout's
// transaction, with commands.default_ttl. args are not checked: the rollout
// builds them from a verified image (protocol §4).
func (s *Service) CreateOTA(ctx context.Context, tx pgx.Tx, orgID, deviceID string, args json.RawMessage, createdBy string) (Command, error) {
	exp := s.now().Add(s.cfg.DefaultTTL).Truncate(time.Second)
	c, err := s.insert(ctx, tx, orgID, deviceID, "ota.start", args, exp, createdBy)
	if err != nil {
		return Command{}, fmt.Errorf("commands: create ota.start: %w", err)
	}
	return c, nil
}

// CreateLoop queues a loop.* command for the loop service, inside its
// transaction, with commands.default_ttl. args are not checked: the service
// built them from a compiled loop.
func (s *Service) CreateLoop(ctx context.Context, tx pgx.Tx, orgID, deviceID, name string, args json.RawMessage, createdBy string) (Command, error) {
	if name != "loop.param" && name != "loop.run" && name != "loop.stop" && name != "loop.force" && name != "loop.tune" {
		return Command{}, fmt.Errorf("commands: %s is not a loop command", name)
	}
	if err := checkCaps(ctx, tx, orgID, deviceID, name); err != nil {
		return Command{}, fmt.Errorf("commands: create %s: %w", name, err)
	}
	exp := s.now().Add(s.cfg.DefaultTTL).Truncate(time.Second)
	c, err := s.insert(ctx, tx, orgID, deviceID, name, args, exp, createdBy)
	if err != nil {
		return Command{}, fmt.Errorf("commands: create %s: %w", name, err)
	}
	return c, nil
}

// checkCaps refuses a loop command to a device whose image left out the loop feature.
func checkCaps(ctx context.Context, tx pgx.Tx, orgID, deviceID, name string) error {
	_, _, caps, err := board(ctx, tx, orgID, deviceID)
	if err != nil {
		return err
	}
	return needCaps(name, caps)
}

// LoopInTTL is how long a relayed loop.in lives: a late value is dropped
// rather than applied.
const LoopInTTL = 5 * time.Second

// CreateLoopIn queues one relayed loop.in inside tx, with exp LoopInTTL ahead.
func (s *Service) CreateLoopIn(ctx context.Context, tx pgx.Tx, orgID, deviceID string, args json.RawMessage, createdBy string) (Command, error) {
	if err := checkCaps(ctx, tx, orgID, deviceID, "loop.in"); err != nil {
		return Command{}, fmt.Errorf("commands: create loop.in: %w", err)
	}
	exp := s.now().Add(LoopInTTL).Truncate(time.Second)
	c, err := s.insert(ctx, tx, orgID, deviceID, "loop.in", args, exp, createdBy)
	if err != nil {
		return Command{}, fmt.Errorf("commands: create loop.in: %w", err)
	}
	return c, nil
}

// publish tells the organisation's live sockets that c changed and, for a
// pin command, that the device's pins changed too.
func (s *Service) publish(c Command) {
	s.Live.Publish(c.OrgID, live.Event{Type: live.TypeCommand, DeviceID: c.DeviceID,
		Data: live.CommandStatus{ID: c.ID, Status: c.Status, Reason: c.Reason}})
	if strings.HasPrefix(c.Name, "pin.") || c.Name == "pwm.set" {
		s.Live.Publish(c.OrgID, live.Event{Type: live.TypePins, DeviceID: c.DeviceID})
	}
}

// desire records the desired pin state a command asks for, so an offline
// device converges on reconnect even if the command itself expires. Only
// pin.mode changes the desired mode; pin.write and pwm.set set the value of a
// pin already desired in that mode, so a command the device rejects cannot
// change what hello pushes.
func desire(ctx context.Context, tx pgx.Tx, orgID, deviceID, name string, a Args) error {
	switch name {
	case "pin.write":
		v, _ := binary(a.V)
		return pins.SetDesiredValue(ctx, tx, orgID, deviceID, a.P, msg.ModeOutput, v)
	case "pwm.set":
		return pins.SetDesiredValue(ctx, tx, orgID, deviceID, a.P, msg.ModePWM, a.Duty)
	case "pin.mode":
		return pins.SetDesired(ctx, tx, orgID, deviceID, a.P, a.M, nil, a.FS)
	}
	return nil
}

// MaxList is how many commands List returns.
const MaxList = 50

// List returns the device's newest MaxList commands, newest first.
// ponytail: no paging; add ?before=<id> like the security log if users ask.
func (s *Service) List(ctx context.Context, orgID, deviceID string) ([]Command, error) {
	out := []Command{}
	err := store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM devices WHERE id = $1 AND org_id = $2)`,
			deviceID, orgID).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return ErrNotFound
		}
		rows, err := tx.Query(ctx, `SELECT `+cols+` FROM commands WHERE org_id = $1 AND device_id = $2
			ORDER BY id DESC LIMIT $3`, orgID, deviceID, MaxList)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			c, err := scan(rows)
			if err != nil {
				return err
			}
			out = append(out, c)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("commands: list: %w", err)
	}
	return out, nil
}

// Get returns one command of orgID.
func (s *Service) Get(ctx context.Context, orgID, id string) (Command, error) {
	var c Command
	err := store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		var err error
		c, err = scan(tx.QueryRow(ctx, `SELECT `+cols+` FROM commands WHERE id = $1 AND org_id = $2`, id, orgID))
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return err
	})
	if err != nil {
		return Command{}, fmt.Errorf("commands: get: %w", err)
	}
	return c, nil
}
