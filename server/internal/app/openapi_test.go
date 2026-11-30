package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"

	"github.com/machiot/machiot/server/internal/httpserver"
)

// TestOpenAPIMatchesRoutes keeps openapi.json and the router in step.
func TestOpenAPIMatchesRoutes(t *testing.T) {
	var routes []httpserver.Route
	var h http.Handler
	a := fxtest.New(t, Options(serveConfig(t)),
		fx.Invoke(fx.Annotate(func(rs []httpserver.Route) { routes = rs }, fx.ParamTags(`group:"routes"`))),
		fx.Populate(&h))
	a.RequireStart()
	defer a.RequireStop()

	mounted := map[string]bool{}
	for _, rt := range routes {
		if strings.HasPrefix(rt.Pattern, "/api/v1/") {
			mounted[rt.Method+" "+rt.Pattern] = true
		}
	}

	srv := httptest.NewServer(h)
	defer srv.Close()
	res, err := http.Get(srv.URL + "/api/v1/openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != "application/json" {
		t.Fatalf("GET openapi.json: %d %q", res.StatusCode, res.Header.Get("Content-Type"))
	}
	var doc struct {
		OpenAPI string `json:"openapi"`
		Paths   map[string]map[string]struct {
			OperationID string         `json:"operationId"`
			Responses   map[string]any `json:"responses"`
		} `json:"paths"`
	}
	if err := json.NewDecoder(res.Body).Decode(&doc); err != nil {
		t.Fatalf("openapi.json: %v", err)
	}
	if doc.OpenAPI != "3.1.0" {
		t.Fatalf("openapi = %q, want 3.1.0", doc.OpenAPI)
	}

	documented, ids := map[string]bool{}, map[string]bool{}
	for path, ops := range doc.Paths {
		for method, op := range ops {
			key := strings.ToUpper(method) + " " + path
			documented[key] = true
			if op.OperationID == "" || ids[op.OperationID] {
				t.Errorf("%s: operationId %q missing or repeated", key, op.OperationID)
			}
			ids[op.OperationID] = true
			if len(op.Responses) == 0 {
				t.Errorf("%s: no responses", key)
			}
		}
	}
	for k := range mounted {
		if !documented[k] {
			t.Errorf("%s is mounted but not in openapi.json", k)
		}
	}
	for k := range documented {
		if !mounted[k] {
			t.Errorf("%s is in openapi.json but not mounted", k)
		}
	}
}
