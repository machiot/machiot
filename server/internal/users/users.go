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

type Role string

const (
	Owner    Role = "owner"
	Admin    Role = "admin"
	Operator Role = "operator"
	Viewer   Role = "viewer"
)

var rank = map[Role]int{Viewer: 1, Operator: 2, Admin: 3, Owner: 4}

func (r Role) AtLeast(min Role) bool {
	return rank[r] > 0 && rank[min] > 0 && rank[r] >= rank[min]
}

func ParseRole(s string) (Role, error) {
	if r := Role(s); rank[r] > 0 {
		return r, nil
	}
	return "", fmt.Errorf("%w %q (want owner, admin, operator or viewer)", ErrInvalidRole, s)
}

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

type User struct {
	ID          string    `json:"id"`
	OrgID       string    `json:"org_id"`
	Email       string    `json:"email"`
	Role        Role      `json:"role"`
	TOTPEnabled bool      `json:"totp_enabled"`
	CreatedAt   time.Time `json:"created_at"`
}

type Service struct {
	pool *pgxpool.Pool
	ttl  time.Duration
	now  func() time.Time

	Require2FA bool

	Grafana bool

	TOTPFails *httpserver.Limiter

	TokenFails *httpserver.Limiter

	APILimit *httpserver.Limiter

	Events *audit.Log
}

func NewService(pool *pgxpool.Pool, sessionTTL time.Duration) *Service {
	return &Service{pool: pool, ttl: sessionTTL, now: time.Now}
}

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

var dummyHash = sync.OnceValue(func() string {
	h, _ := HashPassword("dummy password for timing")
	return h
})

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
