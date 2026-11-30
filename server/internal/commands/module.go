package commands

import (
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/fx"

	"github.com/machiot/machiot/server/internal/config"
)

// Module provides the commands service.
var Module = fx.Module("commands", fx.Provide(func(pool *pgxpool.Pool, cfg config.Config) *Service {
	return NewService(pool, cfg.Commands)
}))
