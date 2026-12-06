// Package devices is the device registry: provisioning tokens, the token
// exchange, device authentication and revocation (docs/protocol.md §8,
// docs/security.md).
package devices

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/oklog/ulid/v2"

	"github.com/machiot/machiot/profiles"
	"github.com/machiot/machiot/server/internal/audit"
	"github.com/machiot/machiot/server/internal/live"
	"github.com/machiot/machiot/server/internal/store"
)

var (
	ErrUnknownBoard  = errors.New("unknown board profile")
	ErrBoardMismatch = errors.New("board does not match the provisioning token")
	ErrInvalidToken  = errors.New("provisioning token is invalid, used or expired")
	ErrUnauthorized  = errors.New("device credentials are invalid")
	ErrNotFound      = errors.New("device not found")
)

// RevokedChannel is the Postgres notification channel on which Revoke
// publishes the revoked device's ID, so gateways can drop its sessions.
const RevokedChannel = "device_revoked"

// dummyHash is compared against when the device ID is unknown, so unknown and
// known IDs cost the same hashing work.
var dummyHash = hashOf("")

// Device is a registered device.
type Device struct {
	ID, OrgID, Name, Board, FWVersion, Status string // Status is "active" or "revoked"
	Online                                    bool
	LastSeen                                  *time.Time
	CreatedAt                                 time.Time
	Caps                                      []string // hello.caps; nil before the first hello
}

const deviceCols = `id, org_id, name, board_profile, fw_version, status, online, last_seen, created_at, caps`

func (d *Device) fields() []any {
	return []any{&d.ID, &d.OrgID, &d.Name, &d.Board, &d.FWVersion, &d.Status, &d.Online, &d.LastSeen, &d.CreatedAt, &d.Caps}
}

// Token is a one-time provisioning token. Value is shown once and never stored.
type Token struct {
	Value     string
	ExpiresAt time.Time
}

// Provisioned is a new device identity. Secret is sent once and never stored.
type Provisioned struct {
	DeviceID string
	OrgID    string
	Secret   string
}

// Service is the device registry.
type Service struct {
	pool *pgxpool.Pool
	ttl  time.Duration
	now  func() time.Time
	// Events receives security events; nil records nothing.
	Events *audit.Log
	// Live receives presence changes; nil publishes nothing.
	Live *live.Hub
}

// NewService returns a registry whose provisioning tokens live for ttl.
func NewService(pool *pgxpool.Pool, ttl time.Duration) *Service {
	return &Service{pool: pool, ttl: ttl, now: time.Now}
}

// CreateToken issues a single-use provisioning token for one device of board.
func (s *Service) CreateToken(ctx context.Context, orgID, board, name string) (Token, error) {
	if _, err := profiles.Load(board); err != nil {
		return Token{}, ErrUnknownBoard
	}
	value, hash, err := newSecret()
	if err != nil {
		return Token{}, err
	}
	t := Token{Value: value, ExpiresAt: s.now().Add(s.ttl).UTC()}
	err = store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO provisioning_tokens (token_hash, org_id, board_profile, name, expires_at)
			VALUES ($1, $2, $3, $4, $5)`, hash, orgID, board, name, t.ExpiresAt)
		return err
	})
	if err != nil {
		return Token{}, fmt.Errorf("devices: create token: %w", err)
	}
	return t, nil
}

// Provision exchanges a token for a new device identity (protocol §8). A
// rejected exchange leaves the token unused.
func (s *Service) Provision(ctx context.Context, token, board, fw string) (Provisioned, error) {
	if _, err := profiles.Load(board); err != nil {
		return Provisioned{}, ErrUnknownBoard
	}
	secret, secretHash, err := newSecret()
	if err != nil {
		return Provisioned{}, err
	}
	p := Provisioned{DeviceID: ulid.Make().String(), Secret: secret}
	tokenHash := hashOf(token)
	err = store.System(ctx, s.pool, func(tx pgx.Tx) error {
		var tokenBoard, name string
		err := tx.QueryRow(ctx, `UPDATE provisioning_tokens SET used_at = $2
			WHERE token_hash = $1 AND used_at IS NULL AND expires_at > $2
			RETURNING org_id, board_profile, name`, tokenHash, s.now()).Scan(&p.OrgID, &tokenBoard, &name)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrInvalidToken
		}
		if err != nil {
			return err
		}
		if tokenBoard != board {
			return ErrBoardMismatch // rolls back, so the token stays usable
		}
		if name == "" {
			name = p.DeviceID
		}
		if _, err := tx.Exec(ctx, `INSERT INTO devices (id, org_id, name, board_profile, fw_version, secret_hash)
			VALUES ($1, $2, $3, $4, $5, $6)`, p.DeviceID, p.OrgID, name, board, fw, secretHash); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE provisioning_tokens SET device_id = $1 WHERE token_hash = $2`, p.DeviceID, tokenHash)
		return err
	})
	if err != nil {
		return Provisioned{}, fmt.Errorf("devices: provision: %w", err)
	}
	s.Events.Record(ctx, audit.Event{OrgID: p.OrgID, Kind: audit.DeviceProvisioned, SubjectID: p.DeviceID})
	return p, nil
}

