package mcp

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/machiot/machiot/server/internal/config"
	"github.com/machiot/machiot/server/internal/httpserver"
	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/users"
)

// headerRT adds an Authorization header to every request.
type headerRT struct{ authz string }

func (h headerRT) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", h.authz)
	return http.DefaultTransport.RoundTrip(r)
}

// serve mounts /mcp as the module does and returns its URL.
func (f *fixture) serve(t *testing.T) string {
	r := chi.NewRouter()
	r.Use(httpserver.WithClientIP)
	r.Method(http.MethodPost, "/mcp", Handler(f.deps, "test"))
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	return srv.URL + "/mcp"
}

func connect(t *testing.T, url, authz string) *sdk.ClientSession {
	t.Helper()
	c := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "1"}, nil)
	cs, err := c.Connect(ctx, &sdk.StreamableClientTransport{
		Endpoint: url, HTTPClient: &http.Client{Transport: headerRT{authz}}, DisableStandaloneSSE: true, MaxRetries: -1,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

func text(r *sdk.CallToolResult) string { return r.Content[0].(*sdk.TextContent).Text }

func TestListToolsAndInstructions(t *testing.T) {
	f := newFixture(t)
	cs := connect(t, f.serve(t), f.token(t, "viewer", "devices:read"))
	if !strings.Contains(cs.InitializeResult().Instructions, "online") {
		t.Error("instructions missing")
	}
	res, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Tools) != len(tools)+1 { // + loop_guide
		t.Fatalf("%d tools", len(res.Tools))
	}
}

func TestCallListDevices(t *testing.T) {
	f := newFixture(t)
	f.device(t, "kitchen")
	cs := connect(t, f.serve(t), f.token(t, "viewer", "devices:read"))
	r, err := cs.CallTool(ctx, &sdk.CallToolParams{Name: "list_devices"})
	if err != nil {
		t.Fatal(err)
	}
	if r.IsError || !strings.Contains(text(r), "kitchen") {
		t.Fatalf("%v %s", r.IsError, text(r))
	}
}

// Tool calls count against the API rate limit; /mcp itself does not.
func TestToolCallsCountAgainstAPILimit(t *testing.T) {
	f := newFixture(t)
	f.deps.Users.APILimit = httpserver.NewLimiter(1, 1)
	cs := connect(t, f.serve(t), f.token(t, "viewer", "devices:read"))
	for i, wantErr := range []bool{false, true} {
		r, err := cs.CallTool(ctx, &sdk.CallToolParams{Name: "list_devices"})
		if err != nil {
			t.Fatal(err)
		}
		if r.IsError != wantErr || (wantErr && !strings.Contains(text(r), "429")) {
			t.Fatalf("call %d: %v %s", i, r.IsError, text(r))
		}
	}
	if _, err := cs.ListTools(ctx, nil); err != nil {
		t.Fatalf("tools/list after the limit: %v", err)
	}
}

func TestScopeDenialIsToolError(t *testing.T) {
	f := newFixture(t)
	id := f.device(t, "kitchen")
	cs := connect(t, f.serve(t), f.token(t, "operator", "devices:read"))
	r, err := cs.CallTool(ctx, &sdk.CallToolParams{Name: "send_command",
		Arguments: map[string]any{"device_id": id, "name": "ping"}})
	if err != nil {
		t.Fatal(err)
	}
	if !r.IsError || !strings.Contains(text(r), "insufficient_scope") {
		t.Fatalf("%v %s", r.IsError, text(r))
	}
}

func TestSendCommandWaitsForAck(t *testing.T) {
	f := newFixture(t)
	id := f.device(t, "kitchen")
	cs := connect(t, f.serve(t), f.token(t, "operator", "devices:read", "commands:write"))
	go func() { // play the device: ack the first command that appears
		for range 100 {
			time.Sleep(20 * time.Millisecond)
			list, _ := f.deps.Commands.List(ctx, f.org, id)
			if len(list) > 0 {
				f.deps.Commands.Ack(ctx, f.org, id, msg.Ack{Ref: list[0].ID, S: msg.StatusOK})
				return
			}
		}
	}()
	r, err := cs.CallTool(ctx, &sdk.CallToolParams{Name: "send_command",
		Arguments: map[string]any{"device_id": id, "name": "ping"}})
	if err != nil {
		t.Fatal(err)
	}
	var c struct{ Status string }
	_ = json.Unmarshal([]byte(text(r)), &c)
	if r.IsError || c.Status != "ok" {
		t.Fatalf("%v %s", r.IsError, text(r))
	}
}

func TestSendCommandTimesOutPending(t *testing.T) {
	f := newFixture(t)
	id := f.device(t, "kitchen")
	authz := f.token(t, "operator", "devices:read", "commands:write")
	srv, s := newServer(f.deps, "test")
	s.wait = 50 * time.Millisecond
	h := httptest.NewServer(httpserver.WithClientIP(f.deps.Users.TokenOnly("viewer", "devices:read",
		sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return srv }, &sdk.StreamableHTTPOptions{Stateless: true}))))
	t.Cleanup(h.Close)
	cs := connect(t, h.URL, authz)
	r, err := cs.CallTool(ctx, &sdk.CallToolParams{Name: "send_command",
		Arguments: map[string]any{"device_id": id, "name": "ping"}})
	if err != nil {
		t.Fatal(err)
	}
	var c struct{ Status string }
	if r.IsError || len(r.Content) != 2 || json.Unmarshal([]byte(text(r)), &c) != nil || c.Status != "pending" {
		t.Fatalf("%v %d %s", r.IsError, len(r.Content), text(r))
	}
	if note := r.Content[1].(*sdk.TextContent).Text; !strings.Contains(note, "get_command") {
		t.Fatalf("note: %s", note)
	}
}

func TestRoutesOffWhenDisabled(t *testing.T) {
	f := newFixture(t)
	var cfg config.Config
	if got := routes(cfg, f.deps); got != nil {
		t.Fatalf("disabled: %v", got)
	}
	cfg.MCP.Enabled = true
	if got := routes(cfg, f.deps); len(got) != 1 || got[0].Pattern != "/mcp" {
		t.Fatalf("enabled: %v", got)
	}
}

func TestRefusesCookieAndCrossOrigin(t *testing.T) {
	f := newFixture(t)
	url := f.serve(t)
	init := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"x","version":"1"}}}`
	post := func(h map[string]string) int {
		req, _ := http.NewRequest("POST", url, strings.NewReader(init))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		for k, v := range h {
			req.Header.Set(k, v)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	tok := f.token(t, "viewer", "devices:read")
	sess, _, err := f.deps.Users.Login(ctx, fmt.Sprintf("u%d@example.com", f.n), testPW, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := post(map[string]string{"Cookie": users.CookieName + "=" + sess}); got != http.StatusUnauthorized {
		t.Errorf("cookie: %d", got)
	}
	if got := post(map[string]string{"Authorization": tok, "Origin": "https://evil.example", "Sec-Fetch-Site": "cross-site"}); got != http.StatusForbidden {
		t.Errorf("cross-origin: %d", got)
	}
	if got := post(map[string]string{"Authorization": tok}); got != http.StatusOK {
		t.Errorf("token: %d", got)
	}
}
