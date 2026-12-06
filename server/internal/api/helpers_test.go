package api

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/machiot/machiot/server/internal/alerts"
	"github.com/machiot/machiot/server/internal/audit"
	"github.com/machiot/machiot/server/internal/commands"
	"github.com/machiot/machiot/server/internal/config"
	"github.com/machiot/machiot/server/internal/devices"
	"github.com/machiot/machiot/server/internal/httpserver"
	"github.com/machiot/machiot/server/internal/live"
	"github.com/machiot/machiot/server/internal/loops"
	"github.com/machiot/machiot/server/internal/orgs"
	"github.com/machiot/machiot/server/internal/ota"
	"github.com/machiot/machiot/server/internal/panels"
	"github.com/machiot/machiot/server/internal/pins"
	"github.com/machiot/machiot/server/internal/store/storetest"
	"github.com/machiot/machiot/server/internal/telemetry"
	"github.com/machiot/machiot/server/internal/users"
)

var ctx = context.Background()

const testPW = "correct horse battery staple"

type fixture struct {
	org  string
	deps Deps
	srv  *httptest.Server
	n    int // users created, for unique emails
	// events is the security log the panels and loops services write to.
	events *audit.Log
	// sign returns the base64 DER signature of image under the fixture's OTA key.
	sign func(image []byte) string
}

// testAPI returns the API on a fresh database, with every route mounted.
func testAPI(t *testing.T) *fixture {
	t.Helper()
	pool := storetest.New(t)
	org, err := orgs.EnsureDefault(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	tel := telemetry.NewService(pool, config.Telemetry{Retention: 90 * 24 * time.Hour, MaxKeysPerDevice: 256})
	if err := tel.Partitions(ctx); err != nil {
		t.Fatal(err)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	d := Deps{
		Users:     users.NewService(pool, time.Hour),
		Devices:   devices.NewService(pool, 15*time.Minute),
		Pins:      pins.NewService(pool),
		Commands:  commands.NewService(pool, config.Commands{DefaultTTL: 30 * time.Second, MaxTTL: 24 * time.Hour}),
		Alerts:    alerts.NewService(pool),
		Firmware:  ota.New(pool, &key.PublicKey, t.TempDir()),
		Telemetry: tel,
		Hub:       live.NewHub(),
		Draining:  make(httpserver.Draining),
		Log:       slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	d.Rollouts = ota.NewRollouts(pool, d.Commands, config.Config{
		Server: config.Server{PublicURL: "https://iot.example.com"},
		OTA:    config.OTA{RollbackWindow: 2 * time.Minute, MaxConcurrent: 50},
	})
	tel.Events = d.Hub
	d.Loops = loops.NewService(pool, d.Commands)
	d.Panels = panels.NewService(pool)
	events := audit.New(pool, d.Log)
	d.Panels.Audit, d.Loops.Audit = events, events
	r := chi.NewRouter()
	for _, rt := range Routes(d) {
		r.Method(rt.Method, rt.Pattern, rt.Handler)
	}
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	sign := func(image []byte) string {
		digest := sha256.Sum256(image)
		sig, err := ecdsa.SignASN1(rand.Reader, key, digest[:])
		if err != nil {
			t.Fatal(err)
		}
		return base64.StdEncoding.EncodeToString(sig)
	}
	return &fixture{org: org.ID, deps: d, srv: srv, sign: sign, events: events}
}

// token adds a user with role in the default org and returns a Bearer
// header value for an API token with the given scopes.
func (f *fixture) token(t *testing.T, role users.Role, scopes ...users.Scope) string {
	t.Helper()
	f.n++
	email := fmt.Sprintf("u%d@example.com", f.n)
	if role == users.Owner {
		email = "owner@example.com"
	}
	if _, err := f.deps.Users.Add(ctx, f.org, email, testPW, role); err != nil {
		t.Fatal(err)
	}
	_, sess, err := f.deps.Users.Login(ctx, email, testPW, "")
	if err != nil {
		t.Fatal(err)
	}
	_, secret, err := f.deps.Users.CreateToken(ctx, sess, "test", scopes, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return "Bearer " + secret
}

// device provisions a device in the default org and returns its ID.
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

type reply struct {
	status int
	header http.Header
	body   map[string]any
}

// do sends one request with an optional Bearer header and JSON body.
func do(t *testing.T, srv *httptest.Server, method, path, bearer, body string) reply {
	t.Helper()
	req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if bearer != "" {
		req.Header.Set("Authorization", bearer)
	}
	res, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	out := reply{status: res.StatusCode, header: res.Header}
	raw, _ := io.ReadAll(res.Body)
	_ = json.Unmarshal(raw, &out.body)
	return out
}
