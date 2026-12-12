package msg

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"github.com/machiot/machiot/loopfmt"
)

type Status string

const (
	StatusOK       Status = "ok"
	StatusRejected Status = "rejected"
	StatusExpired  Status = "expired"
	StatusError    Status = "error"
)

type Reason string

const (
	ReasonUnsupported        Reason = "unsupported"
	ReasonReservedPin        Reason = "reserved_pin"
	ReasonInputOnly          Reason = "input_only"
	ReasonOutOfRange         Reason = "out_of_range"
	ReasonInvalid            Reason = "invalid"
	ReasonBusy               Reason = "busy"
	ReasonUnsupportedVersion Reason = "unsupported_version"
	ReasonNack               Reason = "nack"
	ReasonBusError           Reason = "bus_error"
	ReasonStorage            Reason = "storage"
)

type Mode string

const (
	ModeInput         Mode = "input"
	ModeInputPullup   Mode = "input_pullup"
	ModeInputPulldown Mode = "input_pulldown"
	ModeOutput        Mode = "output"
	ModeADC           Mode = "adc"
	ModePWM           Mode = "pwm"
)

type Hello struct {
	FW      string     `json:"fw"`
	Proto   int        `json:"proto"`
	Board   string     `json:"board"`
	Caps    []string   `json:"caps"`
	Metrics []string   `json:"metrics"`
	Max     int        `json:"max"`
	Reset   string     `json:"reset"`
	Up      uint32     `json:"up"`
	Loop    *LoopHello `json:"loop,omitempty"`
}

type HelloReply struct {
	Time    int64   `json:"time"`
	Proto   int     `json:"proto"`
	Desired Desired `json:"desired"`
}

type Desired struct {
	Pins   []PinState                 `json:"pins"`
	Config map[string]json.RawMessage `json:"config"`
	I2C    *I2CBus                    `json:"i2c,omitempty"`
	Loop   *LoopDesired               `json:"loop,omitempty"`
}

type PinState struct {
	P  int  `json:"p"`
	M  Mode `json:"m"`
	V  int  `json:"v"`
	FS *int `json:"fs,omitempty"`
}

func (p *PinState) UnmarshalJSON(b []byte) error {
	type plain PinState
	return StrictUnmarshal(b, (*plain)(p))
}

type I2CBus struct {
	SDA     int      `json:"sda"`
	SCL     int      `json:"scl"`
	HZ      int      `json:"hz"`
	Err     Reason   `json:"err,omitempty"`
	Jobs    []I2CJob `json:"jobs,omitempty"`
	JobsErr Reason   `json:"jobs_err,omitempty"`
}

func (b *I2CBus) UnmarshalJSON(raw []byte) error {
	type plain I2CBus
	return StrictUnmarshal(raw, (*plain)(b))
}

type State struct {
	Pins   []PinState                 `json:"pins"`
	Config map[string]json.RawMessage `json:"config"`
	I2C    *I2CBus                    `json:"i2c,omitempty"`
}

func (d Desired) MarshalJSON() ([]byte, error) {
	type plain Desired
	d.Pins, d.Config = nonNil(d.Pins, d.Config)
	return json.Marshal(plain(d))
}

func (s State) MarshalJSON() ([]byte, error) {
	type plain State
	s.Pins, s.Config = nonNil(s.Pins, s.Config)
	return json.Marshal(plain(s))
}

func nonNil(pins []PinState, config map[string]json.RawMessage) ([]PinState, map[string]json.RawMessage) {
	if pins == nil {
		pins = []PinState{}
	}
	if config == nil {
		config = map[string]json.RawMessage{}
	}
	return pins, config
}

type Event struct {
	P    int    `json:"p"`
	V    int    `json:"v"`
	K    string `json:"k"`
	N    *int   `json:"n,omitempty"`
	Name string `json:"name,omitempty"`
	R    string `json:"r,omitempty"`
}

const (
	LoopRun   = "run"
	LoopStop  = "stop"
	LoopFault = "fault"
)

