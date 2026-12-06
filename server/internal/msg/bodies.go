package msg

import (
	"encoding/json"
	"fmt"

	"github.com/machiot/machiot/loopfmt"
)

// Status is an ack status (protocol §3.8).
type Status string

const (
	StatusOK       Status = "ok"
	StatusRejected Status = "rejected"
	StatusExpired  Status = "expired"
	StatusError    Status = "error"
)

// Reason explains a rejected or error ack (protocol §3.8).
type Reason string

const (
	ReasonUnsupported        Reason = "unsupported"
	ReasonReservedPin        Reason = "reserved_pin"
	ReasonInputOnly          Reason = "input_only"
	ReasonOutOfRange         Reason = "out_of_range"
	ReasonInvalid            Reason = "invalid"
	ReasonBusy               Reason = "busy"
	ReasonUnsupportedVersion Reason = "unsupported_version"
	ReasonNack               Reason = "nack"      // error: the I²C chip did not ACK its address
	ReasonBusError           Reason = "bus_error" // error: any other I²C failure
	ReasonStorage            Reason = "storage"   // error: the loop record did not commit
)

// Mode is a pin mode (protocol §5.1).
type Mode string

const (
	ModeInput         Mode = "input"
	ModeInputPullup   Mode = "input_pullup"
	ModeInputPulldown Mode = "input_pulldown"
	ModeOutput        Mode = "output"
	ModeADC           Mode = "adc"
	ModePWM           Mode = "pwm"
)

// Hello is the device's first message on a connection (protocol §3.1).
type Hello struct {
	FW      string     `json:"fw"`
	Proto   int        `json:"proto"`
	Board   string     `json:"board"`
	Caps    []string   `json:"caps"`
	Metrics []string   `json:"metrics"`
	Max     int        `json:"max"`
	Reset   string     `json:"reset"`
	Up      uint32     `json:"up"`             // seconds since the last boot
	Loop    *LoopHello `json:"loop,omitempty"` // capability loop only
}

// HelloReply is the server's answer to Hello (protocol §3.2).
type HelloReply struct {
	Time    int64   `json:"time"`
	Proto   int     `json:"proto"`
	Desired Desired `json:"desired"`
}

// Desired is the full desired state sent in HelloReply.
type Desired struct {
	Pins   []PinState                 `json:"pins"`
	Config map[string]json.RawMessage `json:"config"`
	I2C    *I2CBus                    `json:"i2c,omitempty"`  // nil: bus off
	Loop   *LoopDesired               `json:"loop,omitempty"` // capability loop only
}

// PinState is one pin's mode and value. FS is the fail-safe value for outputs.
type PinState struct {
	P  int  `json:"p"`
	M  Mode `json:"m"`
	V  int  `json:"v"`
	FS *int `json:"fs,omitempty"`
}

// UnmarshalJSON decodes with case-sensitive keys (protocol §2), so pins nested
// in State and Desired are as strict as top-level bodies.
func (p *PinState) UnmarshalJSON(b []byte) error {
	type plain PinState // no methods, so no recursion
	return StrictUnmarshal(b, (*plain)(p))
}

// I2CBus is the I²C bus setting (protocol §3.2, §3.3). In State, Err is set
// when the device refused the setting and left the bus off, and JobsErr when
// it refused Jobs (the bus stays on). Jobs is desired only: a device does not
// echo accepted jobs.
type I2CBus struct {
	SDA     int      `json:"sda"`
	SCL     int      `json:"scl"`
	HZ      int      `json:"hz"`
	Err     Reason   `json:"err,omitempty"`
	Jobs    []I2CJob `json:"jobs,omitempty"`
	JobsErr Reason   `json:"jobs_err,omitempty"`
}

// UnmarshalJSON decodes with case-sensitive keys (protocol §2).
func (b *I2CBus) UnmarshalJSON(raw []byte) error {
	type plain I2CBus
	return StrictUnmarshal(raw, (*plain)(b))
}

// State is a full device snapshot (protocol §3.3).
type State struct {
	Pins   []PinState                 `json:"pins"`
	Config map[string]json.RawMessage `json:"config"`
	I2C    *I2CBus                    `json:"i2c,omitempty"` // nil: bus off
}

// MarshalJSON encodes empty pins and config as [] and {}, never null.
func (d Desired) MarshalJSON() ([]byte, error) {
	type plain Desired
	d.Pins, d.Config = nonNil(d.Pins, d.Config)
	return json.Marshal(plain(d))
}

// MarshalJSON encodes empty pins and config as [] and {}, never null.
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

// Event is a pin event (protocol §3.4), or a loop event: k "loop" with N the
// EMIT_EVT node and Name its name, or "loop_fault" with R. P is 0 for loop
// events, so read K before P.
type Event struct {
	P    int    `json:"p"`
	V    int    `json:"v"`
	K    string `json:"k"`
	N    *int   `json:"n,omitempty"`
	Name string `json:"name,omitempty"` // a loop event's telemetry key; firmware before names sends none
	R    string `json:"r,omitempty"`
}

// Loop states in hello.loop.state.
const (
	LoopRun   = "run"
	LoopStop  = "stop"
	LoopFault = "fault"
)

