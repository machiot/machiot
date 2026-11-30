package users

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/machiot/machiot/server/internal/audit"
	"github.com/machiot/machiot/server/internal/store"
)

// ErrNoSession means the token matches no unexpired session.
var ErrNoSession = errors.New("no valid session")

// Session is a signed-in user.
type Session struct {
	User          User      `json:"user"`
	CSRF          string    `json:"csrf_token"`
	ExpiresAt     time.Time `json:"expires_at"`
	SetupRequired bool      `json:"totp_setup_required"` // auth.require_2fa is on and the user has no 2FA yet
	Grafana       bool      `json:"grafana"`             // /grafana/ is served (grafana.url is set)
	TokenID       string    `json:"-"`                   // set when the request came with an API token
	Scopes        []Scope   `json:"-"`                   // that token's scopes; empty for cookie sessions
	hash          []byte
}

func newToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b) // never fails (crypto/rand)
	return base64.RawURLEncoding.EncodeToString(b)
}

func tokenHash(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

// Login authenticates the user, checks the TOTP code when 2FA is on, and
// starts a session. code is ignored while 2FA is off. It returns the cookie
// token, which is stored only as its hash. Expired sessions of the same user
// are deleted on the way.
func (s *Service) Login(ctx context.Context, email, password, code string) (string, Session, error) {
	u, err := s.Authenticate(ctx, email, password)
	if err != nil {
		return "", Session{}, err
	}
	if s.totpLimited(u.ID) {
		return "", Session{}, ErrTOTPLimited
	}
	if err := s.checkTOTP(ctx, &u, code); err != nil {
		if errors.Is(err, ErrInvalidCredentials) {
			s.record(ctx, u, audit.LoginFailed, "", "totp")
			s.spendTOTPFail(u.ID)
		}
		return "", Session{}, err // ErrTOTPRequired is a prompt, not a failure
	}
	token := newToken()
	sess := Session{User: u, CSRF: newToken(), ExpiresAt: time.Now().Add(s.ttl).UTC(), hash: tokenHash(token),
		SetupRequired: s.Require2FA && !u.TOTPEnabled, Grafana: s.Grafana}
	err = store.InOrg(ctx, s.pool, u.OrgID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM sessions WHERE org_id = $1 AND user_id = $2 AND expires_at <= now()`,
			u.OrgID, u.ID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO sessions (token_hash, user_id, org_id, csrf_token, expires_at)
			VALUES ($1, $2, $3, $4, $5)`, sess.hash, u.ID, u.OrgID, sess.CSRF, sess.ExpiresAt)
		return err
	})
	if err != nil {
		return "", Session{}, fmt.Errorf("users: login %s: %w", u.ID, err)
	}
	s.record(ctx, u, audit.LoginSucceeded, "", "")
	return token, sess, nil
}

// Lookup returns the unexpired session for a cookie token. It runs in
// store.System: the organisation is not known before the session is found.
func (s *Service) Lookup(ctx context.Context, token string) (Session, error) {
	sess := Session{hash: tokenHash(token)}
	u := &sess.User
	err := store.System(ctx, s.pool, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT u.id, u.org_id, u.email, u.role, u.totp_enabled, u.created_at, s.csrf_token, s.expires_at
			FROM sessions s JOIN users u ON u.id = s.user_id
			WHERE s.token_hash = $1 AND s.expires_at > now()`, sess.hash).
			Scan(&u.ID, &u.OrgID, &u.Email, &u.Role, &u.TOTPEnabled, &u.CreatedAt, &sess.CSRF, &sess.ExpiresAt)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Session{}, ErrNoSession
	}
	if err != nil {
		return Session{}, fmt.Errorf("users: lookup session: %w", err)
	}
	sess.SetupRequired = s.Require2FA && !u.TOTPEnabled
	sess.Grafana = s.Grafana
	return sess, nil
}

// Logout ends sess. Other sessions of the same user stay.
func (s *Service) Logout(ctx context.Context, sess Session) error {
	return store.InOrg(ctx, s.pool, sess.User.OrgID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `DELETE FROM sessions WHERE org_id = $1 AND token_hash = $2`, sess.User.OrgID, sess.hash)
		return err
	})
}
