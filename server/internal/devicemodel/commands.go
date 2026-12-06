package devicemodel

import (
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/machiot/machiot/profiles"
	"github.com/machiot/machiot/server/internal/msg"
)

// handler executes one command. It returns result data, or a non-empty
// reason. nack and bus_error mean it ran and failed (an error ack carrying the
// data); any other reason rejects, and then it must not have changed state.
type handler func(d *Device, a json.RawMessage) (json.RawMessage, msg.Reason)

var handlers = map[string]handler{
	"pin.read":   cmdPinRead,
	"pin.write":  cmdPinWrite,
	"pin.mode":   cmdPinMode,
	"pwm.set":    cmdPWMSet,
	"config.set": cmdConfigSet,
	"ota.start":  cmdOTAStart,
	"reboot":     cmdNoop,
	"ping":       cmdNoop,
	"i2c.scan":   cmdI2CScan,
	"i2c.xfer":   cmdI2CXfer,
	"loop.stop":  cmdLoopStop,
	"loop.run":   cmdLoopRun,
	"loop.param": cmdLoopParam,
	"loop.in":    cmdLoopIn,
	"loop.force": cmdLoopForce,
	"loop.tune":  cmdLoopTune,
}

// intKeys are integer configuration keys with fixed bounds (protocol §5.2).
var intKeys = map[string][2]int{
	"inputs.debounce":       {0, 500},
	"events.max_rate":       {1, 50},
	"taskman.overrun_alert": {1, 1000},
}

var metricGroups = map[string]bool{"task": true, "loop": true, "mem": true, "net": true, "health": true}

// args decodes command arguments. Keys are case-sensitive (protocol §2).
func args[T any](raw json.RawMessage) (T, bool) {
	var v T
	if len(raw) == 0 {
		raw = json.RawMessage("{}")
	}
	return v, msg.StrictUnmarshal(raw, &v) == nil
}

// pinFor returns the profile pin, or the reason it cannot be used at all.
func (d *Device) pinFor(p *int) (profiles.Pin, msg.Reason) {
	if p == nil {
		return profiles.Pin{}, msg.ReasonInvalid
	}
	pin, ok := d.prof.Pin(*p)
	if !ok {
		return pin, msg.ReasonInvalid
	}
	if pin.Reserved != "" {
		return pin, msg.ReasonReservedPin
	}
	if d.onBus(*p) {
		return pin, msg.ReasonReservedPin
	}
	return pin, ""
}

func result(v int) json.RawMessage {
	b, _ := json.Marshal(map[string]int{"v": v})
	return b
}

func cmdPinRead(d *Device, raw json.RawMessage) (json.RawMessage, msg.Reason) {
	a, ok := args[struct {
		P *int `json:"p"`
	}](raw)
	if !ok {
		return nil, msg.ReasonInvalid
	}
	if _, r := d.pinFor(a.P); r != "" {
		return nil, r
	}
	st, configured := d.pins[*a.P]
	if !configured {
		return nil, msg.ReasonInvalid
	}
	return result(st.V), ""
}

func cmdPinWrite(d *Device, raw json.RawMessage) (json.RawMessage, msg.Reason) {
	a, ok := args[struct {
		P *int `json:"p"`
		V *int `json:"v"`
	}](raw)
	if !ok {
		return nil, msg.ReasonInvalid
	}
	pin, r := d.pinFor(a.P)
	if r != "" {
		return nil, r
	}
	if pin.InputOnly {
		return nil, msg.ReasonInputOnly
	}
	if a.V == nil || (*a.V != 0 && *a.V != 1) {
		return nil, msg.ReasonInvalid
	}
	st, configured := d.pins[*a.P]
	if !configured || st.M != msg.ModeOutput {
		return nil, msg.ReasonInvalid
	}
	st.V = *a.V
	d.pins[*a.P] = st
	return result(st.V), ""
}

func cmdPinMode(d *Device, raw json.RawMessage) (json.RawMessage, msg.Reason) {
	a, ok := args[struct {
		P  *int    `json:"p"`
		M  *string `json:"m"`
		FS *int    `json:"fs"`
	}](raw)
	if !ok {
		return nil, msg.ReasonInvalid
	}
	pin, r := d.pinFor(a.P)
	if r != "" {
		return nil, r
	}
	if a.M == nil || !validMode(msg.Mode(*a.M)) {
		return nil, msg.ReasonInvalid
	}
	m := msg.Mode(*a.M)
	if pin.InputOnly && (m == msg.ModeOutput || m == msg.ModePWM) {
		return nil, msg.ReasonInputOnly
	}
	if !pin.Allows(string(m)) {
		return nil, msg.ReasonUnsupported
	}
	if a.FS != nil && (m != msg.ModeOutput || (*a.FS != 0 && *a.FS != 1)) {
		return nil, msg.ReasonInvalid
	}
	st := msg.PinState{P: *a.P, M: m}
	if m == msg.ModeOutput {
		fs := 0
		if a.FS != nil {
			fs = *a.FS
		}
		st.FS = &fs
		st.V = fs
	}
	d.pins[*a.P] = st
	return nil, ""
}

