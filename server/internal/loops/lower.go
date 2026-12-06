package loops

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"

	"github.com/machiot/machiot/loopfmt"
)

const (
	nameMsg   = "param name must be 1 to 32 of a-z, 0-9 and _, starting with a letter"
	sourceMsg = "param source needs a device and exactly one of pin or emit"
)

// lowered is one graph node as a record, plus what the record cannot hold.
type lowered struct {
	node   loopfmt.Node
	name   string  // PARAM, EMIT_EVT, EMIT_TELEM
	prefix string  // I2C_DISP
	src    *Source // REMOTE
}

// lower turns a graph node's named params into its record (docs/loop.md,
// "Graph"). Inputs stay Unused; Compile wires them. Ranges are Validate's.
func lower(gn GraphNode, info loopfmt.OpInfo) (lowered, Errors) {
	r := &reader{node: gn.ID, raw: gn.Params, used: map[string]bool{}}
	nd := loopfmt.Node{Op: info.Code, In: [3]uint8{loopfmt.Unused, loopfmt.Unused, loopfmt.Unused}}
	var l lowered
	switch info.Code {
	case loopfmt.OpConst:
		nd.P[0] = r.num("value", true)
	case loopfmt.OpDin:
		nd.P[0] = r.num("pin", true)
		nd.Flags = r.pull()
	case loopfmt.OpAin:
		nd.P[0] = r.num("pin", true)
	case loopfmt.OpDout:
		nd.P[0], nd.P[1] = r.num("pin", true), r.num("fail_safe", false)
	case loopfmt.OpPwm:
		nd.P[0], nd.P[1] = r.num("pin", true), r.num("freq", false)
	case loopfmt.OpClamp, loopfmt.OpHyst:
		nd.P[0], nd.P[1] = r.num("lo", true), r.num("hi", true)
	case loopfmt.OpMap:
		nd.P[0], nd.P[1] = r.pair("in_lo", "in_hi"), r.pair("out_lo", "out_hi")
	case loopfmt.OpTon, loopfmt.OpTof, loopfmt.OpTp, loopfmt.OpTTick:
		nd.P[0] = r.num("ms", true)
	case loopfmt.OpCtu:
		nd.P[0] = r.num("limit", true)
	case loopfmt.OpTEdge:
		nd.P[0] = r.num("pin", true)
		nd.Flags = r.edge() | r.pull()
	case loopfmt.OpTThresh:
		nd.P[0], nd.P[1] = r.num("pin", true), r.num("level", true)
		nd.Flags = r.edge()
	case loopfmt.OpParam:
		l.name = r.name(true)
		nd.P[0], nd.P[1] = r.num("default", true), r.pair("min", "max")
	case loopfmt.OpEmitEvt, loopfmt.OpEmitTelem:
		l.name = r.name(false) // the key the device sends it under; a loop saved before names has none: loop.<slot>
	case loopfmt.OpRemote:
		l.src = r.source()
		nd.P[0] = r.num("fallback", false)
		nd.Flags = []uint8{0, loopfmt.FlagFallback}[r.word("on_stale", "hold", "hold", "fallback")]
	case loopfmt.OpI2cRd, loopfmt.OpI2cWr:
		formats := loopfmt.I2CFormats
		if info.Code == loopfmt.OpI2cWr {
			formats = []string{"u8", "u16be", "u16le"} // the widths a write clamps to
		}
		addr := r.within("addr", true, 0, 0x08, 0x77)
		reg := r.within("reg", false, 0, 0, 255)
		f := slices.Index(loopfmt.I2CFormats, formats[r.word("format", "u8", formats...)])
		nd.P[0] = loopfmt.PackI2C(uint8(addr), uint8(reg), uint8(f))
		nd.Flags = []uint8{0, loopfmt.FlagRaw}[r.word("mode", "reg", "reg", "raw")]
		if info.Code == loopfmt.OpI2cRd {
			nd.P[1] = r.within("every_ms", false, 100, 10, 60000)
		}
	case loopfmt.OpI2cDisp:
		drv := uint8(r.word("driver", "hd44780", loopfmt.I2CDispDrivers...))
		addr := r.within("addr", true, 0, 0x08, 0x77)
		line := r.within("line", false, 0, 0, 7)
		nd.P[0] = loopfmt.PackI2CDisp(uint8(addr), drv, uint8(line))
		nd.Flags = []uint8{loopfmt.FlagBacklight, 0}[r.word("backlight", "on", "on", "off")]
		l.prefix = r.prefix()
		if drv == loopfmt.I2CDispHD44780 && strings.ContainsAny(l.prefix, `\~`) {
			// the common A00 character ROM shows them as ¥ and →
			r.fail("invalid", `param prefix cannot use \ or ~ on an HD44780 LCD`)
		}
	}
	r.leftover(gn.Type)
	l.node = nd
	return l, r.errs
}

