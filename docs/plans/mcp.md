# MCP server Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Serve a Model Context Protocol endpoint at `/mcp` on machiotd so that any MCP client (Claude, Codex, OpenAI, Grok, Gemini, Cursor) can drive Machiot with an existing API token. Ship a portable `machiot` agent skill that teaches a model to use it well.

**Architecture:** A new fx module `server/internal/mcp` mounts `POST /mcp` (MCP Streamable HTTP, stateless) behind a new `users.TokenOnly` guard and Go's `http.CrossOriginProtection`. Each MCP tool is a row in a table (`name, method, path, schema`). Its handler turns the arguments into an internal HTTP request and serves it in-process through a chi router built from `api.Routes(deps)`. Roles, scopes, the rate limit, audit and validation therefore stay exactly as they are for REST, and results keep the REST JSON shapes. Three tools have handlers of their own: `send_command` waits up to 10 s for the ack on the live hub, `loop_guide` returns the loop format embedded from `docs/loop.md`, and `check_loop` is the loop dry run.

**Tech Stack:** Go 1.26, chi v5, uber fx, `github.com/modelcontextprotocol/go-sdk` v1.9.0 (MIT), testcontainers Postgres (`storetest.New`). Docs are Markdown. The skill uses the open Agent Skills format, packaged as a Claude Code plugin.

