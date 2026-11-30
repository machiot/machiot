// Package ads1115 builds the stream job of an ADS1115 4-channel 16-bit ADC
// and decodes its samples. It is pure: it sends
// nothing. The one-shot Read on the dashboard keeps its own command.
package ads1115

import (
	"encoding/binary"
	"fmt"

	"github.com/machiot/machiot/server/internal/i2c"
	"github.com/machiot/machiot/server/internal/msg"
)

// FullScale is the full-scale voltage of each PGA code (the "range" 0-5).
var FullScale = [6]float64{6.144, 4.096, 2.048, 1.024, 0.512, 0.256}

// Driver is the ADS1115 i2c.Streamer.
type Driver struct{}

func w(h string) msg.I2COp { return msg.I2COp{W: &h} }
func n(v int) *int         { return &v }

// Job converts and reads A0-A3 in turn. For each channel it writes the config
// register (a single-shot conversion of that channel against GND at s.Range,
// 860 SPS, comparator off), waits 2 ms (a conversion takes 1.2 ms at 860 SPS),
// points at the conversion register and reads 2 bytes. That is 16 ops, 8 ms
// of waits and 8 read bytes.
func (Driver) Job(addr int, s i2c.Settings) []msg.I2COp {
	ops := make([]msg.I2COp, 0, 16)
	for ch := range 4 {
		hi := 0x80 | (4+ch)<<4 | s.Range<<1 | 1
		ops = append(ops, w(fmt.Sprintf("01%02XE3", hi)), msg.I2COp{D: n(2)}, w("00"), msg.I2COp{R: n(2)})
	}
	return ops
}

// Decode turns the four big-endian conversion results into volts under
// ads1115.0x<addr>.a0 … a3.
func (Driver) Decode(addr int, s i2c.Settings, reads [][]byte) (map[string]float64, error) {
	if s.Range < 0 || s.Range >= len(FullScale) {
		return nil, fmt.Errorf("ads1115: range %d is not 0-5", s.Range)
	}
	if len(reads) != 4 {
		return nil, fmt.Errorf("ads1115: %d reads, want 4", len(reads))
	}
	out := make(map[string]float64, 4)
	for ch, b := range reads {
		if len(b) != 2 {
			return nil, fmt.Errorf("ads1115: read %d has %d bytes, want 2", ch, len(b))
		}
		raw := int16(binary.BigEndian.Uint16(b))
		out[fmt.Sprintf("ads1115.0x%02X.a%d", addr, ch)] = float64(raw) * FullScale[s.Range] / 32768
	}
	return out, nil
}
