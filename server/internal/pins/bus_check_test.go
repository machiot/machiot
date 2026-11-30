package pins

import (
	"errors"
	"testing"

	"github.com/machiot/machiot/profiles"
	"github.com/machiot/machiot/server/internal/msg"
)

func TestCheckBus(t *testing.T) {
	p, err := profiles.Load("esp32-devkit") // pair 21/22 at 100000 or 400000 Hz
	if err != nil {
		t.Fatal(err)
	}
	noBus := p
	noBus.I2C = nil
	cases := []struct {
		what string
		p    profiles.Profile
		want msg.I2CBus
		ok   bool
	}{
		{"default pair, 400 kHz", p, msg.I2CBus{SDA: 21, SCL: 22, HZ: 400000}, true},
		{"default pair, 100 kHz", p, msg.I2CBus{SDA: 21, SCL: 22, HZ: 100000}, true},
		{"swapped pair", p, msg.I2CBus{SDA: 22, SCL: 21, HZ: 400000}, false},
		{"other pins", p, msg.I2CBus{SDA: 4, SCL: 5, HZ: 400000}, false},
		{"speed not listed", p, msg.I2CBus{SDA: 21, SCL: 22, HZ: 1000000}, false},
		{"board without a bus", noBus, msg.I2CBus{SDA: 21, SCL: 22, HZ: 400000}, false},
	}
	for _, c := range cases {
		err := checkBus(c.p, c.want)
		if c.ok && err != nil {
			t.Errorf("%s: %v, want nil", c.what, err)
		}
		if !c.ok && !errors.Is(err, ErrBusInvalid) {
			t.Errorf("%s: %v, want ErrBusInvalid", c.what, err)
		}
	}
}