func validMode(m msg.Mode) bool {
	switch m {
	case msg.ModeInput, msg.ModeInputPullup, msg.ModeInputPulldown, msg.ModeOutput, msg.ModeADC, msg.ModePWM:
		return true
	}
	return false
}

func cmdPWMSet(d *Device, raw json.RawMessage) (json.RawMessage, msg.Reason) {
	a, ok := args[struct {
		P    *int `json:"p"`
		Duty *int `json:"duty"`
		Freq *int `json:"freq"`
	}](raw)
	if !ok {
		return nil, msg.ReasonInvalid
	}
	if _, r := d.pinFor(a.P); r != "" {
		return nil, r
	}
	st, configured := d.pins[*a.P]
	if !configured || st.M != msg.ModePWM || a.Duty == nil {
		return nil, msg.ReasonInvalid
	}
	if *a.Duty < 0 || *a.Duty > 1000 {
		return nil, msg.ReasonOutOfRange
	}
	if a.Freq != nil && (*a.Freq < d.prof.PWM.FreqMin || *a.Freq > d.prof.PWM.FreqMax) {
		return nil, msg.ReasonOutOfRange
	}
	st.V = *a.Duty
	d.pins[*a.P] = st
	return result(st.V), ""
}

func cmdConfigSet(d *Device, raw json.RawMessage) (json.RawMessage, msg.Reason) {
	a, ok := args[struct {
		K *string         `json:"k"`
		V json.RawMessage `json:"v"`
	}](raw)
	if !ok || a.K == nil || len(a.V) == 0 || string(a.V) == "null" {
		return nil, msg.ReasonInvalid
	}
	if r := d.checkConfig(*a.K, a.V); r != "" {
		return nil, r
	}
	d.config[*a.K] = a.V
	out, _ := json.Marshal(map[string]json.RawMessage{"v": a.V})
	return out, ""
}

// checkConfig validates a key/value pair against protocol §5.2 and the profile.
func (d *Device) checkConfig(k string, v json.RawMessage) msg.Reason {
	if strings.HasPrefix(k, "taskman.") && !d.prof.HasCap("taskman") {
		return msg.ReasonUnsupported
	}
	if b, ok := intKeys[k]; ok {
		return inRange(v, b[0], b[1])
	}
	switch {
	case k == "taskman.enabled":
		var b bool
		if json.Unmarshal(v, &b) != nil {
			return msg.ReasonInvalid
		}
		return ""
	case k == "taskman.groups":
		var gs []string
		if json.Unmarshal(v, &gs) != nil {
			return msg.ReasonInvalid
		}
		seen := make(map[string]bool, len(gs))
		for _, g := range gs {
			if !metricGroups[g] || seen[g] {
				return msg.ReasonInvalid
			}
			seen[g] = true
		}
		return ""
	case strings.HasPrefix(k, "adc.threshold."):
		n, err := strconv.Atoi(strings.TrimPrefix(k, "adc.threshold."))
		if err != nil {
			return msg.ReasonUnsupported
		}
		pin, ok := d.prof.Pin(n)
		if !ok || pin.Reserved != "" || !pin.Allows("adc") {
			return msg.ReasonUnsupported
		}
		return inRange(v, 0, d.prof.ADC.Max)
	case strings.HasPrefix(k, "task.") && strings.HasSuffix(k, ".period"):
		name := strings.TrimSuffix(strings.TrimPrefix(k, "task."), ".period")
		b, ok := d.prof.Limits.Tasks[name]
		if !ok {
			return msg.ReasonUnsupported
		}
		return inRange(v, b.MinMS, b.MaxMS)
	}
	return msg.ReasonUnsupported
}

func inRange(v json.RawMessage, lo, hi int) msg.Reason {
	var n int
	if json.Unmarshal(v, &n) != nil {
		return msg.ReasonInvalid
	}
	if n < lo || n > hi {
		return msg.ReasonOutOfRange
	}
	return ""
}

func cmdOTAStart(d *Device, raw json.RawMessage) (json.RawMessage, msg.Reason) {
	if !d.prof.HasCap("ota") {
		return nil, msg.ReasonUnsupported
	}
	a, ok := args[struct {
		URL    string `json:"url"`
		Ver    string `json:"ver"`
		Size   int    `json:"size"`
		SHA256 string `json:"sha256"`
		Sig    string `json:"sig"`
	}](raw)
	if !ok || a.URL == "" || a.Ver == "" || a.Size <= 0 || a.Sig == "" || !isSHA256(a.SHA256) {
		return nil, msg.ReasonInvalid
	}
	if d.otaActive {
		return nil, msg.ReasonBusy
	}
	d.otaActive = true
	return nil, ""
}

func isSHA256(s string) bool {
	_, err := hex.DecodeString(s)
	return len(s) == 64 && err == nil
}

// cmdNoop acknowledges commands whose effect the model does not simulate
// (reboot is simulated by machiotsim; ping only measures round-trip time).
func cmdNoop(*Device, json.RawMessage) (json.RawMessage, msg.Reason) { return nil, "" }
