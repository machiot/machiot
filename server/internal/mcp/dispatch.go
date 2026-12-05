// Package mcp serves the Model Context Protocol at POST /mcp (docs/server/mcp.md).
// Every tool is an internal request to the REST API routes, so roles, scopes,
// the rate limit, audit and validation are the API's own.
package mcp

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"

	"github.com/go-chi/chi/v5"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/machiot/machiot/server/internal/api"
	"github.com/machiot/machiot/server/internal/httpserver"
)

// dispatcher serves internal requests through the /api/v1 routes, in process.
type dispatcher struct{ h http.Handler }

func newDispatcher(d api.Deps) dispatcher { return routesDispatcher(api.Routes(d)) }

// routesDispatcher serves routes with the outer router's panic recovery (a
// tool handler's panic would otherwise crash machiotd) and flat JSON errors
// for unknown paths and methods.
func routesDispatcher(routes []httpserver.Route) dispatcher {
	r := chi.NewRouter()
	r.Use(httpserver.RecoverJSON)
	r.NotFound(func(w http.ResponseWriter, _ *http.Request) {
		httpserver.WriteError(w, http.StatusNotFound, "not_found", "no such route")
	})
	r.MethodNotAllowed(func(w http.ResponseWriter, _ *http.Request) {
		httpserver.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
	})
	for _, rt := range routes {
		if rt.Method == "" {
			r.Handle(rt.Pattern, rt.Handler)
			continue
		}
		r.Method(rt.Method, rt.Pattern, rt.Handler)
	}
	return dispatcher{h: r}
}

// do serves one request with the caller's Authorization header. ctx is the
// /mcp request's context, so it carries the client IP for the token limiter.
func (x dispatcher) do(ctx context.Context, authz, method, target string, body []byte) (int, []byte) {
	var rd io.Reader = http.NoBody
	if body != nil {
		rd = bytes.NewReader(body)
	}
	// Drop the outer router's route context: chi treats a request that has
	// one as already routed and would match /mcp's method and path again.
	ctx = context.WithValue(ctx, chi.RouteCtxKey, nil)
	req, err := http.NewRequestWithContext(ctx, method, target, rd)
	if err != nil {
		return http.StatusBadRequest, []byte(`{"code":"invalid_request","message":"bad path","details":{}}`)
	}
	if authz != "" {
		req.Header.Set("Authorization", authz)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	x.h.ServeHTTP(rec, req)
	return rec.Code, rec.Body.Bytes()
}

// result turns an API reply into a tool result. API errors are tool errors
// (IsError), not protocol errors, so the model sees the code and message.
func result(status int, body []byte) *sdk.CallToolResult {
	text := string(body)
	if len(body) == 0 {
		text = `{"ok":true}`
	}
	if status >= 300 {
		return &sdk.CallToolResult{IsError: true, Content: []sdk.Content{&sdk.TextContent{Text: fmt.Sprintf("HTTP %d: %s", status, body)}}}
	}
	return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: text}}}
}
