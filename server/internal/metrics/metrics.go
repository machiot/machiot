// Package metrics serves Prometheus metrics on their own listener.
package metrics

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.uber.org/fx"

	"github.com/machiot/machiot/server/internal/alerts"
	"github.com/machiot/machiot/server/internal/config"
	"github.com/machiot/machiot/server/internal/gateway"
	"github.com/machiot/machiot/server/internal/telemetry"
)

// Module serves Handler on metrics.addr while metrics.enabled.
var Module = fx.Module("metrics", fx.Invoke(serve))

// Handler serves the Go runtime and process collectors and cs.
func Handler(cs ...prometheus.Collector) http.Handler {
	reg := prometheus.NewRegistry()
	reg.MustRegister(collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
	reg.MustRegister(cs...)
	return promhttp.HandlerFor(reg, promhttp.HandlerOpts{})
}

func serve(lc fx.Lifecycle, cfg config.Config, gw *gateway.Gateway, tel *telemetry.Service, al *alerts.Service, log *slog.Logger) {
	if !cfg.Metrics.Enabled {
		return
	}
	srv := &http.Server{Addr: cfg.Metrics.Addr, Handler: Handler(slices.Concat(gw.Collectors(), tel.Collectors(), al.Collectors())...), ReadHeaderTimeout: 10 * time.Second}
	lc.Append(fx.Hook{
		OnStart: func(context.Context) error {
			ln, err := net.Listen("tcp", srv.Addr)
			if err != nil {
				return fmt.Errorf("metrics: %w", err)
			}
			go func() {
				if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
					log.Error("metrics server", "err", err)
				}
			}()
			log.Info("metrics listening", "addr", ln.Addr().String())
			if !loopback(srv.Addr) {
				log.Warn("metrics.addr is not a loopback address: metrics are unauthenticated, keep them off the public network", "addr", srv.Addr)
			}
			return nil
		},
		OnStop: srv.Shutdown,
	})
}

// loopback reports whether addr names only the loopback interface.
func loopback(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
