package commands

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/machiot/machiot/server/internal/msg"
)

// maxDuty is the largest pwm.set duty.
const maxDuty = 1000

// ErrInvalid means a command name or its arguments are not valid.
var ErrInvalid = errors.New("invalid command")

// Args holds every command argument (protocol §4); each command uses a subset.
type Args struct {
	P    int             `json:"p"`
	V    json.RawMessage `json:"v"`
	M    msg.Mode        `json:"m"`
	FS   *int            `json:"fs"`
	Duty int             `json:"duty"`
	Freq int             `json:"freq"`
	K    string          `json:"k"`
	A    *int            `json:"a"`
	Ops  []msg.I2COp     `json:"ops"`
}

// argKeys lists each command's required and optional argument keys.
var argKeys = map[string]struct{ req, opt []string }{
	"pin.read":   {req: []string{"p"}},
	"pin.write":  {req: []string{"p", "v"}},
	"pin.mode":   {req: []string{"p", "m"}, opt: []string{"fs"}},
	"pwm.set":    {req: []string{"p", "duty"}, opt: []string{"freq"}},
	"config.set": {req: []string{"k", "v"}},
	"reboot":     {},
	"ping":       {},
	"i2c.scan":   {},
	"i2c.xfer":   {req: []string{"a", "ops"}},
}

// serviceOnly are commands that another service sends, each with checks of
// its own (CreateOTA, the loop service). The generic API refuses them.
var serviceOnly = map[string]string{
	"ota.start":  "OTA rollouts",
	"loop.param": "the loop service",
	"loop.in":    "the loop service",
	"loop.run":   "the loop service",
	"loop.stop":  "the loop service",
	"loop.force": "the loop service",
	"loop.tune":  "the loop service",
}

var modes = []msg.Mode{msg.ModeInput, msg.ModeInputPullup, msg.ModeInputPulldown, msg.ModeOutput, msg.ModeADC, msg.ModePWM}

func invalid(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, a...))
}

// binary decodes a 0-or-1 argument.
func binary(raw json.RawMessage) (int, bool) {
	var v int
	return v, json.Unmarshal(raw, &v) == nil && (v == 0 || v == 1)
}

// validate checks the name, the exact argument keys and the value types and
// ranges. It returns the decoded arguments and the JSON to store.
func validate(name string, raw json.RawMessage) (Args, json.RawMessage, error) {
	keys, ok := argKeys[name]
	if !ok {
		if by, ok := serviceOnly[name]; ok {
			return Args{}, nil, invalid("%s is sent only by %s", name, by)
		}
		return Args{}, nil, invalid("unknown command %q", name)
	}
	if len(raw) == 0 {
		raw = json.RawMessage("{}")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return Args{}, nil, invalid("arguments must be a JSON object")
	}
	for k, v := range fields {
		if !slices.Contains(keys.req, k) && !slices.Contains(keys.opt, k) {
			return Args{}, nil, invalid("unknown argument %q for %s", k, name)
		}
		if string(v) == "null" {
			return Args{}, nil, invalid("argument %q is null", k)
		}
	}
	for _, k := range keys.req {
		if _, ok := fields[k]; !ok {
			return Args{}, nil, invalid("missing argument %q for %s", k, name)
		}
	}
	// Every key is now an exact match, so case-insensitive matching in
	// json.Unmarshal cannot pick up a differently cased key.
	var a Args
	if err := json.Unmarshal(raw, &a); err != nil {
		return Args{}, nil, invalid("arguments: %v", err)
	}
	if slices.Contains(keys.req, "p") && (a.P < 0 || a.P > math.MaxInt32) {
		return Args{}, nil, invalid("pin %d is out of range", a.P)
	}
	switch name {
	case "pin.write":
		if _, ok := binary(a.V); !ok {
			return Args{}, nil, invalid("v must be 0 or 1")
		}
	case "pin.mode":
		if !slices.Contains(modes, a.M) {
			return Args{}, nil, invalid("mode %q is not a pin mode", a.M)
		}
		if a.FS != nil && *a.FS != 0 && *a.FS != 1 {
			return Args{}, nil, invalid("fs must be 0 or 1")
		}
	case "pwm.set":
		if a.Duty < 0 || a.Duty > maxDuty {
			return Args{}, nil, invalid("duty %d is outside 0-%d", a.Duty, maxDuty)
		}
		if _, set := fields["freq"]; set && a.Freq <= 0 {
			return Args{}, nil, invalid("freq must be positive")
		}
	case "config.set":
		if a.K == "" {
			return Args{}, nil, invalid("config key is empty")
		}
	case "i2c.xfer":
		// The board's own max_xfer, its cap and its bus are checked in Create (16c2).
		if err := (msg.I2CXfer{A: a.A, Ops: a.Ops}).Check(msg.I2CMaxXfer); err != nil {
			return Args{}, nil, invalid("%v", err)
		}
	}
	return a, raw, nil
}
