// Package devicemodel is a reference implementation of device-side protocol
// behaviour (docs/protocol.md §4–§6). It runs the conformance vectors and is
// the core of machiotsim. It models state only; it does not touch hardware or
// simulate restarts.
package devicemodel

import (
	"encoding/json"
	"maps"
	"sort"
	"strings"

	"github.com/machiot/machiot/loopfmt"
	"github.com/machiot/machiot/profiles"
	"github.com/machiot/machiot/server/internal/msg"
)

// DedupeSize is how many recent command IDs are remembered (protocol §6.2).
const DedupeSize = 32

// Device is one simulated device.
type Device struct {
	prof      profiles.Profile
	pins      map[int]msg.PinState
	config    map[string]json.RawMessage
	seen      []seenCmd // oldest first, at most DedupeSize
	otaActive bool
	i2c       *msg.I2CBus     // reported bus; nil = off
	chips     map[int][]byte  // simulated I²C chips by address
	loopID    uint32          // the generated source's id, set with nodes
	nodes     []loopfmt.Node  // the loop build's nodes (SetLoop); nil = a direct build
	vm        *loopfmt.VM     // the running engine; set by startLoop
	running   bool            // the loop runs and owns its pins
	fired     map[int]uint8   // trigger node → loopfmt.FiredUp|FiredDown since the last Scan
	held      map[int]int     // loop.force: pin → the real level under a virtual press
	jobs      []job           // accepted I²C jobs, in desired order; nil = none
	buf       []msg.I2CSample // job samples not yet sent, oldest first
}

type seenCmd struct {
	id  string
	ack msg.Ack
}

// New returns a device with no configured pins.
func New(p profiles.Profile) *Device {
	return &Device{prof: p, pins: map[int]msg.PinState{}, config: map[string]json.RawMessage{}, chips: map[int][]byte{}}
}

// SetPin forces a pin's state. Used to set up tests and simulated inputs.
func (d *Device) SetPin(s msg.PinState) { d.pins[s.P] = s }

// Pins returns configured pins sorted by pin number.
func (d *Device) Pins() []msg.PinState {
	out := make([]msg.PinState, 0, len(d.pins))
	for _, s := range d.pins {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].P < out[j].P })
	return out
}

// Config returns the applied value of a configuration key.
func (d *Device) Config(key string) (json.RawMessage, bool) {
	v, ok := d.config[key]
	return v, ok
}

// Snapshot returns the full state for a state message (protocol §3.3).
func (d *Device) Snapshot() msg.State {
	return msg.State{Pins: d.Pins(), Config: maps.Clone(d.config), I2C: d.I2C()}
}

// Apply drives the device towards the desired state from a server hello
// (protocol §6.1), as if each entry arrived as a command: the I²C bus first
// (it takes its pins), then the loop (mode, then params), then pin.mode and
// pin.write or pwm.set per pin (skipped in loop mode, which owns the pins),
// then config.set per key. Entries the profile rejects are skipped; the next
// state message shows the result.
func (d *Device) Apply(des msg.Desired) {
	d.applyI2C(des.I2C)
	d.applyLoop(des.Loop)
	for _, p := range des.Pins {
		if d.running {
			break
		}
		if _, r := cmdPinMode(d, mustJSON(map[string]any{"p": p.P, "m": p.M, "fs": p.FS})); r != "" {
			continue
		}
		switch p.M {
		case msg.ModeOutput:
			cmdPinWrite(d, mustJSON(map[string]int{"p": p.P, "v": p.V}))
		case msg.ModePWM:
			cmdPWMSet(d, mustJSON(map[string]int{"p": p.P, "duty": p.V}))
		}
	}
	for k, v := range des.Config {
		cmdConfigSet(d, mustJSON(map[string]any{"k": k, "v": v}))
	}
}

// FailSafe drives every output to its fail-safe value, as on link loss
// (protocol §6.1). Outputs without one go to 0. In loop mode it does nothing:
// the loop keeps running.
func (d *Device) FailSafe() {
	if d.running {
		return
	}
	for p, s := range d.pins {
		if s.M != msg.ModeOutput {
			continue
		}
		s.V = 0
		if s.FS != nil {
			s.V = *s.FS
		}
		d.pins[p] = s
	}
}

// mustJSON panics if v holds invalid JSON (e.g. a bad json.RawMessage). Apply
// must therefore only receive a Desired decoded through msg.Body, which is
// always valid, never a hand-built one.
func mustJSON(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err) // only called with maps of ints, strings and raw JSON
	}
	return b
}

// Handle executes a cmd envelope at time now and returns its ack.
// A command ID seen recently returns the original ack without re-executing.
func (d *Device) Handle(e msg.Envelope, now int64) msg.Ack {
	if ack, ok := d.lookup(e.ID); ok {
		return ack
	}
	ack := d.exec(e, now)
	d.remember(e.ID, ack)
	return ack
}

func (d *Device) exec(e msg.Envelope, now int64) msg.Ack {
	if e.T != msg.TypeCmd {
		return reject(e.ID, msg.ReasonInvalid)
	}
	if now > e.Exp {
		return msg.Ack{Ref: e.ID, S: msg.StatusExpired}
	}
	c, err := msg.Body[msg.Cmd](e)
	if err != nil || c.N == "" {
		return reject(e.ID, msg.ReasonInvalid)
	}
	h, ok := handlers[c.N]
	if !ok {
		return reject(e.ID, msg.ReasonUnsupported)
	}
	if strings.HasPrefix(c.N, "loop.") && d.nodes == nil {
		return reject(e.ID, msg.ReasonUnsupported) // a direct build has no loop
	}
	if d.nodes != nil && directOnly[c.N] {
		return reject(e.ID, msg.ReasonUnsupported) // a loop build has no pin commands
	}
	data, reason := h(d, c.A)
	switch reason {
	case "":
		return msg.Ack{Ref: e.ID, S: msg.StatusOK, D: data}
	case msg.ReasonNack, msg.ReasonBusError, msg.ReasonStorage: // the command ran and failed (protocol §3.8)
		return msg.Ack{Ref: e.ID, S: msg.StatusError, R: reason, D: data}
	}
	return msg.Ack{Ref: e.ID, S: msg.StatusRejected, R: reason, D: data}
}

func (d *Device) lookup(id string) (msg.Ack, bool) {
	for _, s := range d.seen {
		if s.id == id {
			return s.ack, true
		}
	}
	return msg.Ack{}, false
}

func (d *Device) remember(id string, ack msg.Ack) {
	d.seen = append(d.seen, seenCmd{id: id, ack: ack})
	if len(d.seen) > DedupeSize {
		d.seen = d.seen[1:]
	}
}

func reject(id string, r msg.Reason) msg.Ack {
	return msg.Ack{Ref: id, S: msg.StatusRejected, R: r}
}
