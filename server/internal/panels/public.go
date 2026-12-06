package panels

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/machiot/machiot/server/internal/store"
)

// Shared is a panel as its public link serves it. Display and Controls are the levels
// actually served: Hidden where the cap forbids the stored level or a password level has no password.
type Shared struct {
	ID, OrgID, Name   string
	Display, Controls string
	PwHash            string
	Epoch             int
	Doc               Doc
}

// ByToken finds the panel behind a public link. It returns ErrNotFound when there is none
// or nothing on it is served. The org lookup is the one query on panels outside an org context.
func (s *Service) ByToken(ctx context.Context, token string) (Shared, error) {
	var sh Shared
	if token == "" {
		return sh, ErrNotFound
	}
	err := store.System(ctx, s.pool, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT org_id FROM panels WHERE share_token = $1`, token).Scan(&sh.OrgID)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Shared{}, ErrNotFound
	}
	if err != nil {
		return Shared{}, fmt.Errorf("panels: by token: %w", err)
	}
	var doc string
	err = store.InOrg(ctx, s.pool, sh.OrgID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT id, name, share_display, share_controls, share_pw_hash, share_epoch, doc::text
			FROM panels WHERE share_token = $1 AND org_id = $2`, token, sh.OrgID).
			Scan(&sh.ID, &sh.Name, &sh.Display, &sh.Controls, &sh.PwHash, &sh.Epoch, &doc)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Shared{}, ErrNotFound // regenerated between the two queries
	}
	if err != nil {
		return Shared{}, fmt.Errorf("panels: by token: %w", err)
	}
	if err := json.Unmarshal([]byte(doc), &sh.Doc); err != nil {
		return Shared{}, fmt.Errorf("panels: by token: %w", err)
	}
	sh.Display = effective(s.cap(), sh.Display, sh.PwHash != "", false)
	sh.Controls = effective(s.cap(), sh.Controls, sh.PwHash != "", true)
	if sh.Display == Hidden && sh.Controls == Hidden {
		return Shared{}, ErrNotFound
	}
	return sh, nil
}

// effective is the level served: Hidden when the cap forbids it, or when it needs a password that is not set.
func effective(cap, level string, hasPw, controls bool) string {
	if !allowed(cap, level, controls) || (level == Password && !hasPw) {
		return Hidden
	}
	return level
}
