package httpserver

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/fx"

	"github.com/machiot/machiot/server/internal/config"
	"github.com/machiot/machiot/web"
)

type Route struct {
	Method  string
	Pattern string
	Handler http.Handler
}

func AsRoute(f any) any {
	return fx.Annotate(f, fx.ResultTags(`group:"routes"`))
}

type Pinger interface {
	Ping(ctx context.Context) error
}

type Draining chan struct{}

var Module = fx.Module("httpserver",
	fx.Provide(
		func(p routerParams) http.Handler {
			r := NewRouter(p.Pool, p.Routes, p.Cfg.Server.Proxies()...)
			r.NotFound(SPA(web.Dist()))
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
	Cfg    config.Config
	Routes []Route `group:"routes"`
}

func NewRouter(db Pinger, routes []Route, trustedProxies ...netip.Prefix) *chi.Mux {
	r := chi.NewRouter()
	r.Use(RecoverJSON)
	r.Use(ClientIPBehind(trustedProxies))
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
			r.Handle(rt.Pattern, rt.Handler)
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
			if a := p.Cfg.Server.LocalAddr; a != "" {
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
