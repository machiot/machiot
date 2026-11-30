package pins_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/machiot/machiot/server/internal/devices"
	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/orgs"
	"github.com/machiot/machiot/server/internal/pins"
	"github.com/machiot/machiot/server/internal/store"
	"github.com/machiot/machiot/server/internal/store/storetest"
)

var ctx = context.Background()

func ptr(v int) *int { return &v }

// setup returns a pins service, its pool, the default org and one device in it.
func setup(t *testing.T) (*pins.Service, *pgxpool.Pool, string, string) {
	t.Helper()
	pool := storetest.New(t)
	org, err := orgs.EnsureDefault(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	reg := devices.NewService(pool, time.Minute)
	tok, err := reg.CreateToken(ctx, org.ID, "esp32-devkit", "d")
	if err != nil {
		t.Fatal(err)
	}
	p, err := reg.Provision(ctx, tok.Value, "esp32-devkit", "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	return pins.NewService(pool), pool, org.ID, p.DeviceID
}

func setDesired(t *testing.T, pool *pgxpool.Pool, org, dev string, pin int, m msg.Mode, v, fs *int) {
	t.Helper()
	err := store.InOrg(ctx, pool, org, func(tx pgx.Tx) error {
		return pins.SetDesired(ctx, tx, org, dev, pin, m, v, fs)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func desiredJSON(t *testing.T, s *pins.Service, org, dev string) string {
	t.Helper()
	d, err := s.Desired(ctx, org, dev)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(d)
	return string(b)
}

func pinByNumber(t *testing.T, s *pins.Service, org, dev string, n int) pins.Pin {
	t.Helper()
	list, err := s.List(ctx, org, dev)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range list {
		if p.Pin == n {
			return p
		}
	}
	t.Fatalf("pin %d not stored", n)
	return pins.Pin{}
}

func TestDesiredIsTheFullDesiredState(t *testing.T) {
	s, pool, org, dev := setup(t)
	if got, want := desiredJSON(t, s, org, dev), `{"pins":[],"config":{}}`; got != want {
		t.Fatalf("empty desired = %s, want %s", got, want)
	}
	setDesired(t, pool, org, dev, 13, msg.ModeInput, nil, nil)
	setDesired(t, pool, org, dev, 4, msg.ModeOutput, ptr(1), ptr(0))
	want := `{"pins":[{"p":4,"m":"output","v":1,"fs":0},{"p":13,"m":"input","v":0}],"config":{}}`
	if got := desiredJSON(t, s, org, dev); got != want {
		t.Fatalf("desired = %s, want %s", got, want)
	}

	// Same mode, no value: value and fail-safe are kept.
	setDesired(t, pool, org, dev, 4, msg.ModeOutput, nil, nil)
	if p := pinByNumber(t, s, org, dev, 4); p.Value == nil || *p.Value != 1 || p.FailSafe == nil || *p.FailSafe != 0 {
		t.Fatalf("pin 4 after same-mode update = %+v", p)
	}
	// A mode change clears the desired value.
	setDesired(t, pool, org, dev, 4, msg.ModePWM, nil, nil)
	if p := pinByNumber(t, s, org, dev, 4); p.Mode != msg.ModePWM || p.Value != nil {
		t.Fatalf("pin 4 after mode change = %+v", p)
	}
	// A mode change also clears the fail-safe unless a new one is given.
	if p := pinByNumber(t, s, org, dev, 4); p.FailSafe != nil {
		t.Fatalf("fail-safe survived the mode change: %+v", p)
	}
	setDesired(t, pool, org, dev, 4, msg.ModeOutput, nil, ptr(1))
	if p := pinByNumber(t, s, org, dev, 4); p.FailSafe == nil || *p.FailSafe != 1 {
		t.Fatalf("new fail-safe with mode change = %+v", p)
	}
}

func TestReportAndPending(t *testing.T) {
	s, pool, org, dev := setup(t)
	setDesired(t, pool, org, dev, 4, msg.ModeOutput, ptr(1), nil)
	if !pinByNumber(t, s, org, dev, 4).Pending() {
		t.Fatal("unreported desired pin is not pending")
	}
	err := s.Report(ctx, org, dev, msg.State{Pins: []msg.PinState{
		{P: 4, M: msg.ModeOutput, V: 1}, {P: 34, M: msg.ModeADC, V: 2048}}})
	if err != nil {
		t.Fatal(err)
	}
	if p := pinByNumber(t, s, org, dev, 4); p.Pending() {
		t.Fatalf("pin 4 still pending after matching report: %+v", p)
	}
	if p := pinByNumber(t, s, org, dev, 34); p.Pending() || p.ReportedValue == nil || *p.ReportedValue != 2048 {
		t.Fatalf("pin 34 = %+v, want reported 2048 and not pending", p)
	}

	// A snapshot without pin 4 clears its reported state.
	if err := s.Report(ctx, org, dev, msg.State{Pins: []msg.PinState{{P: 34, M: msg.ModeADC, V: 100}}}); err != nil {
		t.Fatal(err)
	}
	if p := pinByNumber(t, s, org, dev, 4); !p.Pending() || p.ReportedMode != "" {
		t.Fatalf("pin 4 after snapshot without it = %+v", p)
	}
	if err := s.ReportValue(ctx, org, dev, 34, 7); err != nil {
		t.Fatal(err)
	}
	if p := pinByNumber(t, s, org, dev, 34); *p.ReportedValue != 7 || p.ReportedMode != msg.ModeADC {
		t.Fatalf("pin 34 after event = %+v", p)
	}
}

func TestPinsOfAnotherOrgAreNotFound(t *testing.T) {
	s, pool, _, dev := setup(t)
	if _, err := pool.Exec(ctx, `INSERT INTO orgs (id, name) VALUES ('other', 'Other')`); err != nil {
		t.Fatal(err)
	}
	err := store.InOrg(ctx, pool, "other", func(tx pgx.Tx) error {
		return pins.SetDesired(ctx, tx, "other", dev, 4, msg.ModeOutput, ptr(1), nil)
	})
	if !errors.Is(err, pins.ErrNotFound) {
		t.Fatalf("SetDesired for another org's device: %v, want ErrNotFound", err)
	}
	if err := s.ReportValue(ctx, "other", dev, 4, 1); !errors.Is(err, pins.ErrNotFound) {
		t.Fatalf("ReportValue for another org's device: %v, want ErrNotFound", err)
	}
	if list, err := s.List(ctx, "other", dev); err != nil || len(list) != 0 {
		t.Fatalf("other org lists %v (err %v), want none", list, err)
	}
}
