package httppoll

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

// Module serves HTTP polling when transport.httppoll.enabled. The stop hook
// is appended from an Invoke that takes *http.Server, so it comes after the
// HTTP server's hook and runs before it on stop: waiting long-polls are
// released (503) before Shutdown waits for in-flight requests.
var Module = fx.Module("httppoll",
	fx.Provide(newServer, fx.Annotate(routes, fx.ResultTags(`group:"routes,flatten"`))),
	fx.Invoke(stopBeforeHTTP),
)

// newServer returns nil when the transport is disabled.
func newServer(cfg config.Config, devs *devices.Service, gw transport.Gateway, log *slog.Logger) *Server {
	h := cfg.Transport.HTTPPoll
	if !h.Enabled {
		return nil
	}
	n := cfg.Limits.LoginAttemptsPerMin
	return New(Options{
		Auth: devs.Authenticate, Gateway: gw,
		Codec: msg.JSONCodec{MaxBytes: cfg.Limits.MaxEnvelopeBytes}, MaxBytes: cfg.Limits.MaxEnvelopeBytes,
		MaxBatch: h.MaxBatch, MaxWait: h.MaxWait, OfflineAfter: cfg.Devices.OfflineAfter,
		Fails: httpserver.NewLimiter(n, n), Log: log,
	})
}

func routes(s *Server) []httpserver.Route {
	if s == nil {
		return nil
	}
	return s.Routes()
}

func stopBeforeHTTP(lc fx.Lifecycle, _ *http.Server, s *Server) {
	if s != nil {
		lc.Append(fx.StopHook(func(context.Context) { s.Close() }))
	}
}
