package ssd1306

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/machiot/machiot/server/internal/msg"
)

func w(s string) msg.I2COp { return msg.I2COp{W: &s} }

func bytesOf(t *testing.T, op msg.I2COp) []byte {
	t.Helper()
	if op.W == nil {
		t.Fatalf("op %+v is not a write", op)
	}
	b, err := hex.DecodeString(*op.W)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func firstDiff(a, b []byte) int {
	for i := range a {
		if a[i] != b[i] {
			return i
		}
	}
	return -1
}

func TestInit(t *testing.T) {
	ops := Init()
	if len(ops) != 1 || *ops[0].W != "00AED580A83FD300408D142000A1C8DA1281CFD9F1DB40A4A6AF" {
		t.Fatalf("Init() = %+v", ops)
	}
	if n := len(bytesOf(t, ops[0])); n != MinXfer {
		t.Fatalf("init write is %d bytes, want MinXfer %d", n, MinXfer)
	}
	if !IsInit(ops[0]) || !IsInit(w(strings.ToLower(*ops[0].W))) {
		t.Fatal("IsInit misses the init write")
	}
	if IsInit(w("0021007F220007")) || IsInit(msg.I2COp{}) {
		t.Fatal("IsInit matches another op")
	}
}

func TestRenderGolden(t *testing.T) {
	got, err := Render([]string{"AB", "!", "", "", "", "", "", strings.Repeat("~", MaxChars)})
	if err != nil {
		t.Fatal(err)
	}
	var want [FrameSize]byte
	copy(want[0:], []byte{0x7E, 0x11, 0x11, 0x11, 0x7E})   // A; column 5 stays blank
	copy(want[6:], []byte{0x7F, 0x49, 0x49, 0x49, 0x36})   // B
	copy(want[128:], []byte{0x00, 0x00, 0x5F, 0x00, 0x00}) // ! on page 1
	for i := range MaxChars {
		copy(want[7*128+i*6:], []byte{0x08, 0x04, 0x08, 0x10, 0x08}) // ~ across page 7
	}
	if got != want {
		t.Fatalf("Render differs at byte %d", firstDiff(got[:], want[:]))
	}
	other, err := Render([]string{"é\x01"})
	if err != nil {
		t.Fatal(err)
	}
	q := Glyph('?')
	if [5]byte(other[0:5]) != q || [5]byte(other[6:11]) != q {
		t.Fatalf("non-ASCII rendered %x, want ? twice", other[0:11])
	}
	if Glyph(0x7F) != q || Glyph(' ') != [5]byte{} {
		t.Fatal("Glyph range")
	}
}

func TestRenderRejects(t *testing.T) {
	if _, err := Render(make([]string, MaxLines+1)); err == nil {
		t.Fatal("9 lines accepted")
	}
	if _, err := Render([]string{strings.Repeat("x", MaxChars+1)}); err == nil {
		t.Fatal("22 characters accepted")
	}
	if b, err := Render(nil); err != nil || b != [FrameSize]byte{} {
		t.Fatalf("no lines: %v, want a blank frame", err)
	}
}

func TestFrame(t *testing.T) {
	ops, err := Frame([]string{"AB"}, 128)
	if err != nil {
		t.Fatal(err)
	}
	if len(ops) != 10 || *ops[0].W != "0021007F220007" {
		t.Fatalf("Frame = %d ops, first %v; want the window (columns 0-127, pages 0-7) and 9 data writes", len(ops), *ops[0].W)
	}
	if !strings.HasPrefix(*ops[1].W, "407E1111117E007F49494936") {
		t.Fatalf("first data write starts %.30s", *ops[1].W)
	}
	data := 0
	for i, op := range ops[1:] {
		b := bytesOf(t, op)
		if b[0] != 0x40 || len(b) > 128 {
			t.Fatalf("data op %d: control %#x, %d bytes", i, b[0], len(b))
		}
		data += len(b) - 1
	}
	if data != FrameSize {
		t.Fatalf("frame carries %d data bytes, want %d", data, FrameSize)
	}
	a := 60
	if err := (msg.I2CXfer{A: &a, Ops: ops}).Check(128); err != nil {
		t.Fatalf("frame breaks the protocol rules: %v", err)
	}
	if small, err := Frame(nil, 32); err != nil || len(small) != 1+34 { // 1024 bytes in writes of 31
		t.Fatalf("Frame at max_xfer 32 = %d ops, %v; want 35", len(small), err)
	}
	if _, err := Frame(nil, MinXfer-1); err == nil {
		t.Fatal("max_xfer under MinXfer accepted")
	}
}

// split decodes Commands' output, checks every rule a command must meet,
// and returns the data bytes in page order.
func split(t *testing.T, init bool, maxXfer, maxEnvelope int) (int, []byte) {
	t.Helper()
	lines := make([]string, MaxLines)
	for i := range lines {
		lines[i] = strings.Repeat("W", MaxChars)
	}
	out, err := Commands(60, lines, init, maxXfer, maxEnvelope)
	if err != nil {
		t.Fatal(err)
	}
	var data []byte
	next := 0
	for i, raw := range out {
		if n := envelopeSize(raw); n > maxEnvelope {
			t.Fatalf("command %d: envelope %d bytes, over %d", i, n, maxEnvelope)
		}
		var x msg.I2CXfer
		if err := json.Unmarshal(raw, &x); err != nil {
			t.Fatal(err)
		}
		if err := x.Check(maxXfer); err != nil || *x.A != 60 || len(x.Ops) > msg.I2CMaxOps {
			t.Fatalf("command %d breaks the rules: %v (%d ops)", i, err, len(x.Ops))
		}
		ops := x.Ops
		if init {
			if !IsInit(ops[0]) {
				t.Fatalf("command %d does not start with the init write", i)
			}
			ops = ops[1:]
		}
		var first, last int
		if _, err := fmt.Sscanf(*ops[0].W, "0021007F22%02X%02X", &first, &last); err != nil || first != next {
			t.Fatalf("command %d window %s, want pages from %d", i, *ops[0].W, next)
		}
		for _, op := range ops[1:] {
			data = append(data, bytesOf(t, op)[1:]...)
		}
		if len(data) != (last+1)*128 {
			t.Fatalf("command %d ends at byte %d, want page %d's end", i, len(data), last)
		}
		next = last + 1
	}
	if next != 8 {
		t.Fatalf("commands cover pages 0-%d, want 0-7", next-1)
	}
	return len(out), data
}

func TestCommandsFitTheBoard(t *testing.T) {
	want, _ := Render(func() []string {
		l := make([]string, MaxLines)
		for i := range l {
			l[i] = strings.Repeat("W", MaxChars)
		}
		return l
	}())
	for _, c := range []struct {
		name          string
		init          bool
		xfer, env, ns int
	}{
		{"esp32 with init", true, 128, 4096, 1},
		{"esp32", false, 128, 4096, 1},
		{"esp8266 with init", true, 128, 2048, 2},
		{"esp8266", false, 128, 2048, 2},
		{"small writes", true, 32, 4096, 3}, // 3 pages = 13 writes + init + window = 15 ops; 4 pages = 19
	} {
		n, data := split(t, c.init, c.xfer, c.env)
		if n != c.ns {
			t.Errorf("%s: %d commands, want %d", c.name, n, c.ns)
		}
		if string(data) != string(want[:]) {
			t.Errorf("%s: the commands do not carry the frame", c.name)
		}
	}
	one, err := Commands(60, nil, true, 128, 4096)
	if err != nil {
		t.Fatal(err)
	}
	var x msg.I2CXfer
	if json.Unmarshal(one[0], &x) != nil || len(x.Ops) != 11 {
		t.Fatalf("esp32 frame with init = %s, want 11 ops", one[0])
	}
}

func TestCommandsRejects(t *testing.T) {
	if _, err := Commands(60, nil, true, 128, 300); err == nil {
		t.Fatal("an envelope too small for one page accepted")
	}
	if _, err := Commands(60, make([]string, MaxLines+1), false, 128, 4096); err == nil {
		t.Fatal("9 lines accepted")
	}
	if _, err := Commands(60, nil, false, MinXfer-1, 4096); err == nil {
		t.Fatal("max_xfer under MinXfer accepted")
	}
}
