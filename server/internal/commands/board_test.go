package commands

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/machiot/machiot/profiles"
	"github.com/machiot/machiot/server/internal/msg"
)

func esp32(t *testing.T) profiles.Profile {
	t.Helper()
	p, err := profiles.Load("esp32-devkit") // i2c on 21/22, max_xfer 128, max_envelope 4096
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// xferArgs is an i2c.xfer at 0x3C with one write op of n bytes.
func xferArgs(n int) string {
	return `{"a":60,"ops":[{"w":"` + strings.Repeat("ab", n) + `"}]}`
}

func TestFits(t *testing.T) {
	p := esp32(t)
	noBus := p
	noBus.Caps = slices.DeleteFunc(slices.Clone(p.Caps), func(c string) bool { return c == "i2c" })
	noBus.I2C = nil
	on := &msg.I2CBus{SDA: 21, SCL: 22, HZ: 400000}
	cases := []struct {
		what      string
		p         profiles.Profile
		bus       *msg.I2CBus
		name, raw string
		ok        bool
	}{
		{"scan, bus on", p, on, "i2c.scan", `{}`, true},
		{"scan, bus off", p, nil, "i2c.scan", `{}`, false},
		{"scan, board without i2c", noBus, on, "i2c.scan", `{}`, false},
		{"xfer at max_xfer", p, on, "i2c.xfer", xferArgs(128), true},
		{"xfer over max_xfer", p, on, "i2c.xfer", xferArgs(129), false},
		{"xfer, bus off", p, nil, "i2c.xfer", xferArgs(1), false},
		{"pin.mode on SDA", p, on, "pin.mode", `{"p":21,"m":"output"}`, false},
		{"pin.read on SCL", p, on, "pin.read", `{"p":22}`, false},
		{"pwm.set on SDA", p, on, "pwm.set", `{"p":21,"duty":10}`, false},
		{"pin.write on SCL", p, on, "pin.write", `{"p":22,"v":1}`, false},
		{"pin.mode on a free pin", p, on, "pin.mode", `{"p":4,"m":"output"}`, true},
		{"pin.mode on 21, bus off", p, nil, "pin.mode", `{"p":21,"m":"output"}`, true},
		{"ping", noBus, nil, "ping", `{}`, true},
	}
	for _, c := range cases {
		a, _, err := validate(c.name, json.RawMessage(c.raw))
		if err != nil {
			t.Fatalf("%s: validate: %v", c.what, err)
		}
		err = fits(c.p, c.bus, c.name, a)
		if c.ok && err != nil {
			t.Errorf("%s: %v, want nil", c.what, err)
		}
		if !c.ok && !errors.Is(err, ErrDevice) {
			t.Errorf("%s: %v, want ErrDevice", c.what, err)
		}
	}
	a, _, _ := validate("pin.mode", json.RawMessage(`{"p":21,"m":"output"}`))
	if err := fits(p, on, "pin.mode", a); err == nil || !strings.Contains(err.Error(), "pin 21 is used by the I2C bus") {
		t.Errorf("bus pin message = %v", err)
	}
}

func TestFitsEnvelope(t *testing.T) {
	c := Command{ID: "01JAAAAAAAAAAAAAAAAAAAAAAA", Name: "ping", Args: json.RawMessage(`{}`), Exp: time.Unix(1731052800, 0)}
	if err := fitsEnvelope(c, 4096); err != nil {
		t.Fatalf("ping in 4096: %v", err)
	}
	err := fitsEnvelope(c, 60)
	if !errors.Is(err, ErrDevice) || !strings.Contains(err.Error(), "max_envelope") {
		t.Fatalf("ping in 60 bytes: %v, want ErrDevice naming max_envelope", err)
	}
}
