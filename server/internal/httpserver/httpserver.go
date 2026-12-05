// Package httpserver runs the HTTPS listener and mounts the routes other
// modules contribute through the "routes" Fx group.
package httpserver

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/fx"

	"github.com/machiot/machiot/server/internal/config"
	"github.com/machiot/machiot/web"
)

// Route is one HTTP route contributed by a module. Empty Method mounts every method.
type Route struct {
	Method  string
	Pattern string
	Handler http.Handler
}

// AsRoute annotates a constructor so the Route it returns joins the group.
func AsRoute(f any) any {
	return fx.Annotate(f, fx.ResultTags(`group:"routes"`))
}

// Pinger reports whether the database is reachable.
type Pinger interface {
	Ping(ctx context.Context) error
}

// Draining is closed when the server starts shutting down. Shutdown does not
// cancel the context of a hijacked connection (a WebSocket), so long-lived
// handlers select on it instead.
type Draining chan struct{}

// Module provides the router and the server, started with the application.
var Module = fx.Module("httpserver",
	fx.Provide(
		func(p routerParams) http.Handler {
			r := NewRouter(p.Pool, p.Routes)
			r.NotFound(SPA(web.Dist())) // after routes: real routes and 405s win
			return r
		},
		func() Draining { return make(Draining) },
		New,
	),
	fx.Invoke(func(*http.Server) {}),
)

type routerParams struct {
	fx.In
	Pool   *pgxpool.Pool
	Routes []Route `group:"routes"`
}

// NewRouter returns /healthz plus every contributed route. Module adds the dashboard as its NotFound handler.
func NewRouter(db Pinger, routes []Route) *chi.Mux {
	r := chi.NewRouter()
	r.Use(RecoverJSON)
	r.Use(WithClientIP)
	r.NotFound(func(w http.ResponseWriter, _ *http.Request) {
		WriteError(w, http.StatusNotFound, "not_found", "no such endpoint")
	})
	r.MethodNotAllowed(func(w http.ResponseWriter, _ *http.Request) {
		WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed on this endpoint")
	})
	r.Get("/healthz", func(w http.ResponseWriter, req *http.Request) {
		if err := db.Ping(req.Context()); err != nil {
			http.Error(w, "database unavailable", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("ok"))
	})
	for _, rt := range routes {
		if rt.Method == "" {
			r.Handle(rt.Pattern, rt.Handler) // every method (the /grafana/ proxy)
		} else {
			r.Method(rt.Method, rt.Pattern, rt.Handler)
		}
	}
	return r
}

type serverParams struct {
	fx.In
	LC      fx.Lifecycle
	Cfg     config.Config
	Log     *slog.Logger
	Handler http.Handler
	Drain   Draining
}

// New returns the HTTP server, started and stopped with the application. It
// listens in OnStart, so a busy port or a bad certificate fails the start.
func New(p serverParams) *http.Server {
	srv := &http.Server{Handler: p.Handler, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second}
	var drain sync.Once
	srv.RegisterOnShutdown(func() { drain.Do(func() { close(p.Drain) }) })
	p.LC.Append(fx.Hook{
		OnStart: func(context.Context) error {
			ln, err := listen(p.Cfg)
			if err != nil {
				return err
			}
			lns := []net.Listener{ln}
			if a := p.Cfg.Server.LocalAddr; a != "" { // plaintext, loopback only (config.Validate)
				local, err := net.Listen("tcp", a)
				if err != nil {
					ln.Close()
					return fmt.Errorf("httpserver: local: %w", err)
				}
				lns = append(lns, local)
				p.Log.Info("http listening", "addr", local.Addr().String(), "tls", false, "local", true)
			}
			p.Log.Info("http listening", "addr", ln.Addr().String(), "tls", !p.Cfg.Server.DevMode)
			for _, l := range lns {
				go func() {
					if err := srv.Serve(l); err != nil && !errors.Is(err, http.ErrServerClosed) {
						p.Log.Error("http server stopped", "err", err)
					}
				}()
			}
			return nil
		},
		OnStop: srv.Shutdown,
	})
	return srv
}

// RecoverJSON turns a handler panic into 500 internal and logs it.
// http.ErrAbortHandler is re-panicked so net/http aborts the response.
func RecoverJSON(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			rec := recover()
			if rec == nil {
				return
			}
			if rec == http.ErrAbortHandler {
				panic(rec)
			}
			slog.Error("handler panicked", "method", r.Method, "path", r.URL.Path, "panic", rec)
			WriteError(w, http.StatusInternalServerError, "internal", "internal error")
		}()
		next.ServeHTTP(w, r)
	})
}

// listen opens the listener: plaintext in dev mode, TLS otherwise.
func listen(cfg config.Config) (net.Listener, error) {
	ln, err := net.Listen("tcp", cfg.Server.Addr)
	if err != nil {
		return nil, fmt.Errorf("httpserver: %w", err)
	}
	if cfg.Server.DevMode {
		return ln, nil
	}
	cert, err := tls.LoadX509KeyPair(cfg.Server.TLS.CertFile, cfg.Server.TLS.KeyFile)
	if err != nil {
		ln.Close()
		return nil, fmt.Errorf("httpserver: tls: %w", err)
	}
	return tls.NewListener(ln, &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}), nil
}

// Local reports whether r came in on the loopback listener (server.local_addr): someone at this
// computer, never a device or another machine on the LAN. The Host must be a loopback name too, so a web
// page that rebinds its own domain to 127.0.0.1 is refused.
func Local(r *http.Request, localAddr string) bool {
	a, ok := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr)
	_, port, err := net.SplitHostPort(localAddr)
	host, _, herr := net.SplitHostPort(r.Host)
	if herr != nil {
		host = r.Host
	}
	ip := net.ParseIP(host)
	loopHost := host == "localhost" || (ip != nil && ip.IsLoopback())
	return ok && err == nil && a.IP.IsLoopback() && strconv.Itoa(a.Port) == port && loopHost
}
