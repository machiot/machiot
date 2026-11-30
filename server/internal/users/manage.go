package users

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/machiot/machiot/server/internal/audit"
	"github.com/machiot/machiot/server/internal/store"
)

var (
	ErrNoUser     = errors.New("no such user")
	ErrNotAllowed = errors.New("not allowed")
)

const userCols = `id, org_id, email, role, totp_enabled, created_at`

func scanUser(row pgx.Row) (User, error) {
	var u User
	err := row.Scan(&u.ID, &u.OrgID, &u.Email, &u.Role, &u.TOTPEnabled, &u.CreatedAt)
	return u, err
}

// List returns the organisation's users, oldest first.
func (s *Service) List(ctx context.Context, orgID string) ([]User, error) {
	var out []User
	err := store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+userCols+` FROM users WHERE org_id = $1 ORDER BY created_at, id`, orgID)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (User, error) { return scanUser(r) })
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("users: list: %w", err)
	}
	return out, nil // CollectRows returns an empty slice, not nil
}

// check is every rule for actor changing target to role ("" = deleting it).
func check(actor, target User, role Role) error {
	switch {
	case actor.ID == target.ID:
		return fmt.Errorf("%w: you cannot change or delete yourself", ErrNotAllowed)
	case !actor.Role.AtLeast(Admin):
		return fmt.Errorf("%w: only owners and admins manage users", ErrNotAllowed)
	case target.Role == Owner:
		return fmt.Errorf("%w: the owner changes only by transferring ownership", ErrNotAllowed)
	case role == Owner && actor.Role != Owner:
		return fmt.Errorf("%w: only the owner can transfer ownership", ErrNotAllowed)
	}
	return nil
}

// lockPair reads and locks the actor's and target's rows, in ID order so
// two admins acting on each other cannot deadlock. The actor's role comes
// from the row, not the session, so a demotion a moment ago counts.
func lockPair(ctx context.Context, tx pgx.Tx, orgID, actorID, targetID string) (actor, target User, err error) {
	rows, err := tx.Query(ctx, `SELECT `+userCols+` FROM users WHERE org_id = $1 AND id = ANY($2) ORDER BY id FOR UPDATE`,
		orgID, []string{actorID, targetID})
	if err != nil {
		return User{}, User{}, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (User, error) { return scanUser(r) })
	if err != nil {
		return User{}, User{}, err
	}
	for _, u := range list {
		if u.ID == actorID {
			actor = u
		}
		if u.ID == targetID {
			target = u
		}
	}
	if target.ID == "" {
		return User{}, User{}, ErrNoUser
	}
	if actor.ID == "" {
		return User{}, User{}, fmt.Errorf("%w: your account no longer exists", ErrNotAllowed)
	}
	return actor, target, nil
}

// wrap adds the operation to unexpected errors only; ErrNoUser and
// ErrNotAllowed keep their text, which the API shows.
func wrap(op string, err error) error {
	if err == nil || errors.Is(err, ErrNoUser) || errors.Is(err, ErrNotAllowed) {
		return err
	}
	return fmt.Errorf("users: %s: %w", op, err)
}

// SetRole changes a user's role. Giving the owner role transfers ownership:
// the current owner becomes admin in the same transaction.
func (s *Service) SetRole(ctx context.Context, actor Session, id string, role Role) (User, error) {
	if _, err := ParseRole(string(role)); err != nil {
		return User{}, err
	}
	org := actor.User.OrgID
	var me, before, after User
	err := store.InOrg(ctx, s.pool, org, func(tx pgx.Tx) error {
		var err error
		if me, before, err = lockPair(ctx, tx, org, actor.User.ID, id); err != nil {
			return err
		}
		if err := check(me, before, role); err != nil {
			return err
		}
		if role == Owner {
			// users_one_owner allows one owner at a time: step down first.
			if _, err := tx.Exec(ctx, `UPDATE users SET role = 'admin' WHERE id = $1 AND org_id = $2`, me.ID, org); err != nil {
				return err
			}
		}
		after, err = scanUser(tx.QueryRow(ctx, `UPDATE users SET role = $1 WHERE id = $2 AND org_id = $3 RETURNING `+userCols,
			string(role), id, org))
		return err
	})
	if err != nil {
		return User{}, wrap("set role", err)
	}
	if role == Owner {
		s.Events.Record(ctx, audit.Event{OrgID: org, Kind: audit.RoleChanged, SubjectID: me.ID, Detail: "owner->admin"})
	}
	if before.Role != role {
		s.Events.Record(ctx, audit.Event{OrgID: org, Kind: audit.RoleChanged, SubjectID: id, Detail: string(before.Role) + "->" + string(role)})
	}
	return after, nil
}

// Delete removes a user; their sessions, tokens and 2FA go with the row.
func (s *Service) Delete(ctx context.Context, actor Session, id string) error {
	org := actor.User.OrgID
	var target User
	err := store.InOrg(ctx, s.pool, org, func(tx pgx.Tx) error {
		me, t, err := lockPair(ctx, tx, org, actor.User.ID, id)
		if err != nil {
			return err
		}
		if err := check(me, t, ""); err != nil {
			return err
		}
		target = t
		_, err = tx.Exec(ctx, `DELETE FROM users WHERE id = $1 AND org_id = $2`, id, org)
		return err
	})
	if err != nil {
		return wrap("delete", err)
	}
	s.Events.Record(ctx, audit.Event{OrgID: org, Kind: audit.UserDeleted, SubjectID: id, Detail: string(target.Role)})
	return nil
}

// ResetTOTP turns 2FA off for the user with this email, for someone who
// lost their authenticator. It is for the CLI and applies no role rules.
func (s *Service) ResetTOTP(ctx context.Context, orgID, email string) (User, error) {
	var u User
	err := store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		var err error
		u, err = scanUser(tx.QueryRow(ctx, `UPDATE users SET totp_enabled = false, totp_secret = NULL, totp_last_step = 0
			WHERE org_id = $1 AND lower(email) = lower($2) RETURNING `+userCols, orgID, strings.TrimSpace(email)))
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrNoUser
	}
	if err != nil {
		return User{}, fmt.Errorf("users: reset 2fa: %w", err)
	}
	s.Events.Record(ctx, audit.Event{OrgID: orgID, Kind: audit.TOTPDisabled, SubjectID: u.ID, Detail: "reset"})
	return u, nil
}