**Spec:** the [Decisions](#decisions) section below. It records the 21 settled grilling answers, so there is no separate spec file.

## Global Constraints

- Go `1.26.0` (`go.mod`). go-sdk needs ≥ 1.25.
- Dependency: `github.com/modelcontextprotocol/go-sdk v1.9.0`, and no other new module.
- The package is `server/internal/mcp`. Import the SDK as `sdk "github.com/modelcontextprotocol/go-sdk/mcp"` to avoid the name clash.
- Licence: core AGPL-3.0-only. Every commit is signed off (`git commit -s`, DCO) and ends with `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.
- No edition conditionals in core (`docs/editions.md` rule 1).
- Never mock the database: tests use `storetest.New(t)`.
- Vendor-neutral: no tool name, tool description or server instruction mentions Claude or any other vendor.
- Tool names are `snake_case` verbs: `list_devices`, `send_command`.
- Auth is `Authorization: Bearer iot_...` API tokens only. `/mcp` refuses cookies and cross-origin browser requests.
- Leave out (Q10, Q11): users, tokens, 2FA, `POST /firmware`, `device-setup`, `wifi-networks`, `firmware-images/{board}`, `desktop/status`, `GET /live`.
- Docs style: short sentences, tables for keys, matching `docs/server/*.md`.

---

## Decisions

| # | Decision |
|---|---|
| Q1 | Expose everything the API does for devices, including loop create and edit |
| Q2 | Streamable HTTP at `/mcp` on machiotd only. No stdio mode (roadmap) |
| Q3 | Existing API bearer tokens. No OAuth (roadmap), no cookies |
| Q4 | Safety comes from token scopes plus tool annotations: `readOnlyHint` on reads, `destructiveHint` on anything that changes state. No server-side confirmation step |
| Q5 | On by default. `mcp.enabled: false` turns it off (`config.Toggle`) |
| Q6 | Open core (AGPL), an fx module |
| Q7 | Tools only. No resources, prompts or subscriptions |
| Q8 | Same rate limit and audit trail as REST. Each tool call costs one API request. `/mcp` itself is not counted |
| Q9 | `send_command` waits up to 10 s for the ack, then returns the command (`pending` if no ack yet). `get_command` checks it later |
| Q10 | No user, token or 2FA management. Those stay browser-session only |
| Q11 | Leave out firmware upload, device-setup, wifi-networks, firmware-images and desktop/status. Include devices (with delete and provisioning tokens), pins, commands, telemetry, loops (all), deploys, I²C, alerts, the firmware list and get, and rollouts |
| Q12 | Tools dispatch in-process to `api.Routes(deps)`. Results are the REST JSON. One table row per tool |
| Q13 | Official go-sdk, stateless mode |
| Q14 | A hand-written table with descriptions written for a model, plus a test that every row hits a real route |
| Q15 | `loop_guide` (format, ops, params, examples, embedded) and `check_loop` (dry run) |
| Q16 | Docs: `docs/server/mcp.md`, ADR 0024, a README line, `### MCP` in configuration.md, roadmap entries |
| Q17 | Vendor-neutral server. Docs carry per-client snippets: Claude Code, Claude Desktop, Codex CLI, the OpenAI Responses API, the xAI API, Gemini CLI, Cursor. REST and `openapi.json` remain for clients without MCP |
| Q18 | Firm rules go in the server `Instructions`. Longer workflows go in the skill |
| Q19 | The skill is at `agents/skills/machiot/` (Agent Skills format), packaged as a Claude Code plugin with a marketplace at the repo root. It can be copied to `~/.codex/skills` |
| Q20 | One `machiot` skill with references `operating.md`, `loops.md`, `troubleshooting.md`, `telemetry.md`, ready to split later |
| Q21 | This plan, on `feat/mcp` |
| — | `send_command` subscribes to the hub before it creates the command, so an ack can't be missed |
| — | `/mcp` refuses cookie sessions (TokenOnly) and foreign Origins (`http.NewCrossOriginProtection`). The SDK's localhost DNS-rebinding protection stays on |

## Facts the tasks rely on

- `users.(*Service).Allow(min, scope, next)` (`server/internal/users/allow.go`) runs the token path, then `limitAPI`, then `Ready`. The token path stores the session (`users.FromContext`) and the audit actor in the context.
- `api.Routes(d api.Deps) []httpserver.Route` wraps every `/api/v1` route in `Allow`. An internal request through it is therefore authenticated, scope-checked, rate-limited and audited exactly once.
- go-sdk stateless mode connects each POST with `req.Context()` (`mcp/streamable.go:735`, "to allow middleware to add context values"). Tool handlers therefore see what `TokenOnly` and `WithClientIP` put in the context. `req.Extra.Header` carries the HTTP headers.
- `live.Hub.Subscribe(orgID) (<-chan live.Event, func())`. A command ack publishes `live.Event{Type: live.TypeCommand, Data: live.CommandStatus{ID, Status, Reason}}` (`commands/commands.go:270`). The hub closes a slow subscriber's channel.
- `commands.(*Service).Ack(ctx, orgID, deviceID, msg.Ack{Ref: id, S: msg.StatusOK})` acks a command. Tests use it in place of a device.
- The root package `github.com/machiot/machiot` (`sources.go`) already embeds repo files for the server. `docs/loop.md` is embedded the same way.
- chi `(*Mux).Match(rctx, method, path) bool` reports whether a route exists.

## File structure

| Path | Change | Responsibility |
|---|---|---|
| `server/internal/config/config.go` | modify | `MCP Toggle` field and the `mcp.enabled` default |
| `server/internal/config/config_test.go` | modify | default check |
| `server/internal/users/allow.go` | modify | extract `bearer`, add `TokenOnly` |
| `server/internal/users/allow_test.go` | modify | TokenOnly tests |
| `sources.go` | modify | embed `docs/loop.md` as `LoopDoc` |
| `server/internal/mcp/dispatch.go` | create | internal request → `CallToolResult` |
| `server/internal/mcp/tools.go` | create | the tool table and argument → request mapping |
| `server/internal/mcp/command.go` | create | `send_command` with the ack wait |
| `server/internal/mcp/guide.go` | create | `loop_guide` text |
| `server/internal/mcp/server.go` | create | instructions, `NewServer`, `Handler`, `Module` |
| `server/internal/mcp/*_test.go` | create | unit and integration tests |
| `server/internal/app/app.go` | modify | add `mcp.Module` |
| `go.mod`, `go.sum` | modify | go-sdk |
| `docs/server/mcp.md` | create | user docs and client snippets |
| `docs/adr/0024-mcp-server.md`, `docs/adr/README.md` | create, modify | decision record |
| `docs/server/configuration.md`, `deploy/machiot.example.yaml`, `README.md`, `docs/roadmap.md`, `docs/server/api.md` | modify | docs |
| `agents/.claude-plugin/plugin.json`, `agents/.mcp.json` | create | Claude Code plugin |
| `.claude-plugin/marketplace.json` | create | `/plugin marketplace add machiot/machiot` |
| `agents/skills/machiot/SKILL.md`, `agents/skills/machiot/references/*.md` | create | the skill |

---

### Task 1: `mcp.enabled` config key

**Files:**
- Modify: `server/internal/config/config.go:23-39` (Config), `:180-222` (defaults)
- Test: `server/internal/config/config_test.go` (`TestDefaults` checks table)

**Interfaces:**
- Produces: `config.Config.MCP config.Toggle` (`cfg.MCP.Enabled`, default `true`, env `MACHIOT_MCP_ENABLED`).

- [ ] **Step 1: Write the failing test.** In `TestDefaults`, add a row to `checks` after the `transport.httppoll.enabled` row:

```go
		{"mcp.enabled", c.MCP.Enabled, true},
```

- [ ] **Step 2: Run it and check that it fails**

Run: `cd server && go test ./internal/config/ -run TestDefaults`
Expected: FAIL to compile with `c.MCP undefined`.

- [ ] **Step 3: Implement.** In `Config`, after `FWBuild`:

```go
	MCP       Toggle    `mapstructure:"mcp"`
```

In `defaults`, after `"fwbuild.token_file": "",`:

```go
	"mcp.enabled":                    true,
```

- [ ] **Step 4: Run it and check that it passes**

Run: `cd server && go test ./internal/config/`
Expected: PASS.

- [ ] **Step 5: Document.** In `docs/server/configuration.md`, add this section before `### Observability`:

```markdown
### MCP

| Key | Default | Description |
|---|---|---|
| `mcp.enabled` | `true` | Serves the MCP endpoint `POST /mcp` for AI agents ([MCP](mcp.md)). It takes API tokens only, with the same roles, scopes and rate limit as the REST API |
```

In `deploy/machiot.example.yaml`, append:

```yaml
# MCP endpoint for AI agents (docs/server/mcp.md). On by default.
# mcp:
#   enabled: true
```

- [ ] **Step 6: Commit**

```bash
git add server/internal/config docs/server/configuration.md deploy/machiot.example.yaml
git commit -s -m "feat(config): add mcp.enabled" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

---

### Task 2: `users.TokenOnly`

`/mcp` needs the token path of `Allow` without the cookie fallback and without `limitAPI`, because each tool call is rate-limited when it goes through `api.Routes`.

**Files:**
- Modify: `server/internal/users/allow.go`
- Test: `server/internal/users/allow_test.go`

**Interfaces:**
- Produces: `func (s *Service) TokenOnly(min Role, scope Scope, next http.Handler) http.Handler`. A missing or non-Bearer Authorization header gives 401 `unauthenticated`. Bad, expired or revoked tokens, scope and role are handled as in `Allow`. Requests are never counted against `APILimit`. On success `users.FromContext(r.Context())` returns the token session.

- [ ] **Step 1: Write the failing tests.** Append to `allow_test.go`. Reuse the file's existing helpers. Read how the tests near `tokenServer` create a user and a token (`newService`/`addUser`/`CreateToken` style), and use the same calls for `tok`:

```go
func TestTokenOnly(t *testing.T) {
	s, tok := tokenOnlyFixture(t) // tok: a viewer's token with devices:read
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if sess, _ := FromContext(r.Context()); sess.TokenID == "" {
			t.Error("no token session in context")
		}
		w.WriteHeader(http.StatusNoContent)
	})
	r := chi.NewRouter()
	r.Use(httpserver.WithClientIP)
	r.Method("POST", "/mcp", s.TokenOnly(Viewer, ScopeDevicesRead, ok))
	r.Method("POST", "/write", s.TokenOnly(Viewer, ScopeCommandsWrite, ok))
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)

	cases := []struct {
		name, path, authz string
		want              int
	}{
		{"token", "/mcp", "Bearer " + tok, http.StatusNoContent},
		{"no header", "/mcp", "", http.StatusUnauthorized},
		{"not bearer", "/mcp", "Basic abc", http.StatusUnauthorized},
		{"unknown token", "/mcp", "Bearer iot_nope", http.StatusUnauthorized},
		{"missing scope", "/write", "Bearer " + tok, http.StatusForbidden},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			req, _ := http.NewRequest("POST", srv.URL+c.path, nil)
			if c.authz != "" {
				req.Header.Set("Authorization", c.authz)
			}
			res, err := srv.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			res.Body.Close()
			if res.StatusCode != c.want {
				t.Fatalf("status %d, want %d", res.StatusCode, c.want)
			}
		})
	}
}

func TestTokenOnlySkipsAPILimit(t *testing.T) {
	s, tok := tokenOnlyFixture(t)
	s.APILimit = httpserver.NewLimiter(1, 1) // one request, then 429 under Allow
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	r := chi.NewRouter()
	r.Use(httpserver.WithClientIP)
	r.Method("POST", "/mcp", s.TokenOnly(Viewer, ScopeDevicesRead, ok))
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	for i := range 3 {
		got := bearerCall(t, srv, "POST", "/mcp", "Bearer "+tok)
		if got.status != http.StatusNoContent {
			t.Fatalf("call %d: status %d", i, got.status)
		}
	}
}
```

Write `tokenOnlyFixture(t) (*Service, string)` at the bottom of the test file from the same calls the existing token tests use: a fresh `storetest.New(t)` service, a `Viewer` user, and `CreateToken(ctx, sess, "t", []Scope{ScopeDevicesRead}, time.Hour)`. It returns the secret without the `Bearer ` prefix.

- [ ] **Step 2: Run them and check that they fail**

Run: `cd server && go test ./internal/users/ -run TokenOnly`
Expected: FAIL to compile with `s.TokenOnly undefined`.

- [ ] **Step 3: Implement.** In `allow.go`, move the token path out of `Allow` into `bearer`, and use it from both:

```go
// Allow serves next to a cookie session or an API token whose user has at
// least role min; a token also needs scope. A request with an Authorization
// header takes the token path, which has no CSRF check: browsers never add
// that header by themselves. Any other request goes through Require.
// Sessions that still have to set up 2FA get 403 totp_setup_required.
func (s *Service) Allow(min Role, scope Scope, next http.Handler) http.Handler {
	next = Ready(s.limitAPI(next))
	cookie := s.Require(min, next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			cookie.ServeHTTP(w, r)
			return
		}
		if r, ok := s.bearer(w, r, min, scope); ok {
			next.ServeHTTP(w, r)
		}
	})
}

// TokenOnly serves next to an API token only, as Allow's token path, and
// does not count requests against APILimit: it guards /mcp, whose tool
// calls are counted when they reach the API routes.
func (s *Service) TokenOnly(min Role, scope Scope, next http.Handler) http.Handler {
	next = Ready(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			httpserver.WriteError(w, http.StatusUnauthorized, "unauthenticated", "use Authorization: Bearer <token>")
			return
		}
		if r, ok := s.bearer(w, r, min, scope); ok {
			next.ServeHTTP(w, r)
		}
	})
}

// bearer authenticates the request's Bearer token. It returns the request
// with the session and audit actor in its context, or writes the error
// reply and returns false.
func (s *Service) bearer(w http.ResponseWriter, r *http.Request, min Role, scope Scope) (*http.Request, bool) {
	raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		httpserver.WriteError(w, http.StatusUnauthorized, "unauthenticated", "use Authorization: Bearer <token>")
		return nil, false
	}
	ip := httpserver.ClientIP(r.Context())
	// ponytail: Empty, the lookup and Take are not atomic, so a burst can
	// overshoot the limit by a few; harmless with 256-bit tokens.
	if s.TokenFails != nil && s.TokenFails.Empty(ip, time.Now()) {
		s.TokenFails.Refuse(w)
		return nil, false
	}
	sess, err := s.LookupToken(r.Context(), raw)
	if errors.Is(err, ErrNoSession) {
		if s.TokenFails != nil {
			s.TokenFails.Take(ip, time.Now())
		}
		httpserver.WriteError(w, http.StatusUnauthorized, "unauthenticated", "token expired, revoked or unknown")
		return nil, false
	}
	if err != nil {
		httpserver.WriteError(w, http.StatusInternalServerError, "internal", "internal error")
		return nil, false
	}
	if !sess.HasScope(scope) {
		httpserver.WriteError(w, http.StatusForbidden, "insufficient_scope", "token lacks scope "+string(scope))
		return nil, false
	}
	if !sess.User.Role.AtLeast(min) {
		httpserver.WriteError(w, http.StatusForbidden, "forbidden", "needs role "+string(min)+" or higher")
		return nil, false
	}
	ctx := audit.WithActor(context.WithValue(r.Context(), ctxKey{}, sess), sess.User.ID)
	return r.WithContext(ctx), true
}
```

Note: the old `Allow` wrapped the cookie path as `Require(min, Ready(limitAPI(next)))` and the token path as `Ready(limitAPI(next))`. The new `next = Ready(s.limitAPI(next))` is the same chain for both, so nothing changes in behaviour.

- [ ] **Step 4: Run the whole users and api suites.** Allow changed, so every route test counts:

Run: `cd server && go test ./internal/users/ ./internal/api/`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add server/internal/users
git commit -s -m "feat(users): add TokenOnly, the token path of Allow without the API limit" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

---

### Task 3: go-sdk and the in-process dispatcher

**Files:**
- Modify: `go.mod`, `go.sum`
- Create: `server/internal/mcp/dispatch.go`
- Test: `server/internal/mcp/dispatch_test.go`

**Interfaces:**
- Produces:
  - `type dispatcher struct{ h http.Handler }`
  - `func newDispatcher(d api.Deps) dispatcher`: a chi router with every `api.Routes(d)` route.
  - `func (x dispatcher) do(ctx context.Context, authz, method, target string, body []byte) (int, []byte)`
  - `func result(status int, body []byte) *sdk.CallToolResult`: 2xx gives the JSON body as text (204 gives `{"ok":true}`). Anything else gives `IsError: true` with the text `HTTP <status>: <body>`.

- [ ] **Step 1: Add the module**

Run: `go get github.com/modelcontextprotocol/go-sdk@v1.9.0`
Expected: `go.mod` gains the require line. If the local Go is older than 1.25, set `GOTOOLCHAIN=go1.26.11` first.

- [ ] **Step 2: Write the failing test** `server/internal/mcp/dispatch_test.go`:

```go
package mcp

import (
	"net/http"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestResult(t *testing.T) {
	cases := []struct {
		status  int
		body    string
		isError bool
		text    string
	}{
		{200, `{"devices":[]}`, false, `{"devices":[]}`},
		{204, ``, false, `{"ok":true}`},
		{403, `{"error":{"code":"insufficient_scope"}}`, true, `HTTP 403: {"error":{"code":"insufficient_scope"}}`},
	}
	for _, c := range cases {
		r := result(c.status, []byte(c.body))
		if r.IsError != c.isError {
			t.Errorf("%d: IsError %v", c.status, r.IsError)
		}
		if got := r.Content[0].(*sdk.TextContent).Text; got != c.text {
			t.Errorf("%d: text %q, want %q", c.status, got, c.text)
		}
	}
}

func TestDispatchListDevices(t *testing.T) {
	f := newFixture(t)
	tok := f.token(t, "viewer", "devices:read")
	f.device(t, "kitchen")
	status, body := f.x.do(ctx, tok, http.MethodGet, "/api/v1/devices", nil)
	if status != 200 || !strings.Contains(string(body), `"kitchen"`) {
		t.Fatalf("%d %s", status, body)
	}
	status, _ = f.x.do(ctx, "", http.MethodGet, "/api/v1/devices", nil)
	if status != 401 {
		t.Fatalf("no token: %d", status)
	}
}
```

Create `server/internal/mcp/fixture_test.go`. It is a trimmed copy of `api/helpers_test.go` (`testAPI`, `token`, `device`): the test helpers there are package-private and can't be imported.

```go
package mcp

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/machiot/machiot/server/internal/api"
	"github.com/machiot/machiot/server/internal/commands"
	"github.com/machiot/machiot/server/internal/config"
	"github.com/machiot/machiot/server/internal/devices"
	"github.com/machiot/machiot/server/internal/httpserver"
	"github.com/machiot/machiot/server/internal/live"
	"github.com/machiot/machiot/server/internal/loops"
	"github.com/machiot/machiot/server/internal/orgs"
	"github.com/machiot/machiot/server/internal/pins"
	"github.com/machiot/machiot/server/internal/store/storetest"
	"github.com/machiot/machiot/server/internal/users"
)

var ctx = context.Background()

type fixture struct {
	org  string
	deps api.Deps
	x    dispatcher
	n    int
}

// newFixture returns the API services on a fresh database. Services the MCP
// tests never reach (telemetry, OTA, alerts, deploys) stay nil.
func newFixture(t *testing.T) *fixture {
	t.Helper()
	pool := storetest.New(t)
	org, err := orgs.EnsureDefault(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	d := api.Deps{
		Users:    users.NewService(pool, time.Hour),
		Devices:  devices.NewService(pool, 15*time.Minute),
		Pins:     pins.NewService(pool),
		Commands: commands.NewService(pool, config.Commands{DefaultTTL: 30 * time.Second, MaxTTL: 24 * time.Hour}),
		Hub:      live.NewHub(),
		Draining: make(httpserver.Draining),
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	d.Commands.Live = d.Hub
	d.Loops = loops.NewService(pool, d.Commands)
	return &fixture{org: org.ID, deps: d, x: newDispatcher(d)}
}

// token adds a user with role and returns "Bearer <secret>" for a token with scopes.
func (f *fixture) token(t *testing.T, role string, scopes ...string) string {
	t.Helper()
	f.n++
	email := "u" + string(rune('a'+f.n)) + "@example.com"
	const pw = "correct horse battery staple"
	if _, err := f.deps.Users.Add(ctx, f.org, email, pw, users.Role(role)); err != nil {
		t.Fatal(err)
	}
	_, sess, err := f.deps.Users.Login(ctx, email, pw, "")
	if err != nil {
		t.Fatal(err)
	}
	sc := make([]users.Scope, len(scopes))
	for i, s := range scopes {
		sc[i] = users.Scope(s)
	}
	_, secret, err := f.deps.Users.CreateToken(ctx, sess, "test", sc, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return "Bearer " + secret
}

// device provisions a device and returns its ID.
func (f *fixture) device(t *testing.T, name string) string {
	t.Helper()
	tok, err := f.deps.Devices.CreateToken(ctx, f.org, "esp32-devkit", name)
	if err != nil {
		t.Fatal(err)
	}
	p, err := f.deps.Devices.Provision(ctx, tok.Value, "esp32-devkit", "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	return p.DeviceID
}
```

If `api.Routes` dereferences a nil service while building the routes (not while serving them), add that service to the fixture just as `api/helpers_test.go` builds it.

- [ ] **Step 3: Run it and check that it fails**

Run: `cd server && go test ./internal/mcp/`
Expected: FAIL to compile with `undefined: result`, `newDispatcher`.

- [ ] **Step 4: Implement** `server/internal/mcp/dispatch.go`:

```go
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
```

`httptest.NewRecorder` is stdlib and is the simplest in-process `ResponseWriter`. No route under `api.Routes` hijacks the connection except `GET /live`, which no tool calls.

- [ ] **Step 5: Run it and check that it passes**

Run: `cd server && go test ./internal/mcp/`
Expected: PASS (Docker must be running for testcontainers).

- [ ] **Step 6: Commit**

```bash
git add go.mod go.sum server/internal/mcp
git commit -s -m "feat(mcp): dispatch tool calls in process to the API routes" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

---

### Task 4: The tool table

**Files:**
- Create: `server/internal/mcp/tools.go`
- Test: `server/internal/mcp/tools_test.go`

**Interfaces:**
- Consumes: `dispatcher.do`, `result` (Task 3).
- Produces:
  - `type tool struct{ name, method, path, desc string; write bool; props string; required []string }`
  - `var tools []tool`: every REST-backed tool, `send_command` included (Task 5 gives it a custom handler by name).
  - `func (t tool) sdkTool() *sdk.Tool`
  - `func (t tool) request(raw json.RawMessage) (method, target string, body []byte, err error)`

Mapping rules, applied in this order:
1. `{name}` in `path` is replaced by `url.PathEscape` of the argument `name` (required). Escaping stops an argument from reaching another route.
2. A static `?query` in `path` is kept (`check_loop`'s `dry_run=1`).
3. For GET and DELETE, the remaining arguments become query parameters. An array gives repeated keys (telemetry `key`).
4. For POST, PUT and PATCH, the remaining arguments are the JSON body (`{}` when there are none).
5. Numbers are decoded with `UseNumber`, so they pass through exactly.

- [ ] **Step 1: Write the failing tests** `server/internal/mcp/tools_test.go`:

```go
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
		for _, m := range paramRE.FindAllStringSubmatch(tl.path, -1) {
			if _, ok := s.Properties[m[1]]; !ok {
				t.Errorf("%s: path param %s has no property", tl.name, m[1])
			}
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
		{"get_telemetry", `{"device_id":"d","key":["a","b"],"step":"1m"}`, "GET", "/api/v1/devices/d/telemetry?key=a&key=b&step=1m", ""},
		{"check_loop", `{"device_id":"d","nodes":[],"wires":[]}`, "PUT", "/api/v1/devices/d/loop?dry_run=1", `{"nodes":[],"wires":[]}`},
		{"set_loop_param", `{"device_id":"d","name":"limit","value":12}`, "PUT", "/api/v1/devices/d/loop/params/limit", `{"value":12}`},
		{"run_loop", `{"device_id":"d"}`, "POST", "/api/v1/devices/d/loop/run", `{}`},
		{"detach_i2c_device", `{"device_id":"d","addr":60}`, "DELETE", "/api/v1/devices/d/i2c/devices/60", ""},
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
	if _, _, _, err := byName["get_device"].request(json.RawMessage(`{}`)); err == nil {
		t.Error("missing device_id: no error")
	}
}
```

- [ ] **Step 2: Run them and check that they fail**

Run: `cd server && go test ./internal/mcp/ -run 'Tools|Request'`
Expected: FAIL to compile with `undefined: tools`.

- [ ] **Step 3: Implement** `server/internal/mcp/tools.go`. Write the descriptions for a model: say what the tool does, when to use it, and what comes back.

```go
package mcp

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// tool is one MCP tool backed by one REST route.
type tool struct {
	name, method, path, desc string
	write                    bool     // changes state: destructiveHint, else readOnlyHint
	props                    string   // JSON Schema properties, without braces
	required                 []string // path params first
}

var paramRE = regexp.MustCompile(`\{(\w+)\}`)

// Shared property snippets.
const (
	pDevice  = `"device_id": {"type": "string", "description": "Device ID from list_devices"}`
	pAddr    = `"addr": {"type": "integer", "minimum": 8, "maximum": 119, "description": "7-bit I2C address in decimal, e.g. 60 for 0x3C"}`
	pGraph   = `"nodes": {"type": "array", "items": {"type": "object"}, "description": "Graph nodes {id, type, params, label, x, y}; see loop_guide"}, "wires": {"type": "array", "items": {"type": "object"}, "description": "Wires {from, to, port}; see loop_guide"}`
	pRollout = `"rollout_id": {"type": "string"}`
)

var tools = []tool{
	// Devices
	{name: "list_devices", method: "GET", path: "/api/v1/devices",
		desc: "List every device of the organisation, oldest first, revoked included. Each has id, name, board, fw_version, status (active or revoked), online, last_seen and caps (features such as gpio, i2c, loop, ota). Start here to find a device_id."},
	{name: "get_device", method: "GET", path: "/api/v1/devices/{device_id}", props: pDevice, required: []string{"device_id"},
		desc: "Get one device. Check online is true before sending it commands: commands to an offline device wait and expire."},
	{name: "create_provisioning_token", method: "POST", path: "/api/v1/provisioning-tokens", write: true,
		props:    `"board": {"type": "string", "description": "Board profile, e.g. esp32-devkit or esp8266-nodemcu"}, "name": {"type": "string", "description": "Name for the new device"}`,
		required: []string{"board", "name"},
		desc:     "Create a one-time provisioning token for a new device (admin). Returns {token, expires_at}; the user enters the token in the device's setup page. Shown once."},
	{name: "delete_device", method: "DELETE", path: "/api/v1/devices/{device_id}", write: true, props: pDevice, required: []string{"device_id"},
		desc: "Revoke a device for good (admin): it is disconnected and can never connect again. Irreversible; ask the user first."},

	// Pins
	{name: "get_pins", method: "GET", path: "/api/v1/devices/{device_id}/pins", props: pDevice, required: []string{"device_id"},
		desc: "List a device's pins: pin, mode, value, fail_safe (desired), reported_mode, reported_value (last reported by the device) and pending (true while they differ). I2C bus pins show reserved."},

	// Commands
	{name: "send_command", method: "POST", path: "/api/v1/devices/{device_id}/commands", write: true,
		props: pDevice + `, "name": {"type": "string", "description": "pin.read, pin.write, pin.mode, pwm.set, config.set, reboot, ping, i2c.scan or i2c.xfer"}, ` +
			`"args": {"type": "object", "description": "pin.read {p}; pin.write {p, v: 0|1} (pin must be in output mode); pin.mode {p, m: input|input_pullup|input_pulldown|output|pwm|adc, fs?: 0|1}; pwm.set {p, duty: 0-1000, freq?}; config.set {k, v}; i2c.xfer {a, ops: [{w: hex}|{r: n}]}; others none"}, ` +
			`"ttl_seconds": {"type": "integer", "minimum": 0, "description": "Expiry; default from the server (30 s)"}`,
		required: []string{"device_id", "name"},
		desc:     "Send a command to a device and wait up to 10 s for its ack. Returns the command: status ok, rejected (with reason), error, expired, or pending if the device has not answered yet (then call get_command). Switching outputs moves real hardware: ask the user first."},
	{name: "list_commands", method: "GET", path: "/api/v1/devices/{device_id}/commands", props: pDevice, required: []string{"device_id"},
		desc: "List a device's newest 50 commands, newest first, with status, reason and result."},
	{name: "get_command", method: "GET", path: "/api/v1/commands/{command_id}", props: `"command_id": {"type": "string"}`, required: []string{"command_id"},
		desc: "Get one command by id, e.g. to see whether a pending command was acked."},

	// Telemetry
	{name: "list_telemetry_keys", method: "GET", path: "/api/v1/devices/{device_id}/telemetry/keys", props: pDevice, required: []string{"device_id"},
		desc: "List the telemetry keys a device has reported, sorted. Health values are sys.<name> (sys.rssi, sys.heap, sys.uptime); loop emits are loop.<slot>."},
	{name: "get_telemetry", method: "GET", path: "/api/v1/devices/{device_id}/telemetry",
		props: pDevice + `, "key": {"type": "array", "items": {"type": "string"}, "description": "Keys from list_telemetry_keys"}, ` +
			`"from": {"type": "string", "description": "RFC 3339 start; default 1 h ago"}, "to": {"type": "string", "description": "RFC 3339 end; default now"}, ` +
			`"step": {"type": "string", "description": "Bucket size, e.g. 1m or 1h; averages per bucket"}`,
		required: []string{"device_id", "key"},
		desc:     "Read telemetry series. Returns {series: [{key, points}], truncated}. Use a step for long ranges so the reply stays small."},

	// Loops
	{name: "get_loop", method: "GET", path: "/api/v1/devices/{device_id}/loop", props: pDevice, required: []string{"device_id"},
		desc: "Get a device's stored loop: its graph, run flag, params and deploy state. 404 when it has none."},
	{name: "check_loop", method: "PUT", path: "/api/v1/devices/{device_id}/loop?dry_run=1", props: pDevice + ", " + pGraph, required: []string{"device_id", "nodes", "wires"},
		desc: "Compile a loop graph without storing it. Returns {source_id, bytes, warnings?}, or 422 compile_failed with details.errors [{node, reason, msg}]. Call loop_guide first; fix every error before save_loop."},
	{name: "save_loop", method: "PUT", path: "/api/v1/devices/{device_id}/loop", write: true, props: pDevice + ", " + pGraph, required: []string{"device_id", "nodes", "wires"},
		desc: "Compile and store a device's loop. The device gets nothing until deploy_device. Run check_loop first and ask the user before saving over an existing loop."},
	{name: "run_loop", method: "POST", path: "/api/v1/devices/{device_id}/loop/run", write: true, props: pDevice, required: []string{"device_id"},
		desc: "Start the loop built into the device's image (sends loop.run). Its outputs start driving hardware: ask the user first."},
	{name: "stop_loop", method: "POST", path: "/api/v1/devices/{device_id}/loop/stop", write: true, props: pDevice, required: []string{"device_id"},
		desc: "Stop the device's loop and put its outputs at their fail-safe values (sends loop.stop)."},
	{name: "set_loop_param", method: "PUT", path: "/api/v1/devices/{device_id}/loop/params/{name}", write: true,
		props:    pDevice + `, "name": {"type": "string", "description": "PARAM name"}, "value": {"type": "integer", "description": "Within the PARAM's min and max"}`,
		required: []string{"device_id", "name", "value"},
		desc:     "Change a loop PARAM on the device at once, with no deploy. Kept across deploys and restarts."},
	{name: "delete_loop", method: "DELETE", path: "/api/v1/devices/{device_id}/loop", write: true, props: pDevice, required: []string{"device_id"},
		desc: "Drop the device's stored loop and stop it. Ask the user first."},

	// Deploys
	{name: "deploy_device", method: "POST", path: "/api/v1/devices/{device_id}/deploys", write: true,
		props: pDevice + `, "recipe": {"type": "object", "description": "{board, transport, features: [...], log, accept_build_key}; reuse get_deploy's recipe when unsure"}, ` +
			`"loop": {"type": "boolean", "description": "Build the saved loop in"}`,
		required: []string{"device_id", "recipe"},
		desc:     "Build firmware for a device and flash it over the air. Returns 202 with the deploy; follow it with get_deploy (stages queued, building, signing, flashing, verifying, done). Reflashes real hardware: ask the user first."},
	{name: "get_deploy", method: "GET", path: "/api/v1/devices/{device_id}/deploy", props: pDevice, required: []string{"device_id"},
		desc: "Get a device's latest deploy: stage, version, error and build log. 404 when it has none."},

	// I2C
	{name: "get_i2c_bus", method: "GET", path: "/api/v1/devices/{device_id}/i2c", props: pDevice, required: []string{"device_id"},
		desc: "Get a device's I2C bus: whether it is on, its sda and scl pins, and hz."},
	{name: "set_i2c_bus", method: "PUT", path: "/api/v1/devices/{device_id}/i2c", write: true,
		props:    pDevice + `, "sda": {"type": "integer"}, "scl": {"type": "integer"}, "hz": {"type": "integer", "description": "100000 or 400000"}`,
		required: []string{"device_id", "sda", "scl"},
		desc:     "Turn a device's I2C bus on with these pins; they become reserved."},
	{name: "disable_i2c_bus", method: "DELETE", path: "/api/v1/devices/{device_id}/i2c", write: true, props: pDevice, required: []string{"device_id"},
		desc: "Turn a device's I2C bus off and free its pins."},
	{name: "list_i2c_devices", method: "GET", path: "/api/v1/devices/{device_id}/i2c/devices", props: pDevice, required: []string{"device_id"},
		desc: "List the I2C chips attached to a device, by address: addr, driver, inited, stream_ms, range."},
	{name: "attach_i2c_device", method: "POST", path: "/api/v1/devices/{device_id}/i2c/devices", write: true,
		props:    pDevice + ", " + pAddr + `, "driver": {"type": "string", "enum": ["ssd1306", "hd44780", "ads1115", "ds3231", "at24c32"]}`,
		required: []string{"device_id", "addr", "driver"},
		desc:     "Attach an I2C chip at an address with a driver. Run send_command i2c.scan first to find addresses."},
	{name: "detach_i2c_device", method: "DELETE", path: "/api/v1/devices/{device_id}/i2c/devices/{addr}", write: true, props: pDevice + ", " + pAddr, required: []string{"device_id", "addr"},
		desc: "Detach the I2C chip at an address."},
	{name: "configure_i2c_device", method: "PATCH", path: "/api/v1/devices/{device_id}/i2c/devices/{addr}", write: true,
		props:    pDevice + ", " + pAddr + `, "stream_ms": {"type": "integer", "description": "ADS1115: sample period in ms, 0 stops"}, "range": {"type": "string", "description": "ADS1115 gain range"}`,
		required: []string{"device_id", "addr"},
		desc:     "Configure an attached chip, e.g. start an ADS1115 stream into telemetry."},
	{name: "write_display_text", method: "POST", path: "/api/v1/devices/{device_id}/i2c/devices/{addr}/text", write: true,
		props:    pDevice + ", " + pAddr + `, "lines": {"type": "array", "items": {"type": "string"}, "description": "One string per display line"}`,
		required: []string{"device_id", "addr", "lines"},
		desc:     "Show text on an attached SSD1306 or HD44780 display."},

	// Alerts
	{name: "list_alerts", method: "GET", path: "/api/v1/alerts",
		props: `"device": {"type": "string", "description": "Only this device_id"}, "open": {"type": "boolean", "description": "true: unacknowledged only"}, ` +
			`"before": {"type": "string", "description": "Page: alert id to list before"}, "limit": {"type": "integer", "minimum": 1, "maximum": 100}`,
		desc: "List alerts (loop faults, offline devices, rejected loops), newest first."},
	{name: "ack_alert", method: "POST", path: "/api/v1/alerts/{alert_id}/ack", write: true, props: `"alert_id": {"type": "string"}`, required: []string{"alert_id"},
		desc: "Acknowledge an alert."},

	// Firmware and rollouts
	{name: "list_firmware", method: "GET", path: "/api/v1/firmware", props: `"board": {"type": "string", "description": "Only this board"}`,
		desc: "List uploaded firmware images, newest first: id, board, version, size."},
	{name: "get_firmware", method: "GET", path: "/api/v1/firmware/{firmware_id}", props: `"firmware_id": {"type": "string"}`, required: []string{"firmware_id"},
		desc: "Get one firmware image."},
	{name: "create_rollout", method: "POST", path: "/api/v1/rollouts", write: true,
		props:    `"firmware_id": {"type": "string"}, "devices": {"type": "array", "items": {"type": "string"}, "description": "Device ids; omit for every active device of the image's board"}`,
		required: []string{"firmware_id"},
		desc:     "Start an OTA rollout of a firmware image. Updates real devices: ask the user first, naming the devices."},
	{name: "list_rollouts", method: "GET", path: "/api/v1/rollouts",
		desc: "List rollouts, newest first, at most 100."},
	{name: "get_rollout", method: "GET", path: "/api/v1/rollouts/{rollout_id}", props: pRollout, required: []string{"rollout_id"},
		desc: "Get a rollout with its job counts per status."},
	{name: "list_rollout_jobs", method: "GET", path: "/api/v1/rollouts/{rollout_id}/jobs", props: pRollout, required: []string{"rollout_id"},
		desc: "List a rollout's jobs, one per device, with status."},
	{name: "cancel_rollout", method: "POST", path: "/api/v1/rollouts/{rollout_id}/cancel", write: true, props: pRollout, required: []string{"rollout_id"},
		desc: "Cancel a rollout's queued jobs; jobs already sent finish."},
}

func (t tool) sdkTool() *sdk.Tool {
	req, _ := json.Marshal(t.required)
	if t.required == nil {
		req = []byte("[]")
	}
	schema := fmt.Sprintf(`{"type": "object", "properties": {%s}, "required": %s, "additionalProperties": false}`, t.props, req)
	destructive := t.write
	return &sdk.Tool{
		Name: t.name, Description: t.desc, InputSchema: json.RawMessage(schema),
		Annotations: &sdk.ToolAnnotations{ReadOnlyHint: !t.write, DestructiveHint: &destructive},
	}
}

// request maps tool arguments to an API request (see the rules in the plan).
func (t tool) request(raw json.RawMessage) (method, target string, body []byte, err error) {
	args := map[string]any{}
	if len(raw) > 0 {
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		if err := dec.Decode(&args); err != nil {
			return "", "", nil, fmt.Errorf("arguments: %w", err)
		}
	}
	var missing []string
	path := paramRE.ReplaceAllStringFunc(t.path, func(m string) string {
		name := m[1 : len(m)-1]
		v, ok := args[name]
		if !ok {
			missing = append(missing, name)
			return m
		}
		delete(args, name)
		return url.PathEscape(fmt.Sprint(v))
	})
	if len(missing) > 0 {
		return "", "", nil, errors.New("missing " + strings.Join(missing, ", "))
	}
	if t.method == http.MethodGet || t.method == http.MethodDelete {
		q := url.Values{}
		for k, v := range args {
			if list, ok := v.([]any); ok {
				for _, e := range list {
					q.Add(k, fmt.Sprint(e))
				}
				continue
			}
			q.Set(k, fmt.Sprint(v))
		}
		if len(q) > 0 {
			path += "?" + q.Encode()
		}
		return t.method, path, nil, nil
	}
	body, err = json.Marshal(args)
	return t.method, path, body, err
}
```

`url.Values.Encode` sorts keys, so the `TestRequest` targets are stable. `json.Marshal` of a map sorts keys too.

- [ ] **Step 4: Run them and check that they pass**

Run: `cd server && go test ./internal/mcp/ -run 'Tools|Request|Result'`
Expected: PASS. If `TestToolsHitRoutes` fails because building `api.Routes` dereferences a nil dependency, use the fixture's `newFixture(t).deps` in place of the bare `api.Deps`.

- [ ] **Step 5: Commit**

```bash
git add server/internal/mcp
git commit -s -m "feat(mcp): tool table mapping MCP tools to API routes" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

---

### Task 5: The server, `send_command`, the handler and the module

**Files:**
- Create: `server/internal/mcp/command.go`, `server/internal/mcp/server.go`
- Modify: `server/internal/app/app.go` (add `mcp.Module` after `api.Module`)
- Test: `server/internal/mcp/server_test.go`

**Interfaces:**
- Consumes: `tools`, `tool.request`, `tool.sdkTool` (Task 4); `dispatcher`, `result` (Task 3); `users.TokenOnly` (Task 2); `cfg.MCP.Enabled` (Task 1).
- Produces:
  - `type server struct{ x dispatcher; hub *live.Hub; wait time.Duration }`
  - `func newServer(d api.Deps, version string) (*sdk.Server, *server)`
  - `func Handler(d api.Deps, version string) http.Handler`: `/mcp` with TokenOnly and cross-origin protection.
  - `var Module fx.Option`
  - `const instructions string`
  - `server.loopGuide` is registered here and filled in by Task 6. Until then `loopGuideText` returns `"see docs/loop.md"`.

- [ ] **Step 1: Write the failing integration tests** `server/internal/mcp/server_test.go`. They use the SDK client over a real `httptest` server, so they test the exact wire path a client uses:

```go
package mcp

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/machiot/machiot/server/internal/httpserver"
	"github.com/machiot/machiot/server/internal/msg"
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
	if r.IsError || !strings.Contains(text(r), `"pending"`) || !strings.Contains(text(r), "get_command") {
		t.Fatalf("%v %s", r.IsError, text(r))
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
	if got := post(map[string]string{"Cookie": "machiot_session=x"}); got != http.StatusUnauthorized {
		t.Errorf("cookie: %d", got)
	}
	tok := f.token(t, "viewer", "devices:read")
	if got := post(map[string]string{"Authorization": tok, "Origin": "https://evil.example", "Sec-Fetch-Site": "cross-site"}); got != http.StatusForbidden {
		t.Errorf("cross-origin: %d", got)
	}
	if got := post(map[string]string{"Authorization": tok}); got != http.StatusOK {
		t.Errorf("token: %d", got)
	}
}
```

The role and scope literals in `TestSendCommandTimesOutPending` (`"viewer"`, `"devices:read"`) are untyped string constants, so they convert to `users.Role` and `users.Scope`.

- [ ] **Step 2: Run them and check that they fail**

Run: `cd server && go test ./internal/mcp/ -run 'ListTools|Call|Scope|SendCommand|Refuses'`
Expected: FAIL to compile with `undefined: Handler`, `newServer`.

- [ ] **Step 3: Implement** `server/internal/mcp/server.go`:

```go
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
2. These tools move real hardware or change a fleet. Ask the user before calling them, saying what will happen: send_command with pin.write, pin.mode, pwm.set, config.set, reboot or i2c.xfer; save_loop, run_loop, delete_loop, set_loop_param; deploy_device; create_rollout; delete_device.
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
			b, _ := json.Marshal(map[string]any{"error": map[string]string{"code": "invalid_arguments", "message": err.Error()}})
			return result(http.StatusBadRequest, b), nil
		}
		return result(s.x.do(ctx, authz(req), method, target, body)), nil
	}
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
	return http.NewCrossOriginProtection().Handler(d.Users.TokenOnly(users.Viewer, users.ScopeDevicesRead, h))
}

// Module mounts POST /mcp when mcp.enabled.
var Module = fx.Module("mcp", fx.Provide(fx.Annotate(routes, fx.ResultTags(`group:"routes,flatten"`))))

func routes(cfg config.Config, d api.Deps) []httpserver.Route {
	if !cfg.MCP.Enabled {
		return nil
	}
	return []httpserver.Route{{Method: http.MethodPost, Pattern: "/mcp", Handler: Handler(d, cfg.Version)}}
}
```


Create `server/internal/mcp/guide.go` with the stub that Task 6 replaces:

```go
package mcp

func loopGuideText() string { return "see docs/loop.md" }
```

Create `server/internal/mcp/command.go`:

```go
package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/machiot/machiot/server/internal/live"
	"github.com/machiot/machiot/server/internal/users"
)

// sendCommand creates the command, then waits up to s.wait for its ack on
// the live hub and returns the command as GET /commands/{id} has it. It
// subscribes before creating, so an instant ack cannot be missed.
func (s *server) sendCommand(t tool) sdk.ToolHandler {
	return func(ctx context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
		method, target, body, err := t.request(req.Params.Arguments)
		if err != nil {
			b, _ := json.Marshal(map[string]any{"error": map[string]string{"code": "invalid_arguments", "message": err.Error()}})
			return result(http.StatusBadRequest, b), nil
		}
		var events <-chan live.Event
		if sess, ok := users.FromContext(ctx); ok {
			ch, stop := s.hub.Subscribe(sess.User.OrgID)
			defer stop()
			events = ch
		}
		status, reply := s.x.do(ctx, authz(req), method, target, body)
		var c struct{ ID, Status string }
		if status != http.StatusCreated || json.Unmarshal(reply, &c) != nil || c.Status != "pending" {
			return result(status, reply), nil
		}
		timer := time.NewTimer(s.wait)
		defer timer.Stop()
	wait:
		for {
			select {
			case e, open := <-events: // nil channel (no session) blocks: falls to the timer
				if !open {
					break wait // dropped as a slow subscriber: read the command now
				}
				if cs, ok := e.Data.(live.CommandStatus); ok && e.Type == live.TypeCommand && cs.ID == c.ID {
					break wait
				}
			case <-timer.C:
				r := result(status, reply)
				r.Content = append(r.Content, &sdk.TextContent{Text: "The device has not acked within " + s.wait.String() + ". Check later with get_command; do not resend."})
				return r, nil
			case <-ctx.Done():
				return result(status, reply), nil
			}
		}
		return result(s.x.do(ctx, authz(req), http.MethodGet, "/api/v1/commands/"+c.ID, nil)), nil
	}
}
```

In `server/internal/app/app.go`, add the import `"github.com/machiot/machiot/server/internal/mcp"` and add the module after `api.Module,`:

```go
		api.Module,
		mcp.Module,
```

- [ ] **Step 4: Run them and check that they pass**

Run: `cd server && go test ./internal/mcp/`
Expected: PASS. If `TestSendCommandWaitsForAck` returns `pending`, the tool context has no session. Check that `users.FromContext(ctx)` sees the TokenOnly session (go-sdk passes `req.Context()`, `streamable.go:735`). If a future SDK version stops doing so, read the org from `TokenOnly` through a small middleware that stores it in a context key the handler reads.

If the cross-origin case returns 200, the `Sec-Fetch-Site` header was not seen. Check that `http.NewCrossOriginProtection().Handler` wraps the outermost handler.

- [ ] **Step 5: Run the app wiring test.** A missing fx dependency shows up here:

Run: `cd server && go test ./internal/app/ ./internal/cli/`
Expected: PASS (the e2e test builds the whole fx graph).

- [ ] **Step 6: Commit**

```bash
git add server/internal/mcp server/internal/app/app.go
git commit -s -m "feat(mcp): serve POST /mcp with every device tool" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

---

### Task 6: `loop_guide` from `docs/loop.md`

The guide is cut from `docs/loop.md` at runtime, so it can't drift from the docs. It takes the `### Opcodes` and `## Graph` sections, plus a preface with a worked example.

**Files:**
- Modify: `sources.go` (root package `machiot`)
- Modify: `server/internal/mcp/guide.go`
- Test: `server/internal/mcp/guide_test.go`

**Interfaces:**
- Produces: `machiot.LoopDoc string`, `func loopGuideText() string`.

- [ ] **Step 1: Write the failing test** `server/internal/mcp/guide_test.go`:

```go
package mcp

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestLoopGuide(t *testing.T) {
	g := loopGuideText()
	for _, want := range []string{"| `DOUT` |", "Params by type", "\"wires\"", "check_loop", "REMOTE"} {
		if !strings.Contains(g, want) {
			t.Errorf("guide lacks %q", want)
		}
	}
	if strings.Contains(g, "## User guide") || strings.Contains(g, "## Firmware") {
		t.Error("guide holds sections it should cut")
	}
}

// The worked example in the preface must compile.
func TestLoopGuideExampleCompiles(t *testing.T) {
	f := newFixture(t)
	id := f.device(t, "plant")
	authz := f.token(t, "operator", "devices:read", "commands:write")
	start := strings.Index(guidePreface, "```json\n") + len("```json\n")
	end := strings.Index(guidePreface[start:], "```") + start
	var g map[string]any
	if err := json.Unmarshal([]byte(guidePreface[start:end]), &g); err != nil {
		t.Fatal(err)
	}
	g["device_id"] = id
	raw, _ := json.Marshal(g)
	var check tool
	for _, tl := range tools {
		if tl.name == "check_loop" {
			check = tl
		}
	}
	m, target, body, err := check.request(raw)
	if err != nil {
		t.Fatal(err)
	}
	status, reply := f.x.do(ctx, authz, m, target, body)
	if status != 200 {
		t.Fatalf("%d %s", status, reply)
	}
}
```

If `Loops.Check` refuses the test device because a provisioned `esp32-devkit` has not sent a hello with the `loop` cap, give the device the cap the way `server/internal/api/loops_test.go` does (read it for its setup helper) before calling.

- [ ] **Step 2: Run it and check that it fails**

Run: `cd server && go test ./internal/mcp/ -run LoopGuide`
Expected: FAIL to compile with `undefined: guidePreface`.

- [ ] **Step 3: Implement.** In `sources.go`, add:

```go
// LoopDoc is docs/loop.md. The MCP tool loop_guide serves its format sections.
//
//go:embed docs/loop.md
var LoopDoc string
```

Replace `server/internal/mcp/guide.go`:

```go
package mcp

import (
	"strings"

	"github.com/machiot/machiot"
)

// guidePreface comes before the sections cut from docs/loop.md.
const guidePreface = "# Writing a Machiot loop\n\n" +
	"A loop is a graph of nodes compiled by the server and run on the device every scan, online or offline. " +
	"Send it as {nodes, wires} to check_loop, fix every error it lists, then save_loop and deploy_device with loop true. " +
	"Pins come from get_pins and the board; a DOUT pin must be able to be an output, an AIN pin must be an ADC pin.\n\n" +
	"Example: turn a fan on pin 2 on while the analog reading on pin 34 is above a tunable limit.\n\n" +
	"```json\n" +
	`{"nodes": [` + "\n" +
	`  {"id": "temp", "type": "AIN", "params": {"pin": 34}, "label": "Temp"},` + "\n" +
	`  {"id": "limit", "type": "PARAM", "params": {"name": "limit", "default": 2000, "min": 0, "max": 4095}, "label": "Limit"},` + "\n" +
	`  {"id": "hot", "type": "GT", "params": {}, "label": "Hot"},` + "\n" +
	`  {"id": "fan", "type": "DOUT", "params": {"pin": 2, "fail_safe": 0}, "label": "Fan"}` + "\n" +
	`], "wires": [` + "\n" +
	`  {"from": "temp", "to": "hot", "port": 0},` + "\n" +
	`  {"from": "limit", "to": "hot", "port": 1},` + "\n" +
	`  {"from": "hot", "to": "fan", "port": 0}` + "\n" +
	`]}` + "\n" +
	"```\n\n" +
	"After deploy, set_loop_param changes limit without a redeploy.\n\n"

// loopGuideText is the preface plus docs/loop.md's Opcodes and Graph sections.
func loopGuideText() string {
	return guidePreface + section(machiot.LoopDoc, "### Opcodes", "### Validation") + "\n" +
		section(machiot.LoopDoc, "## Graph", "## How a loop reaches a device")
}

// section returns doc from the line starting with from up to the line
// starting with to, or "" if from is missing.
func section(doc, from, to string) string {
	i := strings.Index(doc, "\n"+from+"\n")
	if i < 0 {
		return ""
	}
	rest := doc[i+1:]
	if j := strings.Index(rest, "\n"+to+"\n"); j >= 0 {
		rest = rest[:j+1]
	}
	return rest
}
```

- [ ] **Step 4: Run it and check that it passes**

Run: `cd server && go test ./internal/mcp/`
Expected: PASS. If a heading in `docs/loop.md` is renamed later, `TestLoopGuide` fails and names the missing text.

- [ ] **Step 5: Commit**

```bash
git add sources.go server/internal/mcp
git commit -s -m "feat(mcp): loop_guide serves the loop format from docs/loop.md" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

---

### Task 7: Docs

**Files:**
- Create: `docs/server/mcp.md`, `docs/adr/0024-mcp-server.md`
- Modify: `docs/adr/README.md`, `README.md:100`, `docs/roadmap.md`, `docs/server/api.md` (top: one line pointing at MCP)

- [ ] **Step 1: Write `docs/server/mcp.md`:**

````markdown
# MCP

machiotd serves the [Model Context Protocol](https://modelcontextprotocol.io) at `POST /mcp` (Streamable HTTP, stateless). Any MCP client can then list your devices, switch pins, write and deploy loops, read telemetry and run rollouts. It is on by default; `mcp.enabled: false` turns it off ([configuration](configuration.md#mcp)).

## Access

Create an API token on the dashboard (**Settings → API tokens**) and send it as `Authorization: Bearer iot_...`. The token's scopes and its user's role decide which tools work, exactly as for the [REST API](api.md). A tool the token may not use returns `HTTP 403: {"error": {"code": "insufficient_scope", ...}}`.

| To let an agent… | Scopes | Role |
|---|---|---|
| Look only | `devices:read`, `telemetry:read` | Viewer |
| Switch pins, edit and run loops, use I²C | + `commands:write` | Operator |
| Deploy firmware, run rollouts | + `ota:write` | Operator |
| Acknowledge alerts | + `devices:write` | Operator |
| Provision and delete devices | + `devices:write` | Admin |

Give an agent the smallest token that does the job. Every tool call counts against `limits.api_requests_per_min` and is in the audit log under the token's user, like a REST call. `/mcp` takes no cookie and refuses cross-site browser requests.

## Tools

| Area | Tools |
|---|---|
| Devices | `list_devices`, `get_device`, `create_provisioning_token`, `delete_device` |
| Pins and commands | `get_pins`, `send_command`, `list_commands`, `get_command` |
| Telemetry | `list_telemetry_keys`, `get_telemetry` |
| Loops | `loop_guide`, `get_loop`, `check_loop`, `save_loop`, `run_loop`, `stop_loop`, `set_loop_param`, `delete_loop` |
| Deploys | `deploy_device`, `get_deploy` |
| I²C | `get_i2c_bus`, `set_i2c_bus`, `disable_i2c_bus`, `list_i2c_devices`, `attach_i2c_device`, `detach_i2c_device`, `configure_i2c_device`, `write_display_text` |
| Alerts | `list_alerts`, `ack_alert` |
| Firmware and rollouts | `list_firmware`, `get_firmware`, `create_rollout`, `list_rollouts`, `get_rollout`, `list_rollout_jobs`, `cancel_rollout` |

Results are the REST API's JSON. Tools that change something are marked `destructiveHint`, so clients that ask before such calls will ask. `send_command` waits up to 10 s for the device's ack; if none comes, it returns the command as `pending`, and `get_command` reads it later.

Not available over MCP: users, API tokens and 2FA (browser only), firmware upload, the USB flasher endpoints and the live socket.

## Clients

Replace `https://iot.example.com` with your `server.public_url` (desktop mode: `https://localhost:8443`) and keep the token in the `MACHIOT_TOKEN` environment variable.

**Claude Code**: install the plugin, which adds the server and the `machiot` skill:

    export MACHIOT_URL=https://iot.example.com MACHIOT_TOKEN=iot_...
    claude plugin marketplace add machiot/machiot
    claude plugin install machiot@machiot

Or add only the server:

    claude mcp add --transport http machiot https://iot.example.com/mcp --header "Authorization: Bearer $MACHIOT_TOKEN"

**Claude Desktop**: `claude_desktop_config.json`, through the `mcp-remote` bridge:

```json
{ "mcpServers": { "machiot": {
  "command": "npx",
  "args": ["-y", "mcp-remote", "https://iot.example.com/mcp", "--header", "Authorization: Bearer ${MACHIOT_TOKEN}"],
  "env": { "MACHIOT_TOKEN": "iot_..." } } } }
```

**Codex CLI**: `~/.codex/config.toml`, and copy the skill with `cp -r agents/skills/machiot ~/.codex/skills/`:

```toml
[mcp_servers.machiot]
url = "https://iot.example.com/mcp"
bearer_token_env_var = "MACHIOT_TOKEN"
```

**Gemini CLI**: `~/.gemini/settings.json`:

```json
{ "mcpServers": { "machiot": { "httpUrl": "https://iot.example.com/mcp",
  "headers": { "Authorization": "Bearer $MACHIOT_TOKEN" } } } }
```

**Cursor**: `~/.cursor/mcp.json`:

```json
{ "mcpServers": { "machiot": { "url": "https://iot.example.com/mcp",
  "headers": { "Authorization": "Bearer ${env:MACHIOT_TOKEN}" } } } }
```

**OpenAI Responses API** (the server must be reachable from the internet):

```json
{ "type": "mcp", "server_label": "machiot", "server_url": "https://iot.example.com/mcp",
  "headers": { "Authorization": "Bearer iot_..." }, "require_approval": "always" }
```

**xAI API (Grok)**: remote MCP tool:

```json
{ "type": "mcp", "server_label": "machiot", "server_url": "https://iot.example.com/mcp",
  "authorization": "Bearer iot_..." }
```

**Claude API** (MCP connector): `mcp_servers: [{"type": "url", "name": "machiot", "url": "https://iot.example.com/mcp", "authorization_token": "iot_..."}]`.

Clients without MCP can use the REST API and its OpenAPI document at `/api/v1/openapi.json`.

## The machiot skill

`agents/skills/machiot` teaches an agent the workflows: checking a device before acting, writing loops, troubleshooting, reading telemetry. It is in the open Agent Skills format: the Claude Code plugin installs it, and Codex reads it from `~/.codex/skills`.
````

Before committing, check every client snippet against that client's current documentation (field names change: Codex `bearer_token_env_var`, Gemini `httpUrl`, Cursor `${env:...}`, xAI `authorization`, the Claude API connector's beta header). Fix any that differ. Also check the API tokens path in the dashboard (`web/src`) and the OpenAPI URL (`grep -rn openapi.json server/internal/openapi`).

- [ ] **Step 2: Write `docs/adr/0024-mcp-server.md`:**

```markdown
# ADR 0024: An MCP server in machiotd

- **Status:** Accepted
- **Date:** 2026-12-05

## Context

Users want AI agents (Claude, Codex, Grok, Gemini, Cursor) to operate their devices. Every major agent speaks the Model Context Protocol, and most take a remote server URL with a bearer token. The REST API already holds the rules: roles, token scopes, the rate limit, audit and validation.

## Decision

- machiotd serves MCP at `POST /mcp`, Streamable HTTP, stateless, with the official Go SDK. On by default (`mcp.enabled`).
- Auth is the existing API tokens. No cookies, and cross-origin browser requests are refused.
- Each tool is a row in a table mapping it to one REST route. The call is served in process through `api.Routes`, so MCP can't drift from REST in permissions or behaviour, and results are the REST JSON.
- Safety is the token's scopes plus the MCP tool annotations (`readOnlyHint`, `destructiveHint`) and the server instructions. There is no server-side confirmation step.
- The server is vendor-neutral. A separate agent skill (`agents/skills/machiot`, open Agent Skills format) carries the workflows.

## Consequences

- A new REST route is not a tool until it gets a row; a test checks that every row hits a real route.
- Each tool call is one API request against the rate limit and in the audit log.
- Agents on hosted platforms (OpenAI, xAI, the Claude API) need machiotd reachable from the internet; desktop installs work with local agents only.

## Alternatives considered

- **A stdio server wrapping the REST API**: one more binary to install and keep in sync. Kept on the roadmap for clients without remote MCP.
- **OAuth**: the MCP standard for remote servers, but more than token auth needs today. On the roadmap.
- **Generating tools from `openapi.json`**: the descriptions would be written for people, not models, and every route would become a tool, including ones agents must not use.
- **MCP resources and subscriptions for live data**: client support is uneven. Tools cover the need.
```

In `docs/adr/README.md`, add after the 0023 row:

```markdown
| [0024](0024-mcp-server.md) | An MCP server in machiotd for AI agents |
```

- [ ] **Step 3: README, roadmap and API doc.** In `README.md:100`, extend the server docs row so it reads `... · [API](docs/server/api.md) · [MCP](docs/server/mcp.md) | Running the server |`. In `docs/roadmap.md`, add under `## v1`, after the dashboard line:

```markdown
- MCP server at `/mcp` for AI agents, with a `machiot` agent skill ([MCP](server/mcp.md))
```

Under `## Later`:

```markdown
- MCP: OAuth sign-in, a stdio server for clients without remote MCP, and the dashboard's loop examples as a tool
```

At the top of `docs/server/api.md`, after its first paragraph:

```markdown
AI agents can use the same API through MCP ([MCP](mcp.md)).
```

- [ ] **Step 4: Commit**

```bash
git add docs README.md
git commit -s -m "docs: MCP server, ADR 0024 and client setup" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

---

### Task 8: The `machiot` skill and the Claude Code plugin

**Files:**
- Create: `agents/skills/machiot/SKILL.md`
- Create: `agents/skills/machiot/references/operating.md`, `loops.md`, `troubleshooting.md`, `telemetry.md`
- Create: `agents/.claude-plugin/plugin.json`, `agents/.mcp.json`, `.claude-plugin/marketplace.json`

The plugin root is `agents/`, so installing it copies only the agent files, not the whole repo. Skills sit at the plugin's default `skills/` path.

- [ ] **Step 1: Write `agents/skills/machiot/SKILL.md`:**

```markdown
---
name: machiot
description: Operate Machiot IoT devices (ESP32, ESP8266) through the machiot MCP tools - check and switch pins, write, check and deploy on-device loops, attach I2C chips and displays, read telemetry, run firmware rollouts, and troubleshoot offline or failing devices. Use when the user mentions Machiot, their devices, boards, pins, sensors, loops or firmware.
---

# Machiot

Machiot runs on the user's server. You reach it through the `machiot` MCP tools; if they are missing, tell the user to connect the server (docs/server/mcp.md) and stop.

## Always

1. Start with `list_devices` to map names to ids. Never guess an id.
2. Before acting on a device, `get_device`: `online` must be true and `caps` must have the feature (`gpio`, `i2c`, `loop`, `ota`).
3. Before anything that moves hardware or changes firmware, say exactly what will happen and wait for a yes: pin writes and modes, PWM, reboots, loop save/run/delete, parameter changes, deploys, rollouts, deletes.
4. After a change, verify it: `get_pins` for pins, `get_loop` for loops, `get_deploy` for deploys.
5. Report results in the user's words ("the lamp is on"), not raw JSON.

## Workflows

| Task | Read |
|---|---|
| Pins, commands, I²C, displays | [operating.md](references/operating.md) |
| Writing or changing a loop | [loops.md](references/loops.md) |
| Something does not work | [troubleshooting.md](references/troubleshooting.md) |
| Charts, history, health | [telemetry.md](references/telemetry.md) |
```

- [ ] **Step 2: Write `agents/skills/machiot/references/operating.md`:**

```markdown
# Operating devices

## Pins

- `get_pins` shows desired (`mode`, `value`) and reported (`reported_mode`, `reported_value`) state. `pending: true` means the device has not caught up yet.
- To drive an output: `send_command` `pin.mode` `{p, m: "output", fs: 0}` once, then `pin.write` `{p, v: 1}`. `pin.write` on a pin that is not in output mode is rejected.
- PWM: `pin.mode` `{p, m: "pwm"}`, then `pwm.set` `{p, duty: 0-1000}` (per mille, 500 = half).
- Inputs: `pin.mode` `{p, m: "input_pullup"}` and `pin.read` `{p}`. Analog: `m: "adc"`.
- `fs` is the fail-safe value the pin takes when the device loses the server or the loop faults. Set it for anything that should be off when things go wrong.
- A device running a loop build refuses pin commands with 409 `feature_absent`: the loop owns the pins. Stop or redeploy without the loop to drive pins by hand.

## Commands

- `send_command` returns after the ack or 10 s. `pending` means no ack yet: `get_command` later, never resend (a resent write runs twice).
- `rejected` comes with a reason: `invalid` (bad args), `unsupported` (board can't), `busy`. Explain it, don't retry blindly.
- `ping` checks the round trip; `reboot` restarts the board (ask first).

## I²C

1. `get_i2c_bus`; if off, `set_i2c_bus` `{sda, scl}` (ESP32 DevKit usually 21/22, NodeMCU 4/5). The pins become reserved.
2. `send_command` `i2c.scan` lists answering addresses, e.g. `[60]` = 0x3C, a typical SSD1306.
3. `attach_i2c_device` `{addr, driver}`: `ssd1306` or `hd44780` displays, `ads1115` ADC, `ds3231` clock, `at24c32` EEPROM.
4. Displays: `write_display_text` `{lines: ["Hello", "22.5 C"]}`. ADS1115: `configure_i2c_device` `{stream_ms: 1000}` streams into telemetry.
```

- [ ] **Step 3: Write `agents/skills/machiot/references/loops.md`:**

```markdown
# Loops

A loop is a node graph that runs on the device every scan, with or without the server. Use one when behaviour must keep working offline or react faster than a round trip: thermostats, interlocks, timers.

1. `loop_guide` once per conversation: node types, params, wiring rules.
2. `get_device`: `caps` must include `loop`. `get_pins` and the board decide which pins can be inputs, outputs or ADC.
3. `get_loop`: if one exists, show the user what it does now and confirm before replacing it.
4. Build `{nodes, wires}`. Give every node a clear `label`, every output a `fail_safe`, and anything the user may tune a `PARAM` (then they change it with `set_loop_param`, no redeploy).
5. `check_loop` until it returns no errors. Each error names the node: fix that node, not the whole graph. Mention warnings to the user.
6. Explain the loop in one or two sentences and ask before `save_loop`.
7. `save_loop` stores it; the device runs nothing new until `deploy_device` with `loop: true` and the recipe from `get_deploy` (ask first; it reflashes the board).
8. Follow `get_deploy` until `done` or an error. Then `get_loop` should show it running.

Stopping: `stop_loop` puts outputs at fail-safe; `run_loop` starts again. Neither needs a deploy.

Rules that trip models up: no wire cycles (hold state with `SR`, `CTU` or `HYST`); every required input wired exactly once; params use the names in the guide's table, not opcode p0/p1.
```

- [ ] **Step 4: Write `agents/skills/machiot/references/troubleshooting.md`:**

```markdown
# Troubleshooting

| Symptom | Check | Likely fix |
|---|---|---|
| Command stays `pending`, then `expired` | `get_device`: `online`, `last_seen` | Device offline: power, Wi-Fi, server URL. Commands are not queued forever |
| 409 `feature_absent` | `caps`, `get_loop` | Build lacks the feature; a loop build has no pin commands. Deploy a recipe with it |
| 403 `insufficient_scope` / `forbidden` | The error message names the scope or role | Ask the user for a token with that scope or a higher role; don't work around it |
| 429 `rate_limited` | — | Slow down; batch reads; wait for `Retry-After` |
| `rejected` `invalid` | The command's args | Wrong pin for the mode, value out of range |
| Pin `pending` stays true | `get_pins` | Device has not reported; check online, then the pin mode |
| Loop `faulted` | `list_alerts` `{device, open: true}` | Read the fault reason; fix the graph, `check_loop`, redeploy; `run_loop` clears it |
| Deploy failed | `get_deploy` error and log | Read the log's last lines; `compile_failed` names the node |
| Rollout stuck | `list_rollout_jobs` | Offline devices wait; `cancel_rollout` stops queued jobs |
| I²C scan finds nothing | `get_i2c_bus` | Bus off, wrong sda/scl, wiring or power to the chip |

Open alerts are the fastest overview: `list_alerts` `{open: true}`. Acknowledge with `ack_alert` only after the user has seen them.
```

- [ ] **Step 5: Write `agents/skills/machiot/references/telemetry.md`:**

```markdown
# Telemetry

1. `list_telemetry_keys` for a device. `sys.*` are health values (`sys.rssi` Wi-Fi dBm, `sys.heap` free bytes, `sys.uptime` s); `loop.<slot>` are loop emits; ADS1115 streams add their own keys.
2. `get_telemetry` `{key: [...], from, to, step}`. Times are RFC 3339. Pick `step` so a range gives about 100 points (1 h → `1m`, 1 day → `15m`, 1 week → `2h`). `truncated: true` means too many points: raise the step.
3. Summarise: min, max, latest, trend, and anything abnormal (RSSI below −80 dBm is weak; heap falling over days suggests a leak; uptime resets mean reboots).

Draw a chart only if the user asks or the client renders one well; otherwise numbers and one sentence.
```

- [ ] **Step 6: Write the plugin files.** `agents/.claude-plugin/plugin.json`:

```json
{
  "name": "machiot",
  "description": "Operate Machiot IoT devices: the machiot MCP server and a skill for pins, loops, I2C, telemetry and rollouts",
  "version": "0.1.0",
  "author": { "name": "Machiot" },
  "homepage": "https://github.com/machiot/machiot",
  "license": "AGPL-3.0-only"
}
```

`agents/.mcp.json`:

```json
{
  "mcpServers": {
    "machiot": {
      "type": "http",
      "url": "${MACHIOT_URL}/mcp",
      "headers": { "Authorization": "Bearer ${MACHIOT_TOKEN}" }
    }
  }
}
```

`.claude-plugin/marketplace.json`:

```json
{
  "name": "machiot",
  "owner": { "name": "Machiot" },
  "plugins": [
    {
      "name": "machiot",
      "source": "./agents",
      "description": "Operate Machiot IoT devices from Claude Code"
    }
  ]
}
```

- [ ] **Step 7: Validate**

Run: `claude plugin validate .` (from the repo root; if the subcommand is missing in the installed version, run `claude --help | grep -i plugin` and use the validator it lists). Then, with a running `machiotd --desktop` and a token:

```bash
export MACHIOT_URL=https://localhost:8443 MACHIOT_TOKEN=iot_...
claude plugin marketplace add ./
claude plugin install machiot@machiot
claude mcp list   # machiot: connected
```

Expected: the validator reports no errors and `claude mcp list` shows `machiot` connected. A self-signed desktop certificate may need `NODE_EXTRA_CA_CERTS` pointing at the desktop CA; note it in `docs/server/mcp.md` if so.

- [ ] **Step 8: Commit**

```bash
git add agents .claude-plugin
git commit -s -m "feat(agents): machiot skill and Claude Code plugin" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

---

### Task 9: Full check and smoke test

- [ ] **Step 1: Run every Go test, vet and the linter the repo uses**

Run: `cd server && go vet ./... && go test ./...` and, if `docs/development.md` names a linter (`golangci-lint run`), run it too.
Expected: PASS, no findings.

- [ ] **Step 2: Smoke test against a real server.** Start `machiotd --desktop` (or `deploy/smoke.sh`'s stack), create a token with `devices:read` on the dashboard, then:

```bash
curl -s -X POST https://localhost:8443/mcp -k \
  -H "Authorization: Bearer $MACHIOT_TOKEN" -H 'Content-Type: application/json' \
  -H 'Accept: application/json, text/event-stream' \
  -d '{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"list_devices","arguments":{}}}'
```

Expected: a JSON-RPC result whose `content[0].text` is the devices JSON. Stateless servers accept `tools/call` without `initialize`; if this SDK version refuses, send `initialize` first in the same way.

- [ ] **Step 3: Add the smoke call to `deploy/smoke.sh`** next to its existing REST checks, with the same token variable and `curl` flags the script uses, asserting the reply contains `"devices"`.

- [ ] **Step 4: Commit and push**

```bash
git add deploy/smoke.sh
git commit -s -m "test(smoke): call an MCP tool" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
git push -u origin feat/mcp
```

Open a draft PR against `main` when the user asks.

---

## Self-review

| Decision | Task |
|---|---|
| Q1, Q11 everything, with the listed exclusions | 4 (table), Global Constraints |
| Q2, Q13 Streamable HTTP, stateless, go-sdk | 3, 5 |
| Q3 tokens only, no cookies | 2, 5 (`TestRefusesCookieAndCrossOrigin`) |
| Q4 annotations | 4 (`sdkTool`) |
| Q5 on by default, toggle | 1, 5 (`routes`) |
| Q6 fx module, AGPL | 5 |
| Q7 tools only | 5 (no resources or prompts registered) |
| Q8 same rate limit and audit, `/mcp` not counted | 2 (`TokenOnly`), 3 (through `Allow`) |
| Q9 10 s ack wait, `get_command` | 5 (`command.go`, two tests) |
| Q10 no users, tokens or 2FA | 4 (not in the table; `api.Routes` doesn't hold them anyway) |
| Q12 in-process dispatch, REST JSON | 3 |
| Q14 hand table and route test | 4 (`TestToolsHitRoutes`) |
| Q15 `loop_guide`, `check_loop` | 4, 6 |
| Q16 docs | 1, 7 |
| Q17 vendor-neutral, client snippets | 5 (instructions), 7 |
| Q18 instructions and skill | 5, 8 |
| Q19, Q20 skill and plugin | 8 |
| Subscribe before create | 5 |
| Cross-origin and DNS-rebinding protection | 5 |
