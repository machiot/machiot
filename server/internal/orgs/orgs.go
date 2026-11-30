// Package orgs manages organisations. The Community edition runs a single
// default organisation, created on first start (docs/editions.md).
package orgs

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/oklog/ulid/v2"

	"github.com/machiot/machiot/server/internal/store"
)

// Default identifies the default organisation.
type Default struct{ ID string }

// EnsureDefault returns the default organisation, creating it if needed. It is
// safe to call concurrently and on every start.
func EnsureDefault(ctx context.Context, pool *pgxpool.Pool) (Default, error) {
	var d Default
	err := store.System(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO orgs (id, name, is_default) VALUES ($1, 'Default', true)
			ON CONFLICT (is_default) WHERE is_default DO NOTHING`, ulid.Make().String()); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT id FROM orgs WHERE is_default`).Scan(&d.ID)
	})
	if err != nil {
		return Default{}, fmt.Errorf("orgs: ensure default: %w", err)
	}
	return d, nil
}
