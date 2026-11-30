// Package profiles embeds and validates board profiles. The same JSON files
// are compiled into the firmware, so both sides enforce identical pin safety.
package profiles

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"slices"
	"strings"
)

//go:embed *.json
var files embed.FS

// Profile describes one board (docs/firmware/porting-a-board.md).
type Profile struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	MCU     string   `json:"mcu"`
	HAL     string   `json:"hal"`
	RAM     int      `json:"ram"` // data RAM in bytes; alerts compare free heap with it
	Caps    []string `json:"caps"`
	Network []string `json:"network"`
	ADC     ADC      `json:"adc"`
	PWM     PWM      `json:"pwm"`
	Pins    []Pin    `json:"pins"`
	I2C     *I2C     `json:"i2c,omitempty"` // present exactly when Caps lists "i2c"
	Limits  Limits   `json:"limits"`
}

// ADC describes the analog input range.
type ADC struct {
	Bits int `json:"bits"`
	Max  int `json:"max"`
}

// PWM describes the allowed PWM frequency range in Hz.
type PWM struct {
	FreqMin int `json:"freq_min"`
	FreqMax int `json:"freq_max"`
}

// I2C describes the board's one I²C bus (capability i2c).
type I2C struct {
	Pins    []I2CPins `json:"pins"`     // allowed SDA/SCL pairs; the first is the default
	HZ      []int     `json:"hz"`       // allowed bus speeds
	MaxXfer int       `json:"max_xfer"` // most bytes in one write or read op (the Wire buffer)
}

// I2CPins is one allowed SDA/SCL pair.
type I2CPins struct {
	SDA int `json:"sda"`
	SCL int `json:"scl"`
}

// Allows reports whether the bus may run on this pair at this speed. A board
// without a bus (nil) allows nothing.
func (b *I2C) Allows(sda, scl, hz int) bool {
	return b != nil && slices.Contains(b.Pins, I2CPins{SDA: sda, SCL: scl}) && slices.Contains(b.HZ, hz)
}

// Pin is one physical pin. A pin with no Modes cannot be used.
type Pin struct {
	P         int      `json:"p"`
	Label     string   `json:"label"`
	Modes     []string `json:"modes"`
	Reserved  string   `json:"reserved"`
	InputOnly bool     `json:"input_only"`
}

// Limits are bounds enforced by both server and firmware.
type Limits struct {
	MaxEnvelope int               `json:"max_envelope"`
	Tasks       map[string]Bounds `json:"tasks"`
}

// Bounds is an allowed task period range in milliseconds.
type Bounds struct {
	MinMS int `json:"min_ms"`
	MaxMS int `json:"max_ms"`
}

var knownModes = map[string]bool{
	"input": true, "input_pullup": true, "input_pulldown": true,
	"output": true, "adc": true, "pwm": true,
}

// Load returns the embedded profile with the given ID, validated.
func Load(id string) (Profile, error) {
	data, err := files.ReadFile(id + ".json")
	if err != nil {
		return Profile{}, fmt.Errorf("unknown board profile %q", id)
	}
	var p Profile
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return Profile{}, fmt.Errorf("profile %q: %w", id, err)
	}
	if p.ID != id {
		return Profile{}, fmt.Errorf("profile %q: id field is %q", id, p.ID)
	}
	return p, p.Validate()
}

// IDs lists the embedded profile IDs in sorted order.
func IDs() []string {
	names, _ := fs.Glob(files, "*.json")
	for i, n := range names {
		names[i] = strings.TrimSuffix(n, ".json")
	}
	return names
}

// Pin returns the pin with number n.
func (p Profile) Pin(n int) (Pin, bool) {
	for _, pin := range p.Pins {
		if pin.P == n {
			return pin, true
		}
	}
	return Pin{}, false
}

// HasCap reports whether the board has capability c.
func (p Profile) HasCap(c string) bool { return slices.Contains(p.Caps, c) }

// Allows reports whether the pin may be put in the given mode.
func (pin Pin) Allows(mode string) bool { return slices.Contains(pin.Modes, mode) }

// validateI2C checks the i2c block: both pins of every pair can be driven and
// pulled up, so neither is reserved or input-only.
func (p Profile) validateI2C() error {
	if p.HasCap("i2c") != (p.I2C != nil) {
		return fmt.Errorf("%s: the i2c block and the i2c capability go together", p.ID)
	}
	b := p.I2C
	if b == nil {
		return nil
	}
	if len(b.Pins) == 0 || len(b.HZ) == 0 || b.MaxXfer < 1 || b.MaxXfer > 255 {
		return fmt.Errorf("%s: i2c needs pins, hz and max_xfer 1-255", p.ID)
	}
	for _, hz := range b.HZ {
		if hz < 1 {
			return fmt.Errorf("%s: i2c speed %d", p.ID, hz)
		}
	}
	for _, pair := range b.Pins {
		if pair.SDA == pair.SCL {
			return fmt.Errorf("%s: i2c pair uses pin %d twice", p.ID, pair.SDA)
		}
		for _, n := range []int{pair.SDA, pair.SCL} {
			pin, ok := p.Pin(n)
			if !ok || !pin.Allows("output") || !pin.Allows("input_pullup") {
				return fmt.Errorf("%s: i2c pin %d needs modes output and input_pullup", p.ID, n)
			}
		}
	}
	return nil
}

// Validate checks the profile for internal consistency.
func (p Profile) Validate() error {
	if p.RAM < 1 {
		return fmt.Errorf("%s: ram must be the board's data RAM in bytes", p.ID)
	}
	seen := map[int]bool{}
	for _, pin := range p.Pins {
		if seen[pin.P] {
			return fmt.Errorf("%s: pin %d listed twice", p.ID, pin.P)
		}
		seen[pin.P] = true
		if pin.Reserved != "" && len(pin.Modes) > 0 {
			return fmt.Errorf("%s: reserved pin %d must not list modes", p.ID, pin.P)
		}
		for _, m := range pin.Modes {
			switch {
			case !knownModes[m]:
				return fmt.Errorf("%s: pin %d: unknown mode %q", p.ID, pin.P, m)
			case pin.InputOnly && (m == "output" || m == "pwm"):
				return fmt.Errorf("%s: input-only pin %d allows %q", p.ID, pin.P, m)
			case m == "adc" && !p.HasCap("adc"), m == "pwm" && !p.HasCap("pwm"):
				return fmt.Errorf("%s: pin %d mode %q needs capability %q", p.ID, pin.P, m, m)
			}
		}
	}
	if p.HasCap("adc") && p.ADC.Max != 1<<p.ADC.Bits-1 {
		return fmt.Errorf("%s: adc.max must be 2^bits-1", p.ID)
	}
	if p.HasCap("pwm") && (p.PWM.FreqMin < 1 || p.PWM.FreqMin > p.PWM.FreqMax) {
		return fmt.Errorf("%s: invalid pwm frequency range", p.ID)
	}
	if err := p.validateI2C(); err != nil {
		return err
	}
	for name, b := range p.Limits.Tasks {
		if b.MinMS < 1 || b.MinMS > b.MaxMS {
			return fmt.Errorf("%s: task %q: invalid period bounds", p.ID, name)
		}
	}
	return nil
}
