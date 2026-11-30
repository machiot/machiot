// Package hd44780 drives a character LCD (16×2 or 20×4, HD44780) behind a
// PCF8574 I²C backpack through i2c.xfer. It is pure: it builds the command
// arguments and sends nothing.
//
// The backpack's pins are P0 RS, P1 RW, P2 EN, P3 backlight, P4-P7 D4-D7, so
// the LCD runs in 4-bit mode: each byte is two nibbles, each nibble three
// expander writes (EN low, high, low). i2c.xfer has no delay op, so waits are
// expander writes that change nothing: at 400 kHz each takes about 22 µs.
// Contrast is the backpack's potentiometer; nothing here reaches it.
package hd44780

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/machiot/machiot/server/internal/msg"
)

const (
	MaxLines = 4
	MaxChars = 20
	MinXfer  = 6 + MaxChars*6 // a full line op: set the address, then the characters

	rs = 0x01
	en = 0x04
	bl = 0x08 // P3: the backlight
)

// rowAddr is each line's DDRAM address (20×4 layout; a 16×2 shows the first
// 16 characters of the first two, and rows 2-3 land off screen).
var rowAddr = [MaxLines]byte{0x00, 0x40, 0x14, 0x54}

// lcd builds writes with the backlight bit held at light.
type lcd struct{ light byte }

func (l lcd) nibble(b []byte, n, flags byte) []byte {
	d := n<<4 | flags | l.light
	return append(b, d, d|en, d)
}

func (l lcd) put(b []byte, v, flags byte) []byte {
	return l.nibble(l.nibble(b, v>>4, flags), v&0x0F, flags)
}

// wait pads b with idle writes up to n bytes.
func (l lcd) wait(b []byte, n int) []byte {
	for len(b) < n {
		b = append(b, l.light)
	}
	return b
}

func op(b []byte) msg.I2COp {
	s := fmt.Sprintf("%X", b)
	return msg.I2COp{W: &s}
}

// initOps resets the LCD into 4-bit mode from any state (the datasheet's
// "initializing by instruction"), then 2 lines, display on, cursor off,
// left-to-right, clear. Every op is MinXfer bytes or fewer.
func (l lcd) initOps() []msg.I2COp {
	last := l.nibble(l.nibble(nil, 0x3, 0), 0x2, 0) // 8-bit, then 4-bit
	for _, c := range []byte{0x28, 0x0C, 0x06, 0x01} {
		last = l.put(last, c, 0)
	}
	return []msg.I2COp{
		op(l.wait(l.nibble(nil, 0x3, 0), MinXfer)), // 8-bit; then > 4.1 ms across this op and the next
		op(l.wait(nil, MinXfer)),
		op(l.wait(l.nibble(nil, 0x3, 0), 13)), // 8-bit; > 100 µs
		op(l.wait(last, MinXfer)),             // clear needs 1.52 ms: the padding
	}
}

// IsInit reports whether o is the first init write, backlight on or off. An
// ok ack of a command that starts with it marks the LCD inited.
func IsInit(o msg.I2COp) bool {
	if o.W == nil {
		return false
	}
	for _, light := range []byte{bl, 0} {
		if strings.EqualFold(*o.W, *lcd{light}.initOps()[0].W) {
			return true
		}
	}
	return false
}

// Backlight is the one-op i2c.xfer argument that turns the backlight at addr
// on or off. EN stays low, so the LCD ignores the write.
func Backlight(addr int, on bool) (json.RawMessage, error) {
	b := byte(0)
	if on {
		b = bl
	}
	return json.Marshal(msg.I2CXfer{A: &addr, Ops: []msg.I2COp{op([]byte{b})}})
}

// Command returns the one i2c.xfer argument that writes lines to the LCD at
// addr, line i on row i. Every row is rewritten in full, padded with spaces,
// so no clear is needed and the text does not flicker. With init it first
// resets and clears the LCD, for one that lost power or nibble sync.
// Characters outside printable ASCII show '?'.
func Command(addr int, lines []string, init, backlight bool, maxXfer int) (json.RawMessage, error) {
	if maxXfer < MinXfer {
		return nil, fmt.Errorf("max_xfer %d is under %d, one LCD line", maxXfer, MinXfer)
	}
	if len(lines) > MaxLines {
		return nil, fmt.Errorf("at most %d lines, got %d", MaxLines, len(lines))
	}
	l := lcd{}
	if backlight {
		l.light = bl
	}
	var ops []msg.I2COp
	if init {
		ops = l.initOps()
	}
	for i := range MaxLines {
		var runes []rune
		if i < len(lines) {
			runes = []rune(lines[i])
		}
		if len(runes) > MaxChars {
			return nil, fmt.Errorf("line %d: at most %d characters, got %d", i, MaxChars, len(runes))
		}
		b := l.put(nil, 0x80|rowAddr[i], 0)
		for j := range MaxChars {
			c := byte(' ')
			if j < len(runes) {
				c = '?'
				if r := runes[j]; r >= 0x20 && r <= 0x7E {
					c = byte(r)
				}
			}
			b = l.put(b, c, rs)
		}
		ops = append(ops, op(b))
	}
	return json.Marshal(msg.I2CXfer{A: &addr, Ops: ops})
}
