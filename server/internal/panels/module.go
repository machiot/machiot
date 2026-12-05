package panels

import (
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/fx"

	"github.com/machiot/machiot/server/internal/audit"
)

var Module = fx.Module("panels", fx.Provide(func(pool *pgxpool.Pool, a *audit.Log) *Service {
	s := NewService(pool)
	s.Audit = a
	return s
}))
