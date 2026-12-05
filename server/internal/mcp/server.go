package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"go.uber.org/fx"

	"github.com/machiot/machiot/server/internal/api"
	"github.com/machiot/machiot/server/internal/config"
	"github.com/machiot/machiot/server/internal/httpserver"
	"github.com/machiot/machiot/server/internal/live"
	"github.com/machiot/machiot/server/internal/users"
)

// instructions are the firm rules every client gets at initialize. Longer
// workflows live in the machiot skill (agents/skills/machiot).
const instructions = `Machiot controls ESP32 and ESP8266 boards: pins, I2C chips, on-device loops, firmware and telemetry.

Rules:
1. Find devices with list_devices. Before acting on one, check with get_device that online is true; commands to an offline device wait and then expire.
2. Every tool that changes state moves real hardware or changes the fleet: all tools except get_*, list_*, check_loop and loop_guide, and send_command except pin.read, ping and i2c.scan. Ask the user before calling one, saying what will happen.
3. Before save_loop, call loop_guide once, then check_loop until it compiles without errors.
4. A failed call returns "HTTP <status>: <error JSON>". 403 insufficient_scope means the token lacks a scope; tell the user which one. 409 feature_absent means the device's build lacks the feature (a loop build has no pin commands).
5. send_command waits up to 10 s. If it returns status pending, the device has not answered yet: check later with get_command, do not resend.`

// server holds what the custom tool handlers need.
type server struct {
	x    dispatcher
	hub  *live.Hub
	wait time.Duration // send_command's ack wait
}

// newServer returns the MCP server with every tool registered.
func newServer(d api.Deps, version string) (*sdk.Server, *server) {
	s := &server{x: newDispatcher(d), hub: d.Hub, wait: 10 * time.Second}
	srv := sdk.NewServer(&sdk.Implementation{Name: "machiot", Title: "Machiot", Version: version},
		&sdk.ServerOptions{Instructions: instructions})
	for _, t := range tools {
		h := s.restTool(t)
		if t.name == "send_command" {
			h = s.sendCommand(t)
		}
		srv.AddTool(t.sdkTool(), h)
	}
	srv.AddTool(&sdk.Tool{
		Name:        "loop_guide",
		Description: "Return the loop graph format: node types, their params and inputs, wiring rules and examples. Read it before writing a loop for check_loop or save_loop.",
		InputSchema: json.RawMessage(`{"type": "object", "properties": {}, "additionalProperties": false}`),
		Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true},
	}, func(context.Context, *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
		return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: loopGuideText()}}}, nil
	})
	return srv, s
}

// restTool serves t by its route.
func (s *server) restTool(t tool) sdk.ToolHandler {
	return func(ctx context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
		method, target, body, err := t.request(req.Params.Arguments)
		if err != nil {
			return invalidArguments(err), nil
		}
		return result(s.x.do(ctx, authz(req), method, target, body)), nil
	}
}

// invalidArguments is the tool error for arguments that map to no request.
func invalidArguments(err error) *sdk.CallToolResult {
	b, _ := json.Marshal(map[string]any{"code": "invalid_arguments", "message": err.Error(), "details": map[string]any{}})
	return result(http.StatusBadRequest, b)
}

// authz is the /mcp request's Authorization header; TokenOnly checked it.
func authz(req *sdk.CallToolRequest) string {
	if req.Extra == nil || req.Extra.Header == nil {
		return ""
	}
	return req.Extra.Header.Get("Authorization")
}

// Handler serves POST /mcp: API tokens only, same-origin or non-browser only.
func Handler(d api.Deps, version string) http.Handler {
	srv, _ := newServer(d, version)
	h := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return srv },
		&sdk.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	cop := http.NewCrossOriginProtection()
	cop.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		httpserver.WriteError(w, http.StatusForbidden, "forbidden", "cross-origin request refused")
	}))
	return cop.Handler(d.Users.TokenOnly(users.Viewer, users.ScopeDevicesRead, h))
}

// Module mounts POST /mcp when mcp.enabled.
var Module = fx.Module("mcp", fx.Provide(fx.Annotate(routes, fx.ResultTags(`group:"routes,flatten"`))))

func routes(cfg config.Config, d api.Deps) []httpserver.Route {
	if !cfg.MCP.Enabled {
		return nil
	}
	return []httpserver.Route{{Method: http.MethodPost, Pattern: "/mcp", Handler: Handler(d, cfg.Version)}}
}
