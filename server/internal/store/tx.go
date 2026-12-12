package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const RLSRole = "iotd_rls"

func InOrg(ctx context.Context, pool *pgxpool.Pool, orgID string, fn func(pgx.Tx) error) error {
	if orgID == "" {
		return errors.New("store: empty org id")
	}
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT set_config('role', $1, true), set_config('app.org_id', $2, true)", RLSRole, orgID); err != nil {
			return fmt.Errorf("store: set role and org: %w", err)
		}
		return fn(tx)
	})
}

func System(ctx context.Context, pool *pgxpool.Pool, fn func(pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT set_config('app.system', 'on', true)"); err != nil {
			return fmt.Errorf("store: set system: %w", err)
		}
		return fn(tx)
	})
}
