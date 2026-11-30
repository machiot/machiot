package telemetry

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/fx"

	"github.com/machiot/machiot/server/internal/config"
)

// Module provides *Service and keeps the partitions current.
var Module = fx.Module("telemetry",
	fx.Provide(func(pool *pgxpool.Pool, cfg config.Config) *Service { return NewService(pool, cfg.Telemetry) }),
	fx.Invoke(run),
)

// run creates the partitions before the server accepts devices, then
// checks them hourly.
func run(lc fx.Lifecycle, s *Service, log *slog.Logger) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	lc.Append(fx.Hook{
		OnStart: func(start context.Context) error {
			if err := s.Partitions(start); err != nil {
				cancel()
				return fmt.Errorf("telemetry partitions: %w", err)
			}
			go func() {
				defer close(done)
				t := time.NewTicker(time.Hour)
				defer t.Stop()
				for {
					select {
					case <-ctx.Done():
						return
					case <-t.C:
						if err := s.Partitions(ctx); err != nil {
							log.Error("telemetry partitions", "err", err)
						}
					}
				}
			}()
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