// Authenticate returns the device if secret is its secret and it is active.
func (s *Service) Authenticate(ctx context.Context, deviceID, secret string) (Device, error) {
	var d Device
	var hash []byte
	err := store.System(ctx, s.pool, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT `+deviceCols+`, secret_hash FROM devices WHERE id = $1`, deviceID).
			Scan(append(d.fields(), &hash)...)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		subtle.ConstantTimeCompare(dummyHash, hashOf(secret))
		return Device{}, ErrUnauthorized
	}
	if err != nil {
		return Device{}, fmt.Errorf("devices: authenticate: %w", err)
	}
	if subtle.ConstantTimeCompare(hash, hashOf(secret)) != 1 || d.Status != "active" {
		return Device{}, ErrUnauthorized
	}
	return d, nil
}

// List returns the organisation's devices, oldest first.
func (s *Service) List(ctx context.Context, orgID string) ([]Device, error) {
	var out []Device
	err := store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+deviceCols+` FROM devices WHERE org_id = $1 ORDER BY created_at, id`, orgID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var d Device
			if err := rows.Scan(d.fields()...); err != nil {
				return err
			}
			out = append(out, d)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("devices: list: %w", err)
	}
	return out, nil
}

// Get returns one device of the organisation, revoked or not.
func (s *Service) Get(ctx context.Context, orgID, deviceID string) (Device, error) {
	var d Device
	err := store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT `+deviceCols+` FROM devices WHERE id = $1 AND org_id = $2`, deviceID, orgID).Scan(d.fields()...)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Device{}, fmt.Errorf("devices: get: %w", ErrNotFound)
	}
	if err != nil {
		return Device{}, fmt.Errorf("devices: get: %w", err)
	}
	return d, nil
}

