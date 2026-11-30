package hd44780

import (
	"encoding/hex"
	"encoding/json"
	"math"
	"strings"
	"testing"

	"github.com/machiot/machiot/server/internal/msg"
)

func decode(t *testing.T, b json.RawMessage) msg.I2CXfer {
	t.Helper()
	var x msg.I2CXfer
	if err := json.Unmarshal(b, &x); err != nil {
		t.Fatal(err)
	}
	return x
}

func must(b json.RawMessage, err error) json.RawMessage {
	if err != nil {
		panic(err)
	}
	return b
}

func second(_ json.RawMessage, err error) error { return err }

// spaces is the hex of n spaces written with RS 1, backlight on.
func spaces(n int) string { return strings.Repeat("292D29090D09", n) }

func TestLineGolden(t *testing.T) {
	x := decode(t, must(Command(0x27, []string{"A", "", "é"}, false, true, 128)))
	if *x.A != 0x27 || len(x.Ops) != MaxLines { // no init: one op per row
		t.Fatalf("a=%d ops=%d", *x.A, len(x.Ops))
	}
	// Set address 0x80 (RS 0), then 'A' 0x41 (RS 1), then 19 spaces; each
	// nibble EN low, high, low, backlight on.
	if got, want := *x.Ops[0].W, "888C88080C08494D49191D19"+spaces(19); got != want {
		t.Fatalf("line 0 = %s", got)
	}
	if got, want := *x.Ops[1].W, "C8CCC8080C08"+spaces(20); got != want { // a blank row is rewritten as spaces
		t.Fatalf("line 1 = %s", got)
	}
	if got := *x.Ops[2].W; !strings.HasPrefix(got, "989C98484C48393D39F9FDF9") { // row 2 at 0x14, '?' 0x3F
		t.Fatalf("line 2 = %s", got)
	}
}

func TestBacklightOff(t *testing.T) {
	x := decode(t, must(Command(0x27, []string{"A"}, true, false, 128)))
	for i, o := range x.Ops {
		b, _ := hex.DecodeString(*o.W)
		for _, c := range b {
			if c&bl != 0 {
				t.Fatalf("op %d sets the backlight bit: %s", i, *o.W)
			}
		}
	}
	if !IsInit(x.Ops[0]) {
		t.Fatal("an init with the backlight off is not recognised")
	}
	if got := *decode(t, must(Backlight(0x27, false))).Ops[0].W; got != "00" {
		t.Fatalf("backlight off = %s", got)
	}
	if got := *decode(t, must(Backlight(0x27, true))).Ops[0].W; got != "08" {
		t.Fatalf("backlight on = %s", got)
	}
}

func TestInitSequence(t *testing.T) {
	x := decode(t, must(Command(0x27, nil, true, true, 128)))
	if len(x.Ops) != 4+MaxLines || !IsInit(x.Ops[0]) || IsInit(x.Ops[4]) || !strings.HasPrefix(*x.Ops[2].W, "383C38") ||
		!strings.HasPrefix(*x.Ops[3].W, "383C38282C28") || strings.Trim(*x.Ops[1].W, "08") != "" {
		t.Fatalf("init = %+v", x.Ops)
	}
	// 4-bit from here: 0x28, 0x0C, 0x06, 0x01, then idle.
	if got := (*x.Ops[3].W)[12:60]; got != "282C28888C88080C08C8CCC8080C08686C68080C08181C18" {
		t.Fatalf("commands = %s", got)
	}
}

// A full 20×4 text with init is one command that passes the protocol checks
// and fits the smallest envelope (esp8266-nodemcu: max_xfer 128, max_envelope 2048).
func TestFullScreenFits(t *testing.T) {
	lines := []string{strings.Repeat("~", MaxChars), strings.Repeat("x", MaxChars), strings.Repeat("y", MaxChars), strings.Repeat("z", MaxChars)}
	b := must(Command(0x27, lines, true, true, 128))
	if err := decode(t, b).Check(128); err != nil {
		t.Fatal(err)
	}
	e, _ := msg.WithBody(msg.Envelope{V: msg.Version, ID: strings.Repeat("0", 26), T: msg.TypeCmd,
		TS: 9999999999, Seq: math.MaxUint64, Exp: 9999999999}, msg.Cmd{N: "i2c.xfer", A: b})
	env, _ := json.Marshal(e)
	if len(env) > 2048 {
		t.Fatalf("envelope is %d bytes, over 2048", len(env))
	}
}

func TestRefuses(t *testing.T) {
	for name, err := range map[string]error{
		"five lines": second(Command(0x27, make([]string, 5), false, true, 128)),
		"long line":  second(Command(0x27, []string{strings.Repeat("a", MaxChars+1)}, false, true, 128)),
		"max_xfer":   second(Command(0x27, nil, false, true, MinXfer-1)),
	} {
		if err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
