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
)

// dispatcher serves internal requests through the /api/v1 routes, in process.
type dispatcher struct{ h http.Handler }

func newDispatcher(d api.Deps) dispatcher {
	r := chi.NewRouter()
	for _, rt := range api.Routes(d) {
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
		return http.StatusBadRequest, []byte(`{"error":{"code":"invalid_request","message":"bad path"}}`)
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