// Rename sets a device's display name; the caller checks the name. An unknown device is ErrNotFound.
func (s *Service) Rename(ctx context.Context, orgID, deviceID, name string) (Device, error) {
	var d Device
	var old string
	err := store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT name FROM devices WHERE id = $1 AND org_id = $2 FOR UPDATE`, deviceID, orgID).Scan(&old); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `UPDATE devices SET name = $3 WHERE id = $1 AND org_id = $2 RETURNING `+deviceCols,
			deviceID, orgID, name).Scan(d.fields()...)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Device{}, fmt.Errorf("devices: rename: %w", ErrNotFound)
	}
	if err != nil {
		return Device{}, fmt.Errorf("devices: rename: %w", err)
	}
	if old != name {
		s.Events.Record(ctx, audit.Event{OrgID: orgID, Kind: audit.DeviceRenamed, SubjectID: deviceID, Detail: old + "->" + name})
		s.Live.Publish(orgID, live.Event{Type: live.TypeDevice, DeviceID: deviceID})
	}
	return d, nil
}

// Revoke marks a device revoked, so it can no longer authenticate. Revoking
// an already revoked device is a no-op that succeeds; an unknown device is
// ErrNotFound.
func (s *Service) Revoke(ctx context.Context, orgID, deviceID string) error {
	changed := false
	err := store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE devices SET status = 'revoked' WHERE id = $1 AND org_id = $2 AND status <> 'revoked'`, deviceID, orgID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			var exists bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM devices WHERE id = $1 AND org_id = $2)`, deviceID, orgID).Scan(&exists); err != nil {
				return err
			}
			if !exists {
				return ErrNotFound
			}
			return nil
		}
		changed = true
		_, err = tx.Exec(ctx, `SELECT pg_notify($1, $2)`, RevokedChannel, deviceID)
		return err
	})
	if err != nil {
		return fmt.Errorf("devices: revoke: %w", err)
	}
	if changed {
		s.Events.Record(ctx, audit.Event{OrgID: orgID, Kind: audit.DeviceRevoked, SubjectID: deviceID})
	}
	return nil
}

// Inactive returns those of ids, in any organisation, that are no longer
// active. The gateway uses it to catch revocations whose notification was lost.
func (s *Service) Inactive(ctx context.Context, ids []string) ([]string, error) {
	var out []string
	err := store.System(ctx, s.pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id FROM devices WHERE id = ANY($1) AND status <> 'active'`, ids)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("devices: inactive: %w", err)
	}
	return out, nil
}

// MarkOnline records a completed hello: the device is connected, runs
// firmware fw, speaks protocol version proto and reports caps. A revoked device yields
// ErrNotFound (it may have been revoked after Authenticate); the caller (the
// gateway) must drop the session on that error.
func (s *Service) MarkOnline(ctx context.Context, orgID, deviceID, fw string, proto int, caps []string) error {
	if caps == nil {
		caps = []string{} // said hello with no caps: not "never said hello"
	}
	err := s.presence(ctx, orgID, deviceID,
		`UPDATE devices SET online = true, last_seen = now(), fw_version = $3, protocol_version = $4, caps = $5
		 WHERE id = $1 AND org_id = $2 AND status = 'active'`, fw, proto, caps)
	if err == nil {
		s.Live.Publish(orgID, live.Event{Type: live.TypePresence, DeviceID: deviceID, Data: live.Presence{Online: true}})
	}
	return err
}

// MarkOffline records that the device's connection has ended.
func (s *Service) MarkOffline(ctx context.Context, orgID, deviceID string) error {
	err := s.presence(ctx, orgID, deviceID,
		`UPDATE devices SET online = false, last_seen = now() WHERE id = $1 AND org_id = $2`)
	if err == nil {
		s.Live.Publish(orgID, live.Event{Type: live.TypePresence, DeviceID: deviceID, Data: live.Presence{Online: false}})
	}
	return err
}

func (s *Service) presence(ctx context.Context, orgID, deviceID, query string, extra ...any) error {
	err := store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, query, append([]any{deviceID, orgID}, extra...)...)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("devices: presence: %w", err)
	}
	return nil
}

// MarkAllOffline clears presence in every organisation. The gateway calls it
// at start: nothing is connected to a process that has just started.
// ponytail: assumes one gateway process; per-node presence when the broker is clustered.
func (s *Service) MarkAllOffline(ctx context.Context) error {
	err := store.System(ctx, s.pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE devices SET online = false WHERE online`)
		return err
	})
	if err != nil {
		return fmt.Errorf("devices: presence: %w", err)
	}
	return nil
}

// newSecret returns a 256-bit random value, base64url-encoded, and its hash.
func newSecret() (string, []byte, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", nil, fmt.Errorf("devices: random: %w", err)
	}
	v := base64.RawURLEncoding.EncodeToString(b)
	return v, hashOf(v), nil
}

// hashOf hashes a high-entropy secret. A fast hash is enough because these are
// 256-bit random values, not passwords (docs/security.md).
func hashOf(v string) []byte {
	h := sha256.Sum256([]byte(v))
	return h[:]
}
