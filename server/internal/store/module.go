package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/fx"

	"github.com/machiot/machiot/server/internal/config"
)

// Module provides the pool, migrating the schema at startup when
// db.auto_migrate is true, and closes it on shutdown.
var Module = fx.Module("store", fx.Provide(newPool))

func newPool(lc fx.Lifecycle, cfg config.Config) (*pgxpool.Pool, error) {
	openCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := Open(openCtx, cfg.DB.URL, cfg.DB.MaxConns)
	if err != nil {
		return nil, err
	}
	if cfg.DB.AutoMigrate {
		// Migrations get their own, longer budget: they may wait for another
		// process's migration and may rewrite large tables.
		migrateCtx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		if err := Migrate(migrateCtx, pool); err != nil {
			pool.Close()
			return nil, err
		}
	}
	lc.Append(fx.StopHook(pool.Close))
	return pool, nil
}
