package panels

import (
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/fx"

	"github.com/machiot/machiot/server/internal/audit"
	"github.com/machiot/machiot/server/internal/config"
)

var Module = fx.Module("panels", fx.Provide(func(pool *pgxpool.Pool, a *audit.Log, cfg config.Config) *Service {
	s := NewService(pool)
	s.Audit = a
	s.PublicSharing = cfg.Panels.PublicSharing
	return s
}))
