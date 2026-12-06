package updater

import (
	"context"
	"log/slog"

	"go.uber.org/fx"

	"github.com/machiot/machiot/server/internal/config"
)

type moduleParams struct {
	fx.In
	LC         fx.Lifecycle
	Cfg        config.Config
	Log        *slog.Logger
	Shutdowner fx.Shutdowner `optional:"true"`
}

// Module provides *Service and starts its background release check loop in Fx.
var Module = fx.Module("updater",
	fx.Provide(func(p moduleParams) *Service {
		var shutdown func()
		if p.Shutdowner != nil {
			shutdown = func() {
				if err := p.Shutdowner.Shutdown(); err != nil {
					p.Log.Error("updater shutdown", "err", err)
				}
			}
		}
		svc := New(Options{
			Enabled:        p.Cfg.Updates.Enabled,
			Desktop:        p.Cfg.Server.LocalAddr != "",
			AutoDownload:   p.Cfg.Updates.AutoDownload,
			CheckEvery:     p.Cfg.Updates.CheckEvery,
			Dir:            p.Cfg.Updates.Dir,
			CurrentVersion: p.Cfg.Version,
			Log:            p.Log,
			Shutdown:       shutdown,
		})
		ctx, cancel := context.WithCancel(context.Background())
		p.LC.Append(fx.Hook{
			OnStart: func(context.Context) error {
				svc.StartLoop(ctx)
				return nil
			},
			OnStop: func(context.Context) error {
				cancel()
				svc.Close()
				return nil
			},
		})
		return svc
	}),
)
