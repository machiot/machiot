package gateway

import (
	"context"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/fx"

	"github.com/machiot/machiot/server/internal/alerts"
	"github.com/machiot/machiot/server/internal/commands"
	"github.com/machiot/machiot/server/internal/config"
	"github.com/machiot/machiot/server/internal/devices"
	"github.com/machiot/machiot/server/internal/loops"
	"github.com/machiot/machiot/server/internal/ota"
	"github.com/machiot/machiot/server/internal/pins"
	"github.com/machiot/machiot/server/internal/telemetry"
	"github.com/machiot/machiot/server/internal/transport"
)

// Module provides the gateway as *Gateway and as transport.Gateway, and runs
// it even when no transport asks for it (presence reset, sweeps).
var Module = fx.Module("gateway",
	fx.Provide(newGateway, func(g *Gateway) transport.Gateway { return g }),
	fx.Invoke(func(*Gateway) {}),
)

type params struct {
	fx.In
	LC        fx.Lifecycle
	Cfg       config.Config
	Pool      *pgxpool.Pool
	Devices   *devices.Service
	Pins      *pins.Service
	Commands  *commands.Service
	Telemetry *telemetry.Service
	Alerts    *alerts.Service
	Rollouts  *ota.Rollouts
	Loops     *loops.Service
	Log       *slog.Logger
}

// newGateway appends the run hook here, in the constructor, so it comes
// before every transport's hook: transports start after the gateway and
// stop before it.
func newGateway(p params) *Gateway {
	g := New(Options{Devices: p.Devices, Pins: p.Pins, Commands: p.Commands, Telemetry: p.Telemetry, Alerts: p.Alerts, Rollouts: p.Rollouts, Loops: p.Loops, Limits: p.Cfg.Limits, Log: p.Log})
	var cancel context.CancelFunc
	var wait func()
	p.LC.Append(fx.Hook{
		OnStart: func(context.Context) error {
			ctx, c := context.WithCancel(context.Background())
			w, err := g.run(ctx, p.Pool)
			if err != nil {
				c()
				return err
			}
			cancel, wait = c, w
			return nil
		},
		// Fx calls OnStop only if OnStart succeeded, so cancel and wait are set.
		OnStop: func(context.Context) error {
			cancel()
			wait()
			return nil
		},
	})
	return g
}
