package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// RLSRole is the role transactions switch to so Row-Level Security applies.
const RLSRole = "iotd_rls"

// InOrg runs fn in a transaction scoped to orgID. Row-Level Security limits
// every statement to that organisation's rows, as a second line of defence
// behind the org_id filter every query also carries.
func InOrg(ctx context.Context, pool *pgxpool.Pool, orgID string, fn func(pgx.Tx) error) error {
	if orgID == "" {
		return errors.New("store: empty org id")
	}
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SET LOCAL ROLE "+RLSRole); err != nil {
			return fmt.Errorf("store: set role: %w", err)
		}
		if _, err := tx.Exec(ctx, "SELECT set_config('app.org_id', $1, true)", orgID); err != nil {
			return fmt.Errorf("store: set org: %w", err)
		}
		return fn(tx)
	})
}

// System runs fn in a transaction with no organisation scope. It sets
// app.system, which the system_access policy (00011) requires: with RLS
// forced, the owning role sees no rows without it. Use it only for lookups
// made before the organisation is known (claiming a provisioning token,
// authenticating a device), for sweeps across organisations, and for
// bootstrap.
func System(ctx context.Context, pool *pgxpool.Pool, fn func(pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT set_config('app.system', 'on', true)"); err != nil {
			return fmt.Errorf("store: set system: %w", err)
		}
		return fn(tx)
	})
}
