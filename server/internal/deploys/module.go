package deploys

import (
	"context"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/fx"

	"github.com/machiot/machiot/server/internal/audit"
	"github.com/machiot/machiot/server/internal/config"
	"github.com/machiot/machiot/server/internal/fwbuild"
	"github.com/machiot/machiot/server/internal/ota"
)

// Module provides the deploy service and runs its ticker.
var Module = fx.Module("deploys", fx.Provide(newService), fx.Invoke(run))

func newService(cfg config.Config, pool *pgxpool.Pool, fw *ota.Service, ro *ota.Rollouts, fb *fwbuild.Client, events *audit.Log) *Service {
	s := New(pool, fw, ro, fb, cfg.Version)
	s.Audit = events
	return s
}

func run(lc fx.Lifecycle, s *Service, log *slog.Logger) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	lc.Append(fx.Hook{
		OnStart: func(context.Context) error {
			go func() { defer close(done); s.Run(ctx, TickEvery, log) }()
			return nil
		},
		OnStop: func(stop context.Context) error {
			cancel()
			select {
			case <-done:
			case <-stop.Done():
			}
			return nil
		},
	})
}
