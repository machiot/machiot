package users

import (
	"log/slog"
	"net/http"
	"net/url"

	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/fx"

	"github.com/machiot/machiot/server/internal/audit"
	"github.com/machiot/machiot/server/internal/config"
	"github.com/machiot/machiot/server/internal/httpserver"
)

// Module provides the user service and the /api/v1/auth routes.
var Module = fx.Module("users",
	fx.Provide(
		func(pool *pgxpool.Pool, cfg config.Config, ev *audit.Log) *Service {
			s := NewService(pool, cfg.Auth.SessionTTL)
			s.Require2FA = cfg.Auth.Require2FA
			s.Grafana = cfg.Grafana.URL != ""
			n := cfg.Limits.LoginAttemptsPerMin
			s.TOTPFails = httpserver.NewLimiter(n, n)
			s.TokenFails = httpserver.NewLimiter(n, n)
			api := cfg.Limits.APIRequestsPerMin
			s.APILimit = httpserver.NewLimiter(api, api)
			s.Events = ev
			return s
		},
		httpserver.AsRoute(loginRoute),
		httpserver.AsRoute(ownerSetupGetRoute),
		httpserver.AsRoute(ownerSetupPostRoute),
		httpserver.AsRoute(logoutRoute),
		httpserver.AsRoute(meRoute),
		httpserver.AsRoute(totpSetupRoute),
		httpserver.AsRoute(totpEnableRoute),
		httpserver.AsRoute(totpDisableRoute),
		httpserver.AsRoute(passwordRoute),
		httpserver.AsRoute(tokensRoute),
		httpserver.AsRoute(createTokenRoute),
		httpserver.AsRoute(revokeTokenRoute),
		httpserver.AsRoute(eventsRoute),
		httpserver.AsRoute(grafanaRoute),
		fx.Annotate(manageRoutes, fx.ResultTags(`group:"routes,flatten"`)),
	),
)

// grafanaRoute proxies /grafana/* to grafana.url for signed-in users; off (404) when it is empty.
func grafanaRoute(s *Service, cfg config.Config) httpserver.Route {
	h := http.Handler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		httpserver.WriteError(w, http.StatusNotFound, "not_found", "grafana is not configured")
	}))
	if target, err := url.Parse(cfg.Grafana.URL); err == nil && cfg.Grafana.URL != "" {
		h = GrafanaHandler(s, target) // config.Validate already checked the URL
	}
	return httpserver.Route{Pattern: "/grafana/*", Handler: h}
}

func loginRoute(s *Service, cfg config.Config, log *slog.Logger) httpserver.Route {
	n := cfg.Limits.LoginAttemptsPerMin
	return httpserver.Route{Method: http.MethodPost, Pattern: "/api/v1/auth/login",
		Handler: httpserver.Limit(httpserver.NewLimiter(n, n), LoginHandler(s, !cfg.Server.DevMode, log))}
}

func logoutRoute(s *Service, cfg config.Config) httpserver.Route {
	return httpserver.Route{Method: http.MethodPost, Pattern: "/api/v1/auth/logout",
		Handler: s.Require(Viewer, LogoutHandler(s, !cfg.Server.DevMode))}
}

func meRoute(s *Service) httpserver.Route {
	return httpserver.Route{Method: http.MethodGet, Pattern: "/api/v1/auth/me",
		Handler: s.Require(Viewer, MeHandler())}
}

// Token routes are cookie-only (Require, not Allow): a leaked token cannot
// mint, list or revoke tokens.
func tokensRoute(s *Service) httpserver.Route {
	return httpserver.Route{Method: http.MethodGet, Pattern: "/api/v1/tokens",
		Handler: s.Require(Viewer, Ready(TokensHandler(s)))}
}

func createTokenRoute(s *Service) httpserver.Route {
	return httpserver.Route{Method: http.MethodPost, Pattern: "/api/v1/tokens",
		Handler: s.Require(Viewer, Ready(CreateTokenHandler(s)))}
}

func revokeTokenRoute(s *Service) httpserver.Route {
	return httpserver.Route{Method: http.MethodDelete, Pattern: "/api/v1/tokens/{id}",
		Handler: s.Require(Viewer, Ready(RevokeTokenHandler(s)))}
}

// The 2FA routes are cookie-only (Require, never 4b2's Allow), so an API
// token can never change a user's second factor.
func totpSetupRoute(s *Service) httpserver.Route {
	return httpserver.Route{Method: http.MethodPost, Pattern: "/api/v1/auth/2fa/setup",
		Handler: s.Require(Viewer, SetupTOTPHandler(s))}
}

func totpEnableRoute(s *Service) httpserver.Route {
	return httpserver.Route{Method: http.MethodPost, Pattern: "/api/v1/auth/2fa/enable",
		Handler: s.Require(Viewer, s.limitAPI(EnableTOTPHandler(s)))}
}

func totpDisableRoute(s *Service) httpserver.Route {
	return httpserver.Route{Method: http.MethodPost, Pattern: "/api/v1/auth/2fa/disable",
		Handler: s.Require(Viewer, s.limitAPI(DisableTOTPHandler(s)))}
}

// The event log is cookie-only: no token scope covers it.
func eventsRoute(s *Service, l *audit.Log) httpserver.Route {
	return httpserver.Route{Method: http.MethodGet, Pattern: "/api/v1/security-events",
		Handler: s.Require(Admin, Ready(EventsHandler(l)))}
}
