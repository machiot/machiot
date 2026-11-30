package ota

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"

	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/fx"

	"github.com/machiot/machiot/server/internal/audit"
	"github.com/machiot/machiot/server/internal/commands"
	"github.com/machiot/machiot/server/internal/config"
	"github.com/machiot/machiot/server/internal/devices"
	"github.com/machiot/machiot/server/internal/httpserver"
)

// Module provides *Service, *Rollouts and the device download route, and
// runs the rollout loop. A set but unreadable or invalid
// ota.public_key_file stops the server at start-up.
var Module = fx.Module("ota",
	fx.Provide(fromConfig, newRollouts, httpserver.AsRoute(downloadRoute)),
	fx.Invoke(runRollouts),
)

func newRollouts(cfg config.Config, pool *pgxpool.Pool, cmds *commands.Service, events *audit.Log) *Rollouts {
	r := NewRollouts(pool, cmds, cfg)
	r.Audit = events
	return r
}

func runRollouts(lc fx.Lifecycle, r *Rollouts, log *slog.Logger) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	lc.Append(fx.Hook{
		OnStart: func(context.Context) error {
			go func() {
				defer close(done)
				r.Run(ctx, TickEvery, log)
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

func downloadRoute(cfg config.Config, s *Service, devs *devices.Service, log *slog.Logger) httpserver.Route {
	n := cfg.Limits.LoginAttemptsPerMin
	return httpserver.Route{Method: http.MethodGet, Pattern: "/v1/device/firmware/{id}",
		Handler: s.Download(devs.Authenticate, httpserver.NewLimiter(n, n), log)}
}

func fromConfig(cfg config.Config, pool *pgxpool.Pool, events *audit.Log) (*Service, error) {
	s := New(pool, nil, cfg.OTA.StorageDir)
	s.Events = events
	if f := cfg.OTA.PublicKeyFile; f != "" {
		b, err := os.ReadFile(f)
		if err != nil {
			return nil, fmt.Errorf("ota.public_key_file: %w", err)
		}
		if s.pub, err = ParsePublicKey(b); err != nil {
			return nil, fmt.Errorf("ota.public_key_file %s: %w", f, err)
		}
	}
	if f := cfg.OTA.BuildKeyFile; f != "" {
		b, err := os.ReadFile(f)
		if err != nil {
			return nil, fmt.Errorf("ota.build_key_file: %w", err)
		}
		k, err := ParsePrivateKey(b)
		if err != nil {
			return nil, fmt.Errorf("ota.build_key_file %s: %w", f, err)
		}
		s.WithBuildKey(k)
	}
	return s, nil
}
