// Package users holds dashboard users, their roles and their sessions.
package users

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/oklog/ulid/v2"

	"github.com/machiot/machiot/server/internal/audit"
	"github.com/machiot/machiot/server/internal/httpserver"
	"github.com/machiot/machiot/server/internal/store"
)

// Role is a user's role in their organisation. Roles are ranked
// owner > admin > operator > viewer (docs/security.md).
type Role string

const (
	Owner    Role = "owner"
	Admin    Role = "admin"
	Operator Role = "operator"
	Viewer   Role = "viewer"
)

var rank = map[Role]int{Viewer: 1, Operator: 2, Admin: 3, Owner: 4}

// AtLeast reports whether r is a known role ranked at or above min.
func (r Role) AtLeast(min Role) bool {
	return rank[r] > 0 && rank[min] > 0 && rank[r] >= rank[min]
}

// ParseRole returns the role named s.
func ParseRole(s string) (Role, error) {
	if r := Role(s); rank[r] > 0 {
		return r, nil
	}
	return "", fmt.Errorf("%w %q (want owner, admin, operator or viewer)", ErrInvalidRole, s)
}

// Password length limits, in bytes. The upper bound caps the work one login
// can cause.
const (
	MinPasswordLen = 12
	MaxPasswordLen = 1024
)

var (
	ErrInvalidEmail       = errors.New("invalid email address")
	ErrInvalidRole        = errors.New("invalid role")
	ErrWeakPassword       = fmt.Errorf("password must be %d to %d bytes", MinPasswordLen, MaxPasswordLen)
	ErrEmailTaken         = errors.New("email already in use")
	ErrOwnerExists        = errors.New("organisation already has an owner")
	ErrInvalidCredentials = errors.New("invalid email or password")
)

// User is a dashboard user.
type User struct {
	ID          string    `json:"id"`
	OrgID       string    `json:"org_id"`
	Email       string    `json:"email"`
	Role        Role      `json:"role"`
	TOTPEnabled bool      `json:"totp_enabled"`
	CreatedAt   time.Time `json:"created_at"`
}

// Service manages users, sessions, 2FA and API tokens.
type Service struct {
	pool *pgxpool.Pool
	ttl  time.Duration
	now  func() time.Time // TOTP clock; tests replace it

	// Require2FA marks sessions of users without 2FA as SetupRequired
	// (auth.require_2fa). Set it before serving requests.
	Require2FA bool

	// Grafana marks sessions so the web shows the Charts tab (grafana.url is set).
	Grafana bool

	// TOTPFails limits wrong 2FA codes (Login, DisableTOTP) and wrong passwords
	// (DisableTOTP) per account; nil does not limit.
	TOTPFails *httpserver.Limiter

	// TokenFails limits failed API token lookups per IP; nil does not limit.
	TokenFails *httpserver.Limiter

	// APILimit limits Allow requests per API token or user; nil does not limit.
	APILimit *httpserver.Limiter

	// Events receives security events; nil records nothing.
	Events *audit.Log
}

// NewService returns a service whose sessions last sessionTTL.
func NewService(pool *pgxpool.Pool, sessionTTL time.Duration) *Service {
	return &Service{pool: pool, ttl: sessionTTL, now: time.Now}
}

// Add creates a user in orgID. The email is trimmed and kept as given;
// uniqueness ignores case.
func (s *Service) Add(ctx context.Context, orgID, email, password string, role Role) (User, error) {
	email = strings.TrimSpace(email)
	if a, err := mail.ParseAddress(email); err != nil || a.Address != email {
		return User{}, ErrInvalidEmail
	}
	if _, err := ParseRole(string(role)); err != nil {
		return User{}, err
	}
	if len(password) < MinPasswordLen || len(password) > MaxPasswordLen {
		return User{}, ErrWeakPassword
	}
	hash, err := HashPassword(password)
	if err != nil {
		return User{}, err
	}
	u := User{ID: ulid.Make().String(), OrgID: orgID, Email: email, Role: role}
	err = store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `INSERT INTO users (id, org_id, email, password_hash, role)
			VALUES ($1, $2, $3, $4, $5) RETURNING created_at`,
			u.ID, orgID, email, hash, string(role)).Scan(&u.CreatedAt)
	})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		if pgErr.ConstraintName == "users_one_owner" {
			return User{}, ErrOwnerExists
		}
		return User{}, ErrEmailTaken
	}
	if err != nil {
		return User{}, fmt.Errorf("users: add: %w", err)
	}
	s.Events.Record(ctx, audit.Event{OrgID: orgID, Kind: audit.UserAdded, SubjectID: u.ID, Detail: string(role)})
	return u, nil
}

// dummyHash is verified against when the email is unknown, so a miss costs
// the same time as a wrong password.
var dummyHash = sync.OnceValue(func() string {
	h, _ := HashPassword("dummy password for timing")
	return h
})

// Authenticate returns the user with this email and password. An unknown
// email and a wrong password both return ErrInvalidCredentials. It runs in
// store.System: the organisation is not known before the user is found.
func (s *Service) Authenticate(ctx context.Context, email, password string) (User, error) {
	if len(password) > MaxPasswordLen {
		return User{}, ErrInvalidCredentials
	}
	var u User
	var hash string
	err := store.System(ctx, s.pool, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT id, org_id, email, role, created_at, password_hash
			FROM users WHERE lower(email) = lower($1)`, strings.TrimSpace(email)).
			Scan(&u.ID, &u.OrgID, &u.Email, &u.Role, &u.CreatedAt, &hash)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		_, _ = VerifyPassword(dummyHash(), password)
		return User{}, ErrInvalidCredentials
	}
	if err != nil {
		return User{}, fmt.Errorf("users: authenticate: %w", err)
	}
	ok, err := VerifyPassword(hash, password)
	if err != nil {
		return User{}, fmt.Errorf("users: authenticate %s: %w", u.ID, err)
	}
	if !ok {
		s.record(ctx, u, audit.LoginFailed, "", "password")
		return User{}, ErrInvalidCredentials
	}
	return u, nil
}
