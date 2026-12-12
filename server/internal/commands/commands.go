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

const NewChannel = "command_new"

const Pending msg.Status = "pending"

var ErrNotFound = errors.New("command or device not found")

var ErrFeatureAbsent = errors.New("the device's firmware was built without this feature")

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

func needCaps(name string, caps []string) error {
	if c := capFor(name); c != "" && !slices.Contains(caps, c) {
		return fmt.Errorf("%w: %s needs %s", ErrFeatureAbsent, name, c)
	}
	return nil
}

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

func compact(s string) json.RawMessage {
	var b bytes.Buffer
	if json.Compact(&b, []byte(s)) != nil {
		return json.RawMessage(s)
	}
	return b.Bytes()
}

type New struct {
	Name      string
	Args      json.RawMessage
	TTL       time.Duration
	CreatedBy string
}

type Service struct {
	pool  *pgxpool.Pool
	cfg   config.Commands
	now   func() time.Time
	Live  *live.Hub
	OnAck func(ctx context.Context, tx pgx.Tx, c Command) (func(), error)
}

func NewService(pool *pgxpool.Pool, cfg config.Commands) *Service {
	return &Service{pool: pool, cfg: cfg, now: time.Now}
}

func (s *Service) Create(ctx context.Context, orgID, deviceID string, n New) (Command, error) {
	a, args, err := validate(n.Name, n.Args)
	if err != nil {
		return Command{}, fmt.Errorf("commands: create: %w", err)
	}
	ttl, err := s.ttl(n.Name, n.TTL)
	if err != nil {
		return Command{}, fmt.Errorf("commands: create: %w", err)
	}
	exp := s.now().Add(ttl).Truncate(time.Second)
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
			return err
		}
		return desire(ctx, tx, orgID, deviceID, n.Name, a)
	})
	if err != nil {
		return Command{}, fmt.Errorf("commands: create: %w", err)
	}
	s.publish(c)
	return c, nil
}

const i2cTTL = 10 * time.Second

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

func (s *Service) CreateOTA(ctx context.Context, tx pgx.Tx, orgID, deviceID string, args json.RawMessage, createdBy string) (Command, error) {
	exp := s.now().Add(s.cfg.DefaultTTL).Truncate(time.Second)
	c, err := s.insert(ctx, tx, orgID, deviceID, "ota.start", args, exp, createdBy)
	if err != nil {
		return Command{}, fmt.Errorf("commands: create ota.start: %w", err)
	}
	return c, nil
}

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

func checkCaps(ctx context.Context, tx pgx.Tx, orgID, deviceID, name string) error {
	_, _, caps, err := board(ctx, tx, orgID, deviceID)
	if err != nil {
		return err
	}
	return needCaps(name, caps)
}

const LoopInTTL = 5 * time.Second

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

func (s *Service) publish(c Command) {
	s.Live.Publish(c.OrgID, live.Event{Type: live.TypeCommand, DeviceID: c.DeviceID,
		Data: live.CommandStatus{ID: c.ID, Status: c.Status, Reason: c.Reason}})
	if strings.HasPrefix(c.Name, "pin.") || c.Name == "pwm.set" {
		s.Live.Publish(c.OrgID, live.Event{Type: live.TypePins, DeviceID: c.DeviceID})
	}
}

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

const MaxList = 50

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
