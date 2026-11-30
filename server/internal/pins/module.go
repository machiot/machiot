package pins

import (
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/fx"

	"github.com/machiot/machiot/server/internal/audit"
)

// Module provides the pins service, recording bus changes in the audit log.
var Module = fx.Module("pins", fx.Provide(func(pool *pgxpool.Pool, ev *audit.Log) *Service {
	s := NewService(pool)
	s.Events = ev
	return s
}))
