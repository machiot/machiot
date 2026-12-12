package ssd1306

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"github.com/machiot/machiot/server/internal/msg"
)

const (
	MaxLines  = 8
	MaxChars  = 21
	FrameSize = 1024
	MinXfer   = 26
	width     = 128
	pageCount = 8
	cell      = 6
)

const initHex = "00" + "AE" + "D580" + "A83F" + "D300" + "40" + "8D14" + "2000" +
	"A1" + "C8" + "DA12" + "81CF" + "D9F1" + "DB40" + "A4" + "A6" + "AF"

func Init() []msg.I2COp {
	s := initHex
	return []msg.I2COp{{W: &s}}
}

func IsInit(op msg.I2COp) bool { return op.W != nil && strings.EqualFold(*op.W, initHex) }

func Render(lines []string) ([FrameSize]byte, error) {
	var buf [FrameSize]byte
	if len(lines) > MaxLines {
		return buf, fmt.Errorf("at most %d lines, got %d", MaxLines, len(lines))
	}
	for p, line := range lines {
		rs := []rune(line)
		if len(rs) > MaxChars {
			return buf, fmt.Errorf("line %d: at most %d characters, got %d", p, MaxChars, len(rs))
		}
		for i, r := range rs {
			c := byte('?')
			if r >= 0x20 && r <= 0x7E {
				c = byte(r)
			}
			g := Glyph(c)
			copy(buf[p*width+i*cell:], g[:])
		}
	}
	return buf, nil
}

func Pages(buf *[FrameSize]byte, first, last, maxXfer int) []msg.I2COp {
	win := fmt.Sprintf("0021007F22%02X%02X", first, last)
	ops := []msg.I2COp{{W: &win}}
	data := buf[first*width : (last+1)*width]
	for len(data) > 0 {
		n := min(len(data), maxXfer-1)
		s := "40" + strings.ToUpper(hex.EncodeToString(data[:n]))
		ops = append(ops, msg.I2COp{W: &s})
		data = data[n:]
	}
	return ops
}

func Frame(lines []string, maxXfer int) ([]msg.I2COp, error) {
	if maxXfer < MinXfer {
		return nil, fmt.Errorf("max_xfer %d is under %d, the init write", maxXfer, MinXfer)
	}
	buf, err := Render(lines)
	if err != nil {
		return nil, err
	}
	return Pages(&buf, 0, pageCount-1, maxXfer), nil
}

func envelopeSize(args json.RawMessage) int {
	e, _ := msg.WithBody(msg.Envelope{V: msg.Version, ID: strings.Repeat("0", 26), T: msg.TypeCmd,
		TS: 9999999999, Seq: math.MaxUint64, Exp: 9999999999}, msg.Cmd{N: "i2c.xfer", A: args})
	b, _ := json.Marshal(e)
	return len(b)
}

func Commands(addr int, lines []string, init bool, maxXfer, maxEnvelope int) ([]json.RawMessage, error) {
	if maxXfer < MinXfer {
		return nil, fmt.Errorf("max_xfer %d is under %d, the init write", maxXfer, MinXfer)
	}
	buf, err := Render(lines)
	if err != nil {
		return nil, err
	}
	build := func(first, last int) (json.RawMessage, bool) {
		var ops []msg.I2COp
		if init {
			ops = Init()
		}
		ops = append(ops, Pages(&buf, first, last, maxXfer)...)
		b, _ := json.Marshal(msg.I2CXfer{A: &addr, Ops: ops})
		return b, len(ops) <= msg.I2CMaxOps && envelopeSize(b) <= maxEnvelope
	}
	var out []json.RawMessage
	for first := 0; first < pageCount; {
		b, ok := build(first, first)
		if !ok {
			return nil, fmt.Errorf("one display page does not fit a command of %d bytes", maxEnvelope)
		}
		last := first
		for last+1 < pageCount {
			more, ok := build(first, last+1)
			if !ok {
				break
			}
			b, last = more, last+1
		}
		out = append(out, b)
		first = last + 1
	}
	return out, nil
}
