package ws

import (
	"context"
	"log/slog"
	"net/http"

	"go.uber.org/fx"

	"github.com/machiot/machiot/server/internal/config"
	"github.com/machiot/machiot/server/internal/devices"
	"github.com/machiot/machiot/server/internal/httpserver"
	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/transport"
)

// Module mounts GET /v1/device/ws when transport.ws.enabled. It goes after
// mqtt.Module in app.Options, so its stop hook runs before the gateway's.
var Module = fx.Module("ws", fx.Provide(fx.Annotate(routes, fx.ResultTags(`group:"routes,flatten"`))))

func routes(lc fx.Lifecycle, cfg config.Config, devs *devices.Service, gw transport.Gateway, log *slog.Logger) []httpserver.Route {
	if !cfg.Transport.WS.Enabled {
		return nil
	}
	n := cfg.Limits.LoginAttemptsPerMin
	s := New(Options{
		Auth: devs.Authenticate, Gateway: gw,
		Codec: msg.JSONCodec{MaxBytes: cfg.Limits.MaxEnvelopeBytes}, MaxBytes: cfg.Limits.MaxEnvelopeBytes,
		Fails: httpserver.NewLimiter(n, n), Log: log,
	})
	lc.Append(fx.StopHook(func(context.Context) { s.Close() }))
	return []httpserver.Route{{Method: http.MethodGet, Pattern: "/v1/device/ws", Handler: s}}
}
