package devices

import (
	"log/slog"
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/fx"

	"github.com/machiot/machiot/server/internal/audit"
	"github.com/machiot/machiot/server/internal/config"
	"github.com/machiot/machiot/server/internal/httpserver"
)

// Module provides the registry and the provisioning route.
var Module = fx.Module("devices",
	fx.Provide(
		func(pool *pgxpool.Pool, cfg config.Config, ev *audit.Log) *Service {
			s := NewService(pool, cfg.Devices.ProvisioningTokenTTL)
			s.Events = ev
			return s
		},
		httpserver.AsRoute(provisionRoute),
	),
)

func provisionRoute(svc *Service, cfg config.Config, log *slog.Logger) (httpserver.Route, error) {
	eps, err := Endpoints(cfg)
	if err != nil {
		return httpserver.Route{}, err
	}
	n := cfg.Limits.LoginAttemptsPerMin
	return httpserver.Route{
		Method:  http.MethodPost,
		Pattern: "/v1/device/provision",
		Handler: httpserver.Limit(httpserver.NewLimiter(n, n), ProvisionHandler(svc, eps, log)),
	}, nil
}
