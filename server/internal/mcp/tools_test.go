package mcp

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/machiot/machiot/server/internal/api"
	"github.com/machiot/machiot/server/internal/users"
)

// Every REST-backed tool must hit a real route of api.Routes.
func TestToolsHitRoutes(t *testing.T) {
	r := chi.NewRouter()
	for _, rt := range api.Routes(api.Deps{Users: users.NewService(nil, time.Hour)}) {
		r.Method(rt.Method, rt.Pattern, rt.Handler)
	}
	seen := map[string]bool{}
	for _, tl := range tools {
		if seen[tl.name] {
			t.Errorf("duplicate tool %s", tl.name)
		}
		seen[tl.name] = true
		path, _, _ := strings.Cut(tl.path, "?")
		path = paramRE.ReplaceAllString(path, "x")
		if !r.Match(chi.NewRouteContext(), tl.method, path) {
			t.Errorf("%s: no route %s %s", tl.name, tl.method, tl.path)
		}
	}
}

// Every schema must be a valid JSON object schema, and every path parameter
// must be a required property.
func TestToolSchemas(t *testing.T) {
	if len(tools) != 36 { // + loop_guide = 37 over MCP; docs/server/mcp.md lists them
		t.Errorf("%d REST tools, want 36", len(tools))
	}
	for _, tl := range tools {
		var s struct {
			Type       string                     `json:"type"`
			Properties map[string]json.RawMessage `json:"properties"`
			Required   []string                   `json:"required"`
		}
		if err := json.Unmarshal(tl.sdkTool().InputSchema.(json.RawMessage), &s); err != nil {
			t.Fatalf("%s: %v", tl.name, err)
		}
		if s.Type != "object" {
			t.Errorf("%s: type %q", tl.name, s.Type)
		}
		for _, name := range s.Required {
			if _, ok := s.Properties[name]; !ok {
				t.Errorf("%s: required %s has no property", tl.name, name)
			}
		}
		for _, m := range paramRE.FindAllStringSubmatch(tl.path, -1) {
			if _, ok := s.Properties[m[1]]; !ok {
				t.Errorf("%s: path param %s has no property", tl.name, m[1])
			}
		}
		// The instructions' confirmation rule names the read-only tools by this shape.
		readOnly := strings.HasPrefix(tl.name, "get_") || strings.HasPrefix(tl.name, "list_") || tl.name == "check_loop"
		if tl.write == readOnly {
			t.Errorf("%s: write %v breaks the get_/list_ naming rule", tl.name, tl.write)
		}
		if len(tl.desc) < 20 {
			t.Errorf("%s: description too short", tl.name)
		}
	}
}

func TestRequest(t *testing.T) {
	byName := map[string]tool{}
	for _, tl := range tools {
		byName[tl.name] = tl
	}
	cases := []struct {
		tool, args, method, target, body string
	}{
		{"get_device", `{"device_id":"01J"}`, "GET", "/api/v1/devices/01J", ""},
		{"get_device", `{"device_id":"../users"}`, "GET", "/api/v1/devices/..%2Fusers", ""},
		{"get_telemetry", `{"device_id":"d","key":["a","b"],"step":60}`, "GET", "/api/v1/devices/d/telemetry?key=a&key=b&step=60", ""},
		{"check_loop", `{"device_id":"d","nodes":[],"wires":[]}`, "PUT", "/api/v1/devices/d/loop?dry_run=1", `{"nodes":[],"wires":[]}`},
		{"set_loop_param", `{"device_id":"d","name":"limit","value":12}`, "PUT", "/api/v1/devices/d/loop/params/limit", `{"value":12}`},
		{"run_loop", `{"device_id":"d"}`, "POST", "/api/v1/devices/d/loop/run", `{}`},
		{"detach_i2c_device", `{"device_id":"d","addr":60}`, "DELETE", "/api/v1/devices/d/i2c/devices/60", ""},
		{"list_alerts", `{"device":null,"open":true,"limit":null}`, "GET", "/api/v1/alerts?open=true", ""},
	}
	for _, c := range cases {
		m, target, body, err := byName[c.tool].request(json.RawMessage(c.args))
		if err != nil {
			t.Fatalf("%s: %v", c.tool, err)
		}
		if m != c.method || target != c.target || string(body) != c.body {
			t.Errorf("%s: got %s %s %s", c.tool, m, target, body)
		}
	}
	for _, args := range []string{`{}`, `{"device_id":null}`, `{"device_id":""}`} {
		if _, _, _, err := byName["get_device"].request(json.RawMessage(args)); err == nil {
			t.Errorf("%s: no error", args)
		}
	}
	// list_alerts filters by "device": a guessed "device_id" must not list every device's alerts.
	if _, _, _, err := byName["list_alerts"].request(json.RawMessage(`{"device_id":"d"}`)); err == nil {
		t.Error("unknown argument: no error")
	}
	for _, tl := range tools { // every schema fragment must parse, or every call to it fails
		if _, _, _, err := tl.request(nil); err != nil && strings.Contains(err.Error(), "bad schema") {
			t.Error(err)
		}
	}
}
