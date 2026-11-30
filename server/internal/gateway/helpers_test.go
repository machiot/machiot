package gateway

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/oklog/ulid/v2"

	"github.com/machiot/machiot/server/internal/alerts"
	"github.com/machiot/machiot/server/internal/commands"
	"github.com/machiot/machiot/server/internal/config"
	"github.com/machiot/machiot/server/internal/devices"
	"github.com/machiot/machiot/server/internal/loops"
	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/orgs"
	"github.com/machiot/machiot/server/internal/pins"
	"github.com/machiot/machiot/server/internal/store"
	"github.com/machiot/machiot/server/internal/store/storetest"
	"github.com/machiot/machiot/server/internal/telemetry"
	"github.com/machiot/machiot/server/internal/transport"
)

var (
	ctx     = context.Background()
	t0      = time.Unix(1731052800, 0)
	noLimit = config.Limits{} // DeviceMsgsPerSec 0 = unlimited
)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) Now() time.Time      { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) add(d time.Duration) { c.mu.Lock(); c.t = c.t.Add(d); c.mu.Unlock() }

type fixture struct {
	g     *Gateway
	pool  *pgxpool.Pool
	devs  *devices.Service
	pins  *pins.Service
	cmds  *commands.Service
	tel   *telemetry.Service
	al    *alerts.Service
	loops *loops.Service
	clk   *clock
	dev   devices.Device
}

// setup provisions one esp32-devkit device in the default organisation.
func setup(t *testing.T, lim config.Limits) *fixture {
	t.Helper()
	pool := storetest.New(t)
	org, err := orgs.EnsureDefault(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	devs := devices.NewService(pool, 15*time.Minute)
	tok, err := devs.CreateToken(ctx, org.ID, "esp32-devkit", "gw")
	if err != nil {
		t.Fatal(err)
	}
	p, err := devs.Provision(ctx, tok.Value, "esp32-devkit", "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	dev, err := devs.Authenticate(ctx, p.DeviceID, p.Secret)
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{pool: pool, devs: devs, pins: pins.NewService(pool), clk: &clock{t: t0}, dev: dev,
		cmds: commands.NewService(pool, config.Commands{DefaultTTL: 30 * time.Second, MaxTTL: time.Hour})}
	f.tel = telemetry.NewService(pool, config.Telemetry{Retention: 90 * 24 * time.Hour, MaxKeysPerDevice: 256})
	f.tel.Now = f.clk.Now
	if err := f.tel.Partitions(ctx); err != nil {
		t.Fatal(err)
	}
	f.al = alerts.NewService(pool)
	f.loops = loops.NewService(pool, f.cmds)
	f.g = New(Options{Devices: devs, Pins: f.pins, Commands: f.cmds, Telemetry: f.tel, Alerts: f.al, Loops: f.loops, Limits: lim, Now: f.clk.Now})
	return f
}

// telemetryRows counts the device's stored telemetry values.
func (f *fixture) telemetryRows(t *testing.T) int {
	t.Helper()
	var n int
	if err := store.System(ctx, f.pool, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM telemetry WHERE device_id = $1`, f.dev.ID).Scan(&n)
	}); err != nil {
		t.Fatal(err)
	}
	return n
}

// telemetryValue is the device's latest stored value under key.
func (f *fixture) telemetryValue(t *testing.T, key string) float64 {
	t.Helper()
	var v float64
	if err := store.System(ctx, f.pool, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT value FROM telemetry WHERE device_id = $1 AND key = $2
			ORDER BY ts DESC LIMIT 1`, f.dev.ID, key).Scan(&v)
	}); err != nil {
		t.Fatalf("telemetry %s: %v", key, err)
	}
	return v
}

func (f *fixture) online(t *testing.T) bool {
	t.Helper()
	ds, err := f.devs.List(ctx, f.dev.OrgID)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range ds {
		if d.ID == f.dev.ID {
			return d.Online
		}
	}
	t.Fatal("device not listed")
	return false
}

func (f *fixture) connect(t *testing.T) *fakeSession {
	t.Helper()
	s := &fakeSession{dev: f.dev}
	if err := f.g.Connect(ctx, s); err != nil {
		t.Fatal(err)
	}
	return s
}

// fakeSession records downlink envelopes. Close does not call Disconnect.
type fakeSession struct {
	dev    devices.Device
	mu     sync.Mutex
	sent   []msg.Envelope
	closed string
}

func (s *fakeSession) Device() devices.Device { return s.dev }

func (s *fakeSession) Send(_ context.Context, e msg.Envelope) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed != "" {
		return transport.ErrClosed
	}
	s.sent = append(s.sent, e)
	return nil
}

func (s *fakeSession) Close(reason string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = reason
	return nil
}

// take returns and clears the envelopes sent so far.
func (s *fakeSession) take() []msg.Envelope {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.sent
	s.sent = nil
	return out
}

func (s *fakeSession) closedWith() string { s.mu.Lock(); defer s.mu.Unlock(); return s.closed }

func envelope(t *testing.T, typ msg.Type, body any) msg.Envelope {
	t.Helper()
	e, err := msg.WithBody(msg.Envelope{V: msg.Version, ID: ulid.Make().String(), T: typ, TS: t0.Unix(), Seq: 1}, body)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func hello(proto int) msg.Hello {
	return msg.Hello{FW: "1.2.0", Proto: proto, Board: "esp32-devkit", Caps: []string{"gpio"},
		Metrics: []string{}, Max: 4096, Reset: "power_on"}
}

// helloed connects a session, completes the handshake and clears the downlink.
func (f *fixture) helloed(t *testing.T) *fakeSession {
	t.Helper()
	s := f.connect(t)
	recv(t, f, s, envelope(t, msg.TypeHello, hello(1)))
	s.take()
	return s
}

func recv(t *testing.T, f *fixture, s *fakeSession, e msg.Envelope) {
	t.Helper()
	if err := f.g.Receive(ctx, s, e); err != nil {
		t.Fatalf("Receive %s: %v", e.T, err)
	}
}

func (f *fixture) reported(t *testing.T, pin int) (msg.Mode, *int) {
	t.Helper()
	ps, err := f.pins.List(ctx, f.dev.OrgID, f.dev.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range ps {
		if p.Pin == pin {
			return p.ReportedMode, p.ReportedValue
		}
	}
	t.Fatalf("pin %d not listed", pin)
	return "", nil
}

func (f *fixture) create(t *testing.T, name, args string) commands.Command {
	t.Helper()
	c, err := f.cmds.Create(ctx, f.dev.OrgID, f.dev.ID, commands.New{Name: name, Args: json.RawMessage(args)})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}
