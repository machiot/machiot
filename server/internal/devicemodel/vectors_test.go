package devicemodel

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/machiot/machiot/profiles"
	"github.com/machiot/machiot/server/internal/msg"
)

type vector struct {
	Name  string `json:"name"`
	Board string `json:"board"`
	Given struct {
		Pins      []msg.PinState `json:"pins"`
		OTAActive bool           `json:"ota_active"`
		I2C       *givenI2C      `json:"i2c"`
		Loop      string         `json:"loop"` // "run" or "stop": spec/loop/device-loop.json
	} `json:"given"`
	Now      int64             `json:"now"`
	PadBytes int               `json:"pad_bytes"`
	Steps    []json.RawMessage `json:"steps"`
	Ticks    []int64           `json:"ticks"` // device ms clock; Tick runs at each, connected
	Expect   struct {
		Decode string `json:"decode"`
		Ack    *struct {
			S msg.Status      `json:"s"`
			R msg.Reason      `json:"r"`
			D json.RawMessage `json:"d"`
		} `json:"ack"`
		Pins []msg.PinState `json:"pins"`
		Loop *struct {
			State string `json:"state"`
			R     string `json:"r"`
		} `json:"loop"`
		I2C     json.RawMessage   `json:"i2c"`      // the reported bus after everything
		I2CSent []json.RawMessage `json:"i2c_sent"` // i2c bodies sent during ticks, in order
	} `json:"expect"`
}

// givenI2C is a running bus with simulated chips: decimal address to the hex
// bytes reads return. Its own fields, not an embedded msg.I2CBus, whose
// UnmarshalJSON would be promoted and drop chips.
type givenI2C struct {
	SDA   int               `json:"sda"`
	SCL   int               `json:"scl"`
	HZ    int               `json:"hz"`
	Chips map[string]string `json:"chips"`
}

func TestVectors(t *testing.T) {
	files, err := filepath.Glob("../../../spec/vectors/*.json")
	if err != nil || len(files) == 0 {
		t.Fatalf("no vectors found: %v", err)
	}
	for _, f := range files {
		t.Run(filepath.Base(f), func(t *testing.T) { runVector(t, f) })
	}
}

func runVector(t *testing.T, path string) {
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var v vector
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields() // catches typos in vector files
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("bad vector file: %v", err)
	}
	if len(v.Steps) == 0 {
		t.Fatal("vector has no steps")
	}
	codec := msg.JSONCodec{}

	if v.Expect.Decode != "" {
		_, err := codec.Decode(pad(v.Steps[0], v.PadBytes))
		checkDecode(t, err, v.Expect.Decode)
		return
	}

	prof, err := profiles.Load(v.Board)
	if err != nil {
		t.Fatal(err)
	}
	d := New(prof)
	for _, p := range v.Given.Pins {
		d.SetPin(p)
	}
	d.otaActive = v.Given.OTAActive
	if g := v.Given.I2C; g != nil {
		d.i2c = &msg.I2CBus{SDA: g.SDA, SCL: g.SCL, HZ: g.HZ}
		for addr, data := range g.Chips {
			a, err := strconv.Atoi(addr)
			b, herr := hex.DecodeString(data)
			if err != nil || herr != nil {
				t.Fatalf("bad given.i2c chip %q: %q", addr, data)
			}
			d.SetChip(a, b)
		}
	}
	switch v.Given.Loop {
	case "":
	case msg.LoopRun, msg.LoopStop:
		if err := d.SetLoop(deviceLoop(t)); err != nil {
			t.Fatalf("given.loop: %v", err)
		}
		if v.Given.Loop == msg.LoopStop {
			d.stopLoop()
		}
	default:
		t.Fatalf("bad given.loop %q", v.Given.Loop)
	}

	var ack msg.Ack
	var lastID string
	for i, step := range v.Steps {
		env, err := codec.Decode(pad(step, v.PadBytes))
		if err != nil {
			t.Fatalf("step %d: decode: %v", i, err)
		}
		lastID = env.ID
		if env.T == msg.TypeHello { // a server hello: apply desired as on connection
			r, err := msg.Body[msg.HelloReply](env)
			if err != nil {
				t.Fatalf("step %d: hello: %v", i, err)
			}
			d.Apply(r.Desired)
			continue
		}
		ack = d.Handle(env, v.Now)
	}
	sent := []json.RawMessage{}
	for _, ms := range v.Ticks {
		for _, b := range d.Tick(ms, true) {
			sent = append(sent, mustJSON(b))
		}
	}
	if v.Expect.I2C != nil && !jsonEqual(mustJSON(d.I2C()), v.Expect.I2C) {
		t.Errorf("i2c = %s, want %s", mustJSON(d.I2C()), v.Expect.I2C)
	}
	if v.Expect.I2CSent != nil && !jsonEqual(mustJSON(sent), mustJSON(v.Expect.I2CSent)) {
		t.Errorf("i2c sent = %s, want %s", mustJSON(sent), mustJSON(v.Expect.I2CSent))
	}

	if want := v.Expect.Ack; want != nil {
		if ack.Ref != lastID || ack.S != want.S || ack.R != want.R {
			t.Errorf("ack = {ref:%s s:%s r:%s}, want {ref:%s s:%s r:%s}", ack.Ref, ack.S, ack.R, lastID, want.S, want.R)
		}
		if want.D != nil && !jsonEqual(ack.D, want.D) {
			t.Errorf("ack.d = %s, want %s", ack.D, want.D)
		}
	}
	wantPins := v.Expect.Pins
	if wantPins == nil {
		wantPins = v.Given.Pins
	}
	if got, want := pinsJSON(d.Pins()), pinsJSON(wantPins); got != want {
		t.Errorf("pins = %s, want %s", got, want)
	}
	if want := v.Expect.Loop; want != nil {
		got := d.Loop()
		if got == nil || got.State != want.State || got.R != want.R {
			t.Errorf("loop = %+v, want %+v", got, *want)
		}
	}
}

func checkDecode(t *testing.T, err error, want string) {
	t.Helper()
	switch want {
	case "ok":
		if err != nil {
			t.Errorf("decode error %v, want ok", err)
		}
	case "malformed":
		if !errors.Is(err, msg.ErrMalformed) {
			t.Errorf("decode error %v, want malformed", err)
		}
	case "too_large":
		if !errors.Is(err, msg.ErrTooLarge) {
			t.Errorf("decode error %v, want too_large", err)
		}
	default:
		t.Fatalf("unknown expect.decode %q", want)
	}
}

// pad adds a top-level "_pad" field so the envelope reaches a given size.
func pad(step json.RawMessage, n int) []byte {
	if n <= 0 {
		return step
	}
	s := strings.TrimSpace(string(step))
	return []byte(strings.TrimSuffix(s, "}") + `,"_pad":"` + strings.Repeat("x", n) + `"}`)
}

func pinsJSON(p []msg.PinState) string {
	if p == nil {
		p = []msg.PinState{}
	}
	p = append([]msg.PinState(nil), p...)
	sort.Slice(p, func(i, j int) bool { return p[i].P < p[j].P })
	b, _ := json.Marshal(p)
	return string(b)
}

func jsonEqual(a, b json.RawMessage) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	return reflect.DeepEqual(x, y)
}
