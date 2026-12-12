package ads1115

import (
	"encoding/binary"
	"fmt"

	"github.com/machiot/machiot/server/internal/i2c"
	"github.com/machiot/machiot/server/internal/msg"
)

var FullScale = [6]float64{6.144, 4.096, 2.048, 1.024, 0.512, 0.256}

type Driver struct{}

func w(h string) msg.I2COp { return msg.I2COp{W: &h} }
func n(v int) *int         { return &v }

func (Driver) Job(addr int, s i2c.Settings) []msg.I2COp {
	ops := make([]msg.I2COp, 0, 16)
	for ch := range 4 {
		hi := 0x80 | (4+ch)<<4 | s.Range<<1 | 1
		ops = append(ops, w(fmt.Sprintf("01%02XE3", hi)), msg.I2COp{D: n(2)}, w("00"), msg.I2COp{R: n(2)})
	}
	return ops
}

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
