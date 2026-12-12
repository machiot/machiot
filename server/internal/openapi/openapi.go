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

var Module = fx.Module("openapi", fx.Provide(httpserver.AsRoute(route)))
