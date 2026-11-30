package users

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/oklog/ulid/v2"

	"github.com/machiot/machiot/server/internal/store"
)

// Scope limits what an API token may do. Cookie sessions have every scope.
type Scope string

const (
	ScopeDevicesRead   Scope = "devices:read"
	ScopeDevicesWrite  Scope = "devices:write"
	ScopeCommandsWrite Scope = "commands:write"
	ScopeTelemetryRead Scope = "telemetry:read"
	ScopeOTAWrite      Scope = "ota:write"
)

// Scopes lists every scope.
var Scopes = []Scope{ScopeDevicesRead, ScopeDevicesWrite, ScopeCommandsWrite, ScopeTelemetryRead, ScopeOTAWrite}

const (
	// TokenPrefix starts every API token secret.
	TokenPrefix = "iot_"
	// MaxTokenTTL is the longest lifetime a token can have.
	MaxTokenTTL = 365 * 24 * time.Hour
)

var (
	ErrInvalidScope     = errors.New("users: unknown or missing token scope")
	ErrInvalidTokenName = errors.New("users: token name must be 1 to 100 characters")
	ErrInvalidTokenTTL  = errors.New("users: token lifetime must be 1 to 365 days")
	ErrNoToken          = errors.New("users: no such token")
)

// Token is an API token as its owner sees it. The secret is never stored.
type Token struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Scopes     []Scope    `json:"scopes"`
	ExpiresAt  *time.Time `json:"expires_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
	CreatedAt  time.Time  `json:"created_at"`
}

// ParseScopes checks scope names and drops duplicates, keeping input order.
func ParseScopes(names []string) ([]Scope, error) {
	var out []Scope
	for _, n := range names {
		sc := Scope(n)
		if !slices.Contains(Scopes, sc) {
			return nil, fmt.Errorf("%w: %q", ErrInvalidScope, n)
		}
		if !slices.Contains(out, sc) {
			out = append(out, sc)
		}
	}
	if len(out) == 0 {
		return nil, ErrInvalidScope
	}
	return out, nil
}

// HasScope reports whether the session may use sc. Cookie sessions may use any.
func (s Session) HasScope(sc Scope) bool {
	return s.TokenID == "" || slices.Contains(s.Scopes, sc)
}

func scopeStrings(sc []Scope) []string {
	out := make([]string, len(sc))
	for i, s := range sc {
		out[i] = string(s)
	}
	return out
}

func toScopes(names []string) []Scope {
	out := make([]Scope, len(names))
	for i, n := range names {
		out[i] = Scope(n)
	}
	return out
}

// CreateToken makes a token for the session's user and returns it with its
// secret. The secret is not stored and cannot be shown again.
func (s *Service) CreateToken(ctx context.Context, sess Session, name string, scopes []Scope, ttl time.Duration) (Token, string, error) {
	name = strings.TrimSpace(name)
	if n := utf8.RuneCountInString(name); n < 1 || n > 100 {
		return Token{}, "", ErrInvalidTokenName
	}
	if len(scopes) == 0 {
		return Token{}, "", ErrInvalidScope
	}
	for _, sc := range scopes {
		if !slices.Contains(Scopes, sc) {
			return Token{}, "", fmt.Errorf("%w: %q", ErrInvalidScope, sc)
		}
	}
	if ttl <= 0 || ttl > MaxTokenTTL {
		return Token{}, "", ErrInvalidTokenTTL
	}
	u := sess.User
	secret := TokenPrefix + newToken()
	exp := time.Now().Add(ttl).UTC()
	tok := Token{ID: ulid.Make().String(), Name: name, Scopes: scopes, ExpiresAt: &exp}
	err := store.InOrg(ctx, s.pool, u.OrgID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `INSERT INTO api_tokens (id, org_id, user_id, name, token_hash, scopes, expires_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING created_at`,
			tok.ID, u.OrgID, u.ID, name, tokenHash(secret), scopeStrings(scopes), exp).Scan(&tok.CreatedAt)
	})
	if err != nil {
		return Token{}, "", fmt.Errorf("users: create token for %s: %w", u.ID, err)
	}
	return tok, secret, nil
}

// Tokens lists the session user's tokens, newest first, expired ones included.
func (s *Service) Tokens(ctx context.Context, sess Session) ([]Token, error) {
	u := sess.User
	out := []Token{}
	err := store.InOrg(ctx, s.pool, u.OrgID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, name, scopes, expires_at, last_used_at, created_at
			FROM api_tokens WHERE org_id = $1 AND user_id = $2
			ORDER BY created_at DESC, id DESC`, u.OrgID, u.ID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var t Token
			var sc []string
			if err := rows.Scan(&t.ID, &t.Name, &sc, &t.ExpiresAt, &t.LastUsedAt, &t.CreatedAt); err != nil {
				return err
			}
			t.Scopes = toScopes(sc)
			out = append(out, t)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("users: list tokens of %s: %w", u.ID, err)
	}
	return out, nil
}

// RevokeToken deletes one of the session user's tokens.
func (s *Service) RevokeToken(ctx context.Context, sess Session, id string) error {
	u := sess.User
	return store.InOrg(ctx, s.pool, u.OrgID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM api_tokens WHERE org_id = $1 AND user_id = $2 AND id = $3`,
			u.OrgID, u.ID, id)
		if err != nil {
			return fmt.Errorf("users: revoke token %s: %w", id, err)
		}
		if tag.RowsAffected() == 0 {
			return ErrNoToken
		}
		return nil
	})
}

// LookupToken returns a session for an unexpired API token, with the user's
// current role and the token's scopes, and records the use.
func (s *Service) LookupToken(ctx context.Context, raw string) (Session, error) {
	if !strings.HasPrefix(raw, TokenPrefix) {
		return Session{}, ErrNoSession
	}
	var sess Session
	var sc []string
	u := &sess.User
	err := store.System(ctx, s.pool, func(tx pgx.Tx) error {
		// ponytail: one write per token request for last_used_at; batch it if token traffic grows.
		return tx.QueryRow(ctx, `UPDATE api_tokens t SET last_used_at = now()
			FROM users u
			WHERE u.id = t.user_id AND u.org_id = t.org_id AND t.token_hash = $1
			  AND (t.expires_at IS NULL OR t.expires_at > now())
			RETURNING u.id, u.org_id, u.email, u.role, u.totp_enabled, u.created_at, t.id, t.scopes`, tokenHash(raw)).
			Scan(&u.ID, &u.OrgID, &u.Email, &u.Role, &u.TOTPEnabled, &u.CreatedAt, &sess.TokenID, &sc)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Session{}, ErrNoSession
	}
	if err != nil {
		return Session{}, fmt.Errorf("users: look up token: %w", err)
	}
	sess.Scopes = toScopes(sc)
	sess.SetupRequired = s.Require2FA && !u.TOTPEnabled
	return sess, nil
}
