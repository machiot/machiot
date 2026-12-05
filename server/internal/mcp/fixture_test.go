package mcp

import (
	"context"
	"fmt"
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

const testPW = "correct horse battery staple"

type fixture struct {
	org  string
	deps api.Deps
	x    dispatcher
	n    int // users created, for unique emails
}

// newFixture returns the API services on a fresh database. Services the MCP
// tests never reach (telemetry, OTA, alerts) stay nil.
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
	email := fmt.Sprintf("u%d@example.com", f.n)
	if _, err := f.deps.Users.Add(ctx, f.org, email, testPW, users.Role(role)); err != nil {
		t.Fatal(err)
	}
	_, sess, err := f.deps.Users.Login(ctx, email, testPW, "")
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
