package profiles

import "testing"

func TestEmbeddedProfilesLoad(t *testing.T) {
	ids := IDs()
	if len(ids) < 2 {
		t.Fatalf("want at least 2 embedded profiles, got %v", ids)
	}
	for _, id := range ids {
		if _, err := Load(id); err != nil {
			t.Errorf("%s: %v", id, err)
		}
	}
}

func TestLoadUnknown(t *testing.T) {
	if _, err := Load("no-such-board"); err == nil {
		t.Fatal("want error for unknown profile")
	}
}

func TestESP32PinSafety(t *testing.T) {
	p, err := Load("esp32-devkit")
	if err != nil {
		t.Fatal(err)
	}
	if pin, _ := p.Pin(6); pin.Reserved == "" {
		t.Error("GPIO6 must be reserved (SPI flash)")
	}
	pin34, ok := p.Pin(34)
	if !ok || !pin34.InputOnly || !pin34.Allows("adc") || pin34.Allows("output") {
		t.Errorf("GPIO34 must be input-only with adc: %+v", pin34)
	}
	if pin2, _ := p.Pin(2); !pin2.Allows("output") || !pin2.Allows("pwm") {
		t.Errorf("GPIO2 must allow output and pwm: %+v", pin2)
	}
	if _, ok := p.Pin(99); ok {
		t.Error("pin 99 must not exist")
	}
}

func TestProfileRAM(t *testing.T) {
	for id, want := range map[string]int{"esp32-devkit": 327680, "esp8266-nodemcu": 81920} {
		p, err := Load(id)
		if err != nil {
			t.Fatal(err)
		}
		if p.RAM != want {
			t.Errorf("%s: ram = %d, want %d", id, p.RAM, want)
		}
		p.RAM = 0
		if err := p.Validate(); err == nil {
			t.Errorf("%s: ram 0 passed Validate", id)
		}
	}
}

func TestI2CAllows(t *testing.T) {
	esp32, err := Load("esp32-devkit")
	if err != nil {
		t.Fatal(err)
	}
	nodemcu, err := Load("esp8266-nodemcu")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name         string
		b            *I2C
		sda, scl, hz int
		want         bool
	}{
		{"esp32 default pair, fast", esp32.I2C, 21, 22, 400000, true},
		{"esp32 standard speed", esp32.I2C, 21, 22, 100000, true},
		{"pair swapped", esp32.I2C, 22, 21, 400000, false},
		{"speed not listed", esp32.I2C, 21, 22, 1000000, false},
		{"nodemcu D2/D1", nodemcu.I2C, 4, 5, 100000, true},
		{"no bus", nil, 21, 22, 100000, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.b.Allows(tt.sda, tt.scl, tt.hz); got != tt.want {
				t.Fatalf("Allows(%d, %d, %d) = %t, want %t", tt.sda, tt.scl, tt.hz, got, tt.want)
			}
		})
	}
	if esp32.I2C.MaxXfer != 128 || nodemcu.I2C.MaxXfer != 128 {
		t.Fatalf("max_xfer = %d, %d, want 128 (the Wire buffer)", esp32.I2C.MaxXfer, nodemcu.I2C.MaxXfer)
	}
}

func TestValidateRejects(t *testing.T) {
	base := func() Profile {
		return Profile{ID: "x", RAM: 1, Caps: []string{"gpio"}, Pins: []Pin{{P: 1, Modes: []string{"input"}}}}
	}
	withBus := func(p *Profile) {
		p.Caps = append(p.Caps, "i2c")
		bus := []string{"output", "input_pullup"}
		p.Pins = append(p.Pins, Pin{P: 21, Modes: bus}, Pin{P: 22, Modes: bus})
		p.I2C = &I2C{Pins: []I2CPins{{SDA: 21, SCL: 22}}, HZ: []int{100000}, MaxXfer: 128}
	}
	tests := []struct {
		name string
		edit func(*Profile)
	}{
		{"duplicate pin", func(p *Profile) { p.Pins = append(p.Pins, Pin{P: 1}) }},
		{"reserved pin with modes", func(p *Profile) { p.Pins[0].Reserved = "flash" }},
		{"unknown mode", func(p *Profile) { p.Pins[0].Modes = []string{"laser"} }},
		{"input-only pin allows output", func(p *Profile) { p.Pins[0].InputOnly = true; p.Pins[0].Modes = []string{"output"} }},
		{"adc mode without adc cap", func(p *Profile) { p.Pins[0].Modes = []string{"adc"} }},
		{"pwm mode without pwm cap", func(p *Profile) { p.Pins[0].Modes = []string{"pwm"} }},
		{"adc max inconsistent", func(p *Profile) { p.Caps = append(p.Caps, "adc"); p.ADC = ADC{Bits: 10, Max: 4095} }},
		{"pwm freq range empty", func(p *Profile) { p.Caps = append(p.Caps, "pwm"); p.PWM = PWM{FreqMin: 100, FreqMax: 10} }},
		{"task bounds inverted", func(p *Profile) { p.Limits.Tasks = map[string]Bounds{"t": {MinMS: 10, MaxMS: 5}} }},
		{"i2c cap without block", func(p *Profile) { p.Caps = append(p.Caps, "i2c") }},
		{"i2c block without cap", func(p *Profile) { withBus(p); p.Caps = p.Caps[:1] }},
		{"i2c pin without output", func(p *Profile) { withBus(p); p.I2C.Pins[0].SDA = 1 }},
		{"i2c pin not in profile", func(p *Profile) { withBus(p); p.I2C.Pins[0].SCL = 99 }},
		{"i2c pair on one pin", func(p *Profile) { withBus(p); p.I2C.Pins[0].SCL = 21 }},
		{"i2c without pairs", func(p *Profile) { withBus(p); p.I2C.Pins = nil }},
		{"i2c without speeds", func(p *Profile) { withBus(p); p.I2C.HZ = nil }},
		{"i2c zero speed", func(p *Profile) { withBus(p); p.I2C.HZ = []int{0} }},
		{"i2c max_xfer zero", func(p *Profile) { withBus(p); p.I2C.MaxXfer = 0 }},
		{"i2c max_xfer over 255", func(p *Profile) { withBus(p); p.I2C.MaxXfer = 256 }},
	}
	if err := base().Validate(); err != nil {
		t.Fatalf("base profile must be valid: %v", err)
	}
	bus := base()
	withBus(&bus)
	if err := bus.Validate(); err != nil {
		t.Fatalf("base profile with a bus must be valid: %v", err)
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := base()
			tt.edit(&p)
			if err := p.Validate(); err == nil {
				t.Fatal("want validation error")
			}
		})
	}
}

func TestLoopCapAndTask(t *testing.T) {
	for _, id := range IDs() {
		p, err := Load(id)
		if err != nil {
			t.Fatal(err)
		}
		if !p.HasCap("loop") {
			t.Errorf("%s: no loop capability", id)
		}
		if got := p.Limits.Tasks["loop"]; got != (Bounds{MinMS: 10, MaxMS: 1000}) {
			t.Errorf("%s: limits.tasks.loop = %+v, want 10..1000", id, got)
		}
	}
}
