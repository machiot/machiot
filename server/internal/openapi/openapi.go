// Package openapi serves the OpenAPI document of the /api/v1 routes.
// A new /api/v1 route adds its operation to openapi.json in the same
// commit; TestOpenAPIMatchesRoutes in package app enforces it.
package openapi

import (
	_ "embed"
	"net/http"

	"go.uber.org/fx"

	"github.com/machiot/machiot/server/internal/httpserver"
)

//go:embed openapi.json
var doc []byte

func route() httpserver.Route {
	return httpserver.Route{Method: http.MethodGet, Pattern: "/api/v1/openapi.json",
		Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(doc)
		})}
}

// Module contributes GET /api/v1/openapi.json.
var Module = fx.Module("openapi", fx.Provide(httpserver.AsRoute(route)))