type LoopHello struct {
	ID    string `json:"id"`
	State string `json:"state"`
	R     string `json:"r,omitempty"`
	Mode  string `json:"mode,omitempty"`
	St    string `json:"st,omitempty"`
}

func (l *LoopHello) UnmarshalJSON(raw []byte) error {
	type plain LoopHello
	return StrictUnmarshalReject(raw, (*plain)(l))
}

type LoopDesired struct {
	Run    bool      `json:"run"`
	Tune   *LoopTune `json:"tune,omitempty"`
	Params []int32   `json:"params"`
}

type LoopTune struct {
	ID string         `json:"id"`
	T  []loopfmt.Tune `json:"t"`
}

func (l *LoopDesired) UnmarshalJSON(raw []byte) error {
	type plain LoopDesired
	return StrictUnmarshalReject(raw, (*plain)(l))
}

func (l LoopDesired) MarshalJSON() ([]byte, error) {
	type plain LoopDesired
	if l.Params == nil {
		l.Params = []int32{}
	}
	return json.Marshal(plain(l))
}

type Reading struct {
	K string  `json:"k"`
	V float64 `json:"v"`
}

type Telem struct {
	R []Reading          `json:"r"`
	H map[string]float64 `json:"h,omitempty"`
}

type Stats struct {
	Tasks  []TaskStats  `json:"tasks,omitempty"`
	Loop   *LoopStats   `json:"loop,omitempty"`
	Mem    *MemStats    `json:"mem,omitempty"`
	Net    *NetStats    `json:"net,omitempty"`
	Health *HealthStats `json:"health,omitempty"`
}

type TaskStats struct {
	N   string `json:"n"`
	C   uint64 `json:"c"`
	Avg uint32 `json:"avg"`
	Max uint32 `json:"max"`
	Ovr uint32 `json:"ovr"`
	Jit uint32 `json:"jit"`
	Per uint32 `json:"per"`
}

type LoopStats struct {
	Min  uint32 `json:"min"`
	Avg  uint32 `json:"avg"`
	Max  uint32 `json:"max"`
	CPU  uint8  `json:"cpu"`
	CPU0 *uint8 `json:"cpu0,omitempty"`
	CPU1 *uint8 `json:"cpu1,omitempty"`
}

type MemStats struct {
	Free  uint32 `json:"free"`
	Min   uint32 `json:"min"`
	Blk   uint32 `json:"blk"`
	Stack uint32 `json:"stack,omitempty"`
}

type NetStats struct {
	RTT  uint32 `json:"rtt"`
	CLat uint32 `json:"clat"`
	Q    uint16 `json:"q"`
	RC   uint32 `json:"rc"`
	RSSI int32  `json:"rssi,omitempty"`
}

type HealthStats struct {
	Up    uint32 `json:"up"`
	Reset string `json:"reset"`
	WDN   uint32 `json:"wdn"`
	ASR   uint32 `json:"asr"`
}

type Cmd struct {
	N string          `json:"n"`
	A json.RawMessage `json:"a"`
}

type Ack struct {
	Ref string          `json:"ref"`
	S   Status          `json:"s"`
	R   Reason          `json:"r,omitempty"`
	D   json.RawMessage `json:"d,omitempty"`
}

func Body[T any](e Envelope) (T, error) {
	var v T
	if err := StrictUnmarshal(e.B, &v); err != nil {
		return v, fmt.Errorf("%w: body of %q: %v", ErrMalformed, e.T, err)
	}
	return v, nil
}

func WithBody(e Envelope, v any) (Envelope, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return e, fmt.Errorf("%w: %v", ErrMalformed, err)
	}
	e.B = b
	return e, nil
}

func CmdEnvelopeSize(name string, args json.RawMessage) int {
	e, _ := WithBody(Envelope{V: Version, ID: strings.Repeat("0", 26), T: TypeCmd,
		TS: 9999999999, Seq: math.MaxUint64, Exp: 9999999999}, Cmd{N: name, A: args})
	b, _ := json.Marshal(e)
	return len(b)
}
