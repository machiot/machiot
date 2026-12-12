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
	MinXfer  = 6 + MaxChars*6

	rs = 0x01
	en = 0x04
	bl = 0x08
)

var rowAddr = [MaxLines]byte{0x00, 0x40, 0x14, 0x54}

type lcd struct{ light byte }

func (l lcd) nibble(b []byte, n, flags byte) []byte {
	d := n<<4 | flags | l.light
	return append(b, d, d|en, d)
}

func (l lcd) put(b []byte, v, flags byte) []byte {
	return l.nibble(l.nibble(b, v>>4, flags), v&0x0F, flags)
}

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

func (l lcd) initOps() []msg.I2COp {
	last := l.nibble(l.nibble(nil, 0x3, 0), 0x2, 0)
	for _, c := range []byte{0x28, 0x0C, 0x06, 0x01} {
		last = l.put(last, c, 0)
	}
	return []msg.I2COp{
		op(l.wait(l.nibble(nil, 0x3, 0), MinXfer)),
		op(l.wait(nil, MinXfer)),
		op(l.wait(l.nibble(nil, 0x3, 0), 13)),
		op(l.wait(last, MinXfer)),
	}
}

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

func Backlight(addr int, on bool) (json.RawMessage, error) {
	b := byte(0)
	if on {
		b = bl
	}
	return json.Marshal(msg.I2CXfer{A: &addr, Ops: []msg.I2COp{op([]byte{b})}})
}

func Command(addr int, lines []string, init, backlight bool, maxXfer int) (json.RawMessage, error) {
	ops, err := screenOps(lines, init, backlight, maxXfer)
	if err != nil {
		return nil, err
	}
	return json.Marshal(msg.I2CXfer{A: &addr, Ops: ops})
}

func Commands(addr int, lines []string, init, backlight bool, maxXfer, maxEnvelope int) ([]json.RawMessage, error) {
	ops, err := screenOps(lines, init, backlight, maxXfer)
	if err != nil {
		return nil, err
	}
	build := func(ops []msg.I2COp) (json.RawMessage, bool) {
		b, _ := json.Marshal(msg.I2CXfer{A: &addr, Ops: ops})
		return b, len(ops) <= msg.I2CMaxOps && msg.CmdEnvelopeSize("i2c.xfer", b) <= maxEnvelope
	}
	var out []json.RawMessage
	for first := 0; first < len(ops); {
		b, ok := build(ops[first : first+1])
		if !ok {
			return nil, fmt.Errorf("one LCD write does not fit a command of %d bytes", maxEnvelope)
		}
		last := first + 1
		for ; last < len(ops); last++ {
			more, ok := build(ops[first : last+1])
			if !ok {
				break
			}
			b = more
		}
		out = append(out, b)
		first = last
	}
	return out, nil
}

func screenOps(lines []string, init, backlight bool, maxXfer int) ([]msg.I2COp, error) {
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
	return ops, nil
}