// reader takes named params off one node, recording errors and used keys.
type reader struct {
	node string
	raw  map[string]json.RawMessage
	used map[string]bool
	errs Errors
}

func (r *reader) fail(reason, format string, a ...any) {
	r.errs = append(r.errs, Error{Node: r.node, Reason: reason, Msg: fmt.Sprintf(format, a...)})
}

func (r *reader) take(key string, required bool) (json.RawMessage, bool) {
	r.used[key] = true
	v, ok := r.raw[key]
	if !ok && required {
		r.fail("invalid", "param %s is missing", key)
	}
	return v, ok
}

func (r *reader) num(key string, required bool) int32 {
	raw, ok := r.take(key, required)
	if !ok {
		return 0
	}
	var v int32
	if string(raw) == "null" || json.Unmarshal(raw, &v) != nil { // null would decode to 0
		r.fail("invalid", "param %s must be a 32-bit integer", key)
	}
	return v
}

// pair packs two int16 params, as MAP ranges and PARAM min and max.
func (r *reader) pair(lo, hi string) int32 {
	a, b := r.num(lo, true), r.num(hi, true)
	for _, kv := range []struct {
		key string
		v   int32
	}{{lo, a}, {hi, b}} {
		if kv.v < math.MinInt16 || kv.v > math.MaxInt16 {
			r.fail("out_of_range", "param %s must be within %d..%d", kv.key, math.MinInt16, math.MaxInt16)
		}
	}
	return loopfmt.Pack16(int16(a), int16(b))
}

// within reads an int param that must lie in lo..hi, or def when it is absent.
func (r *reader) within(key string, required bool, def, lo, hi int32) int32 {
	if _, ok := r.take(key, required); !ok {
		return def
	}
	n := len(r.errs)
	v := r.num(key, false)
	if len(r.errs) == n && (v < lo || v > hi) { // a value num refused is reported once
		r.fail("out_of_range", "param %s must be within %d..%d", key, lo, hi)
	}
	return v
}

// word returns the index in words of an enumerated param, or of def.
func (r *reader) word(key, def string, words ...string) int {
	raw, ok := r.take(key, false)
	if !ok {
		return slices.Index(words, def)
	}
	var s string
	if json.Unmarshal(raw, &s) != nil || !slices.Contains(words, s) {
		r.fail("invalid", "param %s must be one of %s", key, strings.Join(words, ", "))
		return slices.Index(words, def)
	}
	return slices.Index(words, s)
}

func (r *reader) pull() uint8 {
	return []uint8{0, loopfmt.FlagPullUp, loopfmt.FlagPullDown}[r.word("pull", "none", "none", "up", "down")]
}

func (r *reader) edge() uint8 {
	return []uint8{loopfmt.FlagUp, loopfmt.FlagDown, loopfmt.FlagUp | loopfmt.FlagDown}[r.word("edge", "both", "rise", "fall", "both")]
}

func (r *reader) name(required bool) string {
	raw, ok := r.take("name", required)
	if !ok {
		return ""
	}
	var s string
	if string(raw) == "null" || json.Unmarshal(raw, &s) != nil {
		r.fail("invalid", "param name must be a string")
		return ""
	}
	if !loopfmt.ValidName(s) {
		r.fail("invalid", nameMsg)
	}
	return s
}

func (r *reader) prefix() string {
	raw, ok := r.take("prefix", false)
	if !ok {
		return ""
	}
	var s string
	if string(raw) == "null" || json.Unmarshal(raw, &s) != nil {
		r.fail("invalid", "param prefix must be a string")
		return ""
	}
	if len(s) > 16 {
		r.fail("out_of_range", "param prefix must be at most 16 characters")
		return ""
	}
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] > 0x7E {
			r.fail("invalid", "param prefix must use printable ASCII")
			return ""
		}
	}
	return s
}

func (r *reader) source() *Source {
	raw, ok := r.take("source", true)
	if !ok {
		return nil
	}
	var s Source
	if err := json.Unmarshal(raw, &s); err != nil {
		r.fail("invalid", "param source: %v", err)
		return nil
	}
	if s.Device == "" || (s.Pin == nil) == (s.Emit == "") {
		r.fail("invalid", sourceMsg)
		return nil
	}
	return &s
}

// leftover reports keys the type does not take.
func (r *reader) leftover(typ string) {
	var extra []string
	for k := range r.raw {
		if !r.used[k] {
			extra = append(extra, k)
		}
	}
	sort.Strings(extra)
	for _, k := range extra {
		r.fail("invalid", "unknown param %q for %s", k, typ)
	}
}
