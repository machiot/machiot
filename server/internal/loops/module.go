package loops

import (
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/fx"

	"github.com/machiot/machiot/server/internal/audit"
	"github.com/machiot/machiot/server/internal/commands"
)

// Module provides the loop service.
var Module = fx.Module("loops", fx.Provide(newService))

func newService(pool *pgxpool.Pool, cmds *commands.Service, events *audit.Log) *Service {
	s := NewService(pool, cmds)
	s.Audit = events
	return s
}
