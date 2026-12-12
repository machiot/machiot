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

const DedupeSize = 32

type Device struct {
	prof      profiles.Profile
	pins      map[int]msg.PinState
	config    map[string]json.RawMessage
	seen      []seenCmd
	otaActive bool
	i2c       *msg.I2CBus
	chips     map[int][]byte
	loopID    uint32
	nodes     []loopfmt.Node
	vm        *loopfmt.VM
	running   bool
	fired     map[int]uint8
	held      map[int]int
	jobs      []job
	buf       []msg.I2CSample
}

type seenCmd struct {
	id  string
	ack msg.Ack
}

func New(p profiles.Profile) *Device {
	return &Device{prof: p, pins: map[int]msg.PinState{}, config: map[string]json.RawMessage{}, chips: map[int][]byte{}}
}

func (d *Device) SetPin(s msg.PinState) { d.pins[s.P] = s }

func (d *Device) Pins() []msg.PinState {
	out := make([]msg.PinState, 0, len(d.pins))
	for _, s := range d.pins {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].P < out[j].P })
	return out
}

func (d *Device) Config(key string) (json.RawMessage, bool) {
	v, ok := d.config[key]
	return v, ok
}

func (d *Device) Snapshot() msg.State {
	return msg.State{Pins: d.Pins(), Config: maps.Clone(d.config), I2C: d.I2C()}
}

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

func mustJSON(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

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
		return reject(e.ID, msg.ReasonUnsupported)
	}
	if d.nodes != nil && directOnly[c.N] {
		return reject(e.ID, msg.ReasonUnsupported)
	}
	data, reason := h(d, c.A)
	switch reason {
	case "":
		return msg.Ack{Ref: e.ID, S: msg.StatusOK, D: data}
	case msg.ReasonNack, msg.ReasonBusError, msg.ReasonStorage:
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