// LoopHello is the compiled loop a loop build reports at hello (protocol §3.1): the generated
// source's id, its state, and the fault reason R when State is fault.
type LoopHello struct {
	ID    string `json:"id"`
	State string `json:"state"`
	R     string `json:"r,omitempty"`
	// Mode and St are what a VM build sends instead of State. They are decoded
	// only so its hello is not refused: the loops service shows "redeploy needed".
	Mode string `json:"mode,omitempty"`
	St   string `json:"st,omitempty"`
}

// UnmarshalJSON decodes with case-sensitive keys (protocol §2).
func (l *LoopHello) UnmarshalJSON(raw []byte) error {
	type plain LoopHello
	return StrictUnmarshalReject(raw, (*plain)(l))
}

// LoopDesired is whether the loop should run, the tuned node params, then PARAM values in PARAM order (protocol §3.2).
type LoopDesired struct {
	Run    bool      `json:"run"`
	Tune   *LoopTune `json:"tune,omitempty"` // only when the device runs the saved graph's build
	Params []int32   `json:"params"`
}

// LoopTune is loop.tune's args: the build it is for, then [node, p0, p1] per tunable node.
type LoopTune struct {
	ID string         `json:"id"`
	T  []loopfmt.Tune `json:"t"`
}

// UnmarshalJSON decodes with case-sensitive keys (protocol §2).
func (l *LoopDesired) UnmarshalJSON(raw []byte) error {
	type plain LoopDesired
	return StrictUnmarshalReject(raw, (*plain)(l))
}

// MarshalJSON encodes nil params as [], never null.
func (l LoopDesired) MarshalJSON() ([]byte, error) {
	type plain LoopDesired
	if l.Params == nil {
		l.Params = []int32{}
	}
	return json.Marshal(plain(l))
}

// Reading is one telemetry key/value pair.
type Reading struct {
	K string  `json:"k"`
	V float64 `json:"v"`
}

// Telem carries readings and health values (protocol §3.5).
type Telem struct {
	R []Reading          `json:"r"`
	H map[string]float64 `json:"h,omitempty"`
}

// Stats carries task-manager metrics (protocol §3.6). Absent groups are nil.
type Stats struct {
	Tasks  []TaskStats  `json:"tasks,omitempty"`
	Loop   *LoopStats   `json:"loop,omitempty"`
	Mem    *MemStats    `json:"mem,omitempty"`
	Net    *NetStats    `json:"net,omitempty"`
	Health *HealthStats `json:"health,omitempty"`
}

// TaskStats is one scheduler task's metrics. Times in µs, Per in ms.
type TaskStats struct {
	N   string `json:"n"`
	C   uint64 `json:"c"`
	Avg uint32 `json:"avg"`
	Max uint32 `json:"max"`
	Ovr uint32 `json:"ovr"`
	Jit uint32 `json:"jit"`
	Per uint32 `json:"per"`
}

// LoopStats is loop cycle time in µs and CPU load in percent.
type LoopStats struct {
	Min  uint32 `json:"min"`
	Avg  uint32 `json:"avg"`
	Max  uint32 `json:"max"`
	CPU  uint8  `json:"cpu"`
	CPU0 *uint8 `json:"cpu0,omitempty"`
	CPU1 *uint8 `json:"cpu1,omitempty"`
}

// MemStats is memory in bytes.
type MemStats struct {
	Free  uint32 `json:"free"`
	Min   uint32 `json:"min"`
	Blk   uint32 `json:"blk"`
	Stack uint32 `json:"stack,omitempty"`
}

// NetStats is network metrics; RTT and CLat in ms, RSSI (Wi-Fi signal) in dBm.
type NetStats struct {
	RTT  uint32 `json:"rtt"`
	CLat uint32 `json:"clat"`
	Q    uint16 `json:"q"`
	RC   uint32 `json:"rc"`
	RSSI int32  `json:"rssi,omitempty"`
}

// HealthStats is device health.
type HealthStats struct {
	Up    uint32 `json:"up"`
	Reset string `json:"reset"`
	WDN   uint32 `json:"wdn"`
	ASR   uint32 `json:"asr"`
}

// Cmd is a command body (protocol §3.7).
type Cmd struct {
	N string          `json:"n"`
	A json.RawMessage `json:"a"`
}

// Ack is a command result (protocol §3.8).
type Ack struct {
	Ref string          `json:"ref"`
	S   Status          `json:"s"`
	R   Reason          `json:"r,omitempty"`
	D   json.RawMessage `json:"d,omitempty"`
}

// Body decodes the envelope body into T. Keys are case-sensitive.
func Body[T any](e Envelope) (T, error) {
	var v T
	if err := StrictUnmarshal(e.B, &v); err != nil {
		return v, fmt.Errorf("%w: body of %q: %v", ErrMalformed, e.T, err)
	}
	return v, nil
}

// WithBody returns e with v encoded as its body.
func WithBody(e Envelope, v any) (Envelope, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return e, fmt.Errorf("%w: %v", ErrMalformed, err)
	}
	e.B = b
	return e, nil
}
