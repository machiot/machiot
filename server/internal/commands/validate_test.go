package commands

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/machiot/machiot/server/internal/config"
)

func TestValidate(t *testing.T) {
	cases := []struct {
		name, args string
		err        string // substring of the error; "" means valid
	}{
		{"ping", "", ""},
		{"reboot", "{}", ""},
		{"pin.read", `{"p":34}`, ""},
		{"pin.write", `{"p":4,"v":1}`, ""},
		{"pin.mode", `{"p":4,"m":"output","fs":0}`, ""},
		{"pwm.set", `{"p":5,"duty":500,"freq":1000}`, ""},
		{"config.set", `{"k":"inputs.debounce","v":30}`, ""},
		{"nope", "{}", `unknown command "nope"`},
		{"ota.start", "{}", "OTA rollouts"},
		{"loop.put", `{"b":"TFAB"}`, `unknown command "loop.put"`},
		{"loop.mode", `{"m":"loop"}`, `unknown command "loop.mode"`},
		{"loop.param", `{"i":0,"v":1}`, "loop.param is sent only by the loop service"},
		{"loop.in", `{"i":0,"v":1,"ok":1}`, "loop.in is sent only by the loop service"},
		{"ping", "[]", "JSON object"},
		{"reboot", `{"x":1}`, `unknown argument "x"`},
		{"pin.write", `{"p":4,"V":1}`, `unknown argument "V"`},
		{"pin.write", `{"p":4}`, `missing argument "v"`},
		{"pin.write", `{"p":null,"v":1}`, `argument "p" is null`},
		{"pin.write", `{"p":"4","v":1}`, "arguments"},
		{"pin.write", `{"p":-1,"v":1}`, "pin"},
		{"pin.write", `{"p":2147483648,"v":1}`, "pin"},
		{"pin.write", `{"p":4,"v":2}`, "0 or 1"},
		{"pin.mode", `{"p":4,"m":"Output"}`, `mode "Output"`},
		{"pin.mode", `{"p":4,"m":"output","fs":3}`, "0 or 1"},
		{"pwm.set", `{"p":5,"duty":1001}`, "duty"},
		{"pwm.set", `{"p":5,"duty":10,"freq":0}`, "freq"},
		{"config.set", `{"k":"","v":1}`, "key"},
		{"i2c.scan", "", ""},
		{"i2c.scan", `{"a":60}`, `unknown argument "a"`},
		{"i2c.xfer", `{"a":60,"ops":[{"w":"00AE"}]}`, ""},
		{"i2c.xfer", `{"a":118,"ops":[{"w":"D0"},{"r":1}]}`, ""},
		{"i2c.xfer", `{"ops":[{"r":1}]}`, `missing argument "a"`},
		{"i2c.xfer", `{"a":60}`, `missing argument "ops"`},
		{"i2c.xfer", `{"a":60,"ops":[{"r":1}],"stop":1}`, `unknown argument "stop"`},
		{"i2c.xfer", `{"a":7,"ops":[{"r":1}]}`, "address"},
		{"i2c.xfer", `{"a":60,"ops":[]}`, "ops must hold"},
		{"i2c.xfer", `{"a":60,"ops":[{"w":"0AE"}]}`, "op 0"},
		{"i2c.xfer", `{"a":60,"ops":[{"r":1},{"W":"00"}]}`, "op 1"},
		{"i2c.xfer", `{"a":60,"ops":[{"r":256}]}`, "op 0"},
		{"i2c.xfer", `{"a":60,"ops":[{"r":255},{"r":255},{"r":3}]}`, "512"},
		{"i2c.xfer", `{"a":60,"ops":[1]}`, "arguments"},
	}
	for _, c := range cases {
		_, _, err := validate(c.name, json.RawMessage(c.args))
		switch {
		case c.err == "" && err != nil:
			t.Errorf("%s %s: unexpected error %v", c.name, c.args, err)
		case c.err != "" && (!errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), c.err)):
			t.Errorf("%s %s: error %v, want ErrInvalid containing %q", c.name, c.args, err, c.err)
		}
	}
}

func TestValidateDefaultsToEmptyObject(t *testing.T) {
	a, raw, err := validate("pin.write", json.RawMessage(`{"p":4,"v":1}`))
	if err != nil || a.P != 4 || string(raw) != `{"p":4,"v":1}` {
		t.Fatalf("args %+v, raw %s, err %v", a, raw, err)
	}
	if _, raw, _ := validate("ping", nil); string(raw) != "{}" {
		t.Fatalf("empty arguments stored as %s, want {}", raw)
	}
}

// i2c.* expire after 10 s by default and may not live longer.
func TestTTL(t *testing.T) {
	s := NewService(nil, config.Commands{DefaultTTL: time.Hour, MaxTTL: 24 * time.Hour})
	cases := []struct {
		name    string
		in, out time.Duration
		ok      bool
	}{
		{"ping", 0, time.Hour, true},
		{"ping", 2 * time.Hour, 2 * time.Hour, true},
		{"ping", 25 * time.Hour, 0, false},
		{"i2c.scan", 0, 10 * time.Second, true},
		{"i2c.xfer", 5 * time.Second, 5 * time.Second, true},
		{"i2c.xfer", 11 * time.Second, 0, false},
		{"i2c.scan", 500 * time.Millisecond, 0, false},
	}
	for _, c := range cases {
		got, err := s.ttl(c.name, c.in)
		if c.ok && (err != nil || got != c.out) {
			t.Errorf("ttl(%s, %s) = %s, %v; want %s", c.name, c.in, got, err, c.out)
		}
		if !c.ok && !errors.Is(err, ErrInvalid) {
			t.Errorf("ttl(%s, %s) = %s, %v; want ErrInvalid", c.name, c.in, got, err)
		}
	}
}
