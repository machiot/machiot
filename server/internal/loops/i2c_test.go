package loops_test

import (
	"errors"
	"testing"

	"github.com/machiot/machiot/profiles"
	"github.com/machiot/machiot/server/internal/loops"
	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/pins"
)

// i2cLoop switches DOUT 4 on an ADS1115 reading (address 0x48, conversion register 0).
const i2cLoop = `{"nodes":[
	{"id":"adc","type":"I2C_RD","params":{"addr":72,"format":"s16be"}},
	{"id":"hot","type":"HYST","params":{"lo":100,"hi":200}},
	{"id":"relay","type":"DOUT","params":{"pin":4}}],
	"wires":[{"from":"adc","to":"hot","port":0},{"from":"hot","to":"relay","port":0}]}`

func TestLoopI2cNeedsTheBus(t *testing.T) {
	r := setup(t)
	prof, err := profiles.Load("esp32-devkit")
	if err != nil {
		t.Fatal(err)
	}
	for _, try := range []func() error{
		func() error { _, err := r.svc.Check(ctx, r.org, r.dev, graph(t, i2cLoop)); return err },
		func() error { _, err := r.svc.Save(ctx, r.org, r.dev, graph(t, i2cLoop), "user:u"); return err },
	} {
		var es loops.Errors
		if err := try(); !errors.As(err, &es) || len(es) != 1 || es[0].Node != "adc" || es[0].Reason != "bus_off" ||
			es[0].Msg != "turn the device's I2C bus on first (I2C tab)" {
			t.Fatalf("bus off: %v, want one bus_off on adc", err)
		}
	}
	if _, err := pins.NewService(r.pool).PutBus(ctx, r.org, r.dev, prof, msg.I2CBus{SDA: 21, SCL: 22, HZ: 100000}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.Save(ctx, r.org, r.dev, graph(t, i2cLoop), "user:u"); err != nil {
		t.Fatalf("bus on: %v", err)
	}
}

func TestBusStaysOnUnderAnI2cLoop(t *testing.T) {
	r := setup(t)
	bus := pins.NewService(r.pool)
	prof, err := profiles.Load("esp32-devkit")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bus.PutBus(ctx, r.org, r.dev, prof, msg.I2CBus{SDA: 21, SCL: 22, HZ: 100000}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.Save(ctx, r.org, r.dev, graph(t, i2cLoop), "user:u"); err != nil {
		t.Fatal(err)
	}
	if _, err := bus.DeleteBus(ctx, r.org, r.dev); !errors.Is(err, pins.ErrBusInvalid) {
		t.Fatalf("bus off under an I2C loop: %v, want ErrBusInvalid", err)
	}
	if _, err := r.svc.Save(ctx, r.org, r.dev, graph(t, golden), "user:u"); err != nil { // the upsert clears the flag
		t.Fatal(err)
	}
	if _, err := bus.DeleteBus(ctx, r.org, r.dev); err != nil {
		t.Fatalf("bus off under a pin loop: %v", err)
	}
}
