package app

import (
	"log/slog"
	"os"

	"go.uber.org/fx"
	"go.uber.org/fx/fxevent"

	"github.com/machiot/machiot/server/internal/alerts"
	"github.com/machiot/machiot/server/internal/api"
	"github.com/machiot/machiot/server/internal/audit"
	"github.com/machiot/machiot/server/internal/commands"
	"github.com/machiot/machiot/server/internal/config"
	"github.com/machiot/machiot/server/internal/deploys"
	"github.com/machiot/machiot/server/internal/devices"
	"github.com/machiot/machiot/server/internal/fwbuild"
	"github.com/machiot/machiot/server/internal/gateway"
	"github.com/machiot/machiot/server/internal/httpserver"
	"github.com/machiot/machiot/server/internal/live"
	"github.com/machiot/machiot/server/internal/loops"
	"github.com/machiot/machiot/server/internal/mcp"
	"github.com/machiot/machiot/server/internal/metrics"
	"github.com/machiot/machiot/server/internal/openapi"
	"github.com/machiot/machiot/server/internal/orgs"
	"github.com/machiot/machiot/server/internal/ota"
	"github.com/machiot/machiot/server/internal/panels"
	"github.com/machiot/machiot/server/internal/pins"
	"github.com/machiot/machiot/server/internal/store"
	"github.com/machiot/machiot/server/internal/telemetry"
	"github.com/machiot/machiot/server/internal/transport/httppoll"
	"github.com/machiot/machiot/server/internal/transport/mqtt"
	"github.com/machiot/machiot/server/internal/transport/ws"
	"github.com/machiot/machiot/server/internal/updater"
	"github.com/machiot/machiot/server/internal/users"
)

func Options(cfg config.Config) fx.Option {
	cfg, devListener := withDevListener(cfg)
	return fx.Options(
		fx.Supply(cfg),
		fx.Provide(newLogger),
		fx.Invoke(func(l *slog.Logger) {
			if devListener {
				l.Warn("dev_mode: no MQTT listener configured, serving plaintext MQTT on loopback; set transport.mqtt.plain_addr (e.g. :1883) to accept devices from the network",
					"transport.mqtt.plain_addr", devPlainAddr)
			}
		}),
		fx.WithLogger(func(l *slog.Logger) fxevent.Logger { return &fxevent.SlogLogger{Logger: l} }),
		fx.StopTimeout(cfg.Server.ShutdownTimeout),
		store.Module,
		orgs.Module,
		live.Module,
		devices.Module,
		pins.Module,
		commands.Module,
		telemetry.Module,
		alerts.Module,
		ota.Module,
		loops.Module,
		fwbuild.Module,
		deploys.Module,
		panels.Module,
		fx.Invoke(func(h *live.Hub, d *devices.Service, p *pins.Service, c *commands.Service, t *telemetry.Service, a *alerts.Service, r *ota.Rollouts, l *loops.Service, dp *deploys.Service, pn *panels.Service) {
			d.Live, p.Live, c.Live, t.Events, a.Events, r.Live, l.Live, l.Alerts = h, h, h, h, h, h, h, a
			dp.Live, pn.Live = h, h
		}),
		gateway.Module,
		metrics.Module,
		mqtt.Module,
		ws.Module,
		httppoll.Module,
		audit.Module,
		users.Module,
		api.Module,
		updater.Module,
		mcp.Module,
		openapi.Module,
		httpserver.Module,
	)
}

func newLogger(cfg config.Config) *slog.Logger {
	var level slog.Level
	_ = level.UnmarshalText([]byte(cfg.Log.Level))
	opts := &slog.HandlerOptions{Level: level}
	if cfg.Log.Format == "text" {
		return slog.New(slog.NewTextHandler(os.Stderr, opts))
	}
	return slog.New(slog.NewJSONHandler(os.Stderr, opts))
}

const devPlainAddr = "127.0.0.1:1883"

func withDevListener(cfg config.Config) (config.Config, bool) {
	m := cfg.Transport.MQTT
	tls := cfg.Server.TLS.CertFile != "" || cfg.Server.TLS.KeyFile != ""
	if !cfg.Server.DevMode || !m.Enabled || m.PlainAddr != "" || tls {
		return cfg, false
	}
	cfg.Transport.MQTT.PlainAddr = devPlainAddr
	return cfg, true
}
