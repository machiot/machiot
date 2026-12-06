package loops

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/machiot/machiot/loopfmt"
)

func rec(op loopfmt.Op, flags uint8, p0, p1 int32) loopfmt.Node {
	return loopfmt.Node{Op: op, Flags: flags, In: [3]uint8{loopfmt.Unused, loopfmt.Unused, loopfmt.Unused}, P: [2]int32{p0, p1}}
}

func lowerJSON(t *testing.T, typ, params string) (lowered, Errors) {
	t.Helper()
	var raw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(params), &raw); err != nil {
		t.Fatal(err)
	}
	return lower(GraphNode{ID: "n", Type: typ, Params: raw}, byName[typ])
}

func TestLower(t *testing.T) {
	cases := []struct {
		typ, params string
		want        loopfmt.Node
	}{
		{"CONST", `{"value":-5}`, rec(loopfmt.OpConst, 0, -5, 0)},
		{"DIN", `{"pin":4,"pull":"up"}`, rec(loopfmt.OpDin, loopfmt.FlagPullUp, 4, 0)},
		{"DIN", `{"pin":4}`, rec(loopfmt.OpDin, 0, 4, 0)},
		{"AIN", `{"pin":34}`, rec(loopfmt.OpAin, 0, 34, 0)},
		{"DOUT", `{"pin":2,"fail_safe":1}`, rec(loopfmt.OpDout, 0, 2, 1)},
		{"PWM", `{"pin":4}`, rec(loopfmt.OpPwm, 0, 4, 0)},
		{"HYST", `{"lo":10,"hi":20}`, rec(loopfmt.OpHyst, 0, 10, 20)},
		{"MAP", `{"in_lo":0,"in_hi":4095,"out_lo":0,"out_hi":1000}`,
			rec(loopfmt.OpMap, 0, loopfmt.Pack16(0, 4095), loopfmt.Pack16(0, 1000))},
		{"TON", `{"ms":500}`, rec(loopfmt.OpTon, 0, 500, 0)},
		{"CTU", `{"limit":10}`, rec(loopfmt.OpCtu, 0, 10, 0)},
		{"T_EDGE", `{"pin":4,"edge":"fall","pull":"down"}`, rec(loopfmt.OpTEdge, loopfmt.FlagPullDown|loopfmt.FlagDown, 4, 0)},
		{"T_EDGE", `{"pin":4}`, rec(loopfmt.OpTEdge, loopfmt.FlagUp|loopfmt.FlagDown, 4, 0)},
		{"T_THRESH", `{"pin":34,"level":2000,"edge":"rise"}`, rec(loopfmt.OpTThresh, loopfmt.FlagUp, 34, 2000)},
		{"PARAM", `{"name":"setpoint","default":30,"min":0,"max":100}`, rec(loopfmt.OpParam, 0, 30, loopfmt.Pack16(0, 100))},
		{"REMOTE", `{"fallback":7,"on_stale":"fallback","source":{"device":"d","emit":"n1"}}`, rec(loopfmt.OpRemote, loopfmt.FlagFallback, 7, 0)},
		{"REMOTE", `{"source":{"device":"d","pin":4}}`, rec(loopfmt.OpRemote, 0, 0, 0)},
		{"I2C_RD", `{"addr":72,"format":"s16be","every_ms":250}`, rec(loopfmt.OpI2cRd, 0, loopfmt.PackI2C(0x48, 0, loopfmt.I2CS16BE), 250)},
		{"I2C_RD", `{"addr":32,"mode":"raw"}`, rec(loopfmt.OpI2cRd, loopfmt.FlagRaw, loopfmt.PackI2C(0x20, 0, loopfmt.I2CU8), 100)},
		{"I2C_WR", `{"addr":72,"reg":1,"format":"u16be"}`, rec(loopfmt.OpI2cWr, 0, loopfmt.PackI2C(0x48, 1, loopfmt.I2CU16BE), 0)},
		{"I2C_DISP", `{"addr":39}`, rec(loopfmt.OpI2cDisp, loopfmt.FlagBacklight, loopfmt.PackI2CDisp(0x27, loopfmt.I2CDispHD44780, 0), 0)},
		{"I2C_DISP", `{"driver":"ssd1306","addr":60,"line":3,"backlight":"off","prefix":"Count: "}`, rec(loopfmt.OpI2cDisp, 0, loopfmt.PackI2CDisp(0x3C, loopfmt.I2CDispSSD1306, 3), 0)},
		{"I2C_OK", `{}`, rec(loopfmt.OpI2cOk, 0, 0, 0)},
		{"AND", `{}`, rec(loopfmt.OpAnd, 0, 0, 0)},
	}
	for _, tc := range cases {
		l, es := lowerJSON(t, tc.typ, tc.params)
		if len(es) > 0 || l.node != tc.want {
			t.Errorf("%s %s: got %+v %v, want %+v", tc.typ, tc.params, l.node, es, tc.want)
		}
	}
}

func TestLowerNamesAndSources(t *testing.T) {
	l, _ := lowerJSON(t, "PARAM", `{"name":"setpoint","default":30,"min":0,"max":100}`)
	if l.name != "setpoint" {
		t.Fatalf("name = %q", l.name)
	}
	l, _ = lowerJSON(t, "REMOTE", `{"source":{"device":"d","pin":4}}`)
	if l.src == nil || l.src.Device != "d" || l.src.Pin == nil || *l.src.Pin != 4 {
		t.Fatalf("src = %+v", l.src)
	}
}

func TestLowerErrors(t *testing.T) {
	cases := []struct {
		typ, params string
		want        []string
	}{
		{"DIN", `{}`, []string{"n|invalid|param pin is missing"}},
		{"DIN", `{"pin":4,"pul":"up"}`, []string{`n|invalid|unknown param "pul" for DIN`}},
		{"AND", `{"value":1}`, []string{`n|invalid|unknown param "value" for AND`}},
		{"CONST", `{"value":null}`, []string{"n|invalid|param value must be a 32-bit integer"}},
		{"CONST", `{"value":1.5}`, []string{"n|invalid|param value must be a 32-bit integer"}},
		{"CONST", `{"value":3000000000}`, []string{"n|invalid|param value must be a 32-bit integer"}},
		{"DIN", `{"pin":4,"pull":"sideways"}`, []string{"n|invalid|param pull must be one of none, up, down"}},
		{"MAP", `{"in_lo":0,"in_hi":40000,"out_lo":0,"out_hi":1}`, []string{"n|out_of_range|param in_hi must be within -32768..32767"}},
		{"PARAM", `{"name":"Set Point","default":1,"min":0,"max":2}`, []string{"n|invalid|" + nameMsg}},
		{"PARAM", `{"name":7,"default":1,"min":0,"max":2}`, []string{"n|invalid|param name must be a string"}},
		{"REMOTE", `{}`, []string{"n|invalid|param source is missing"}},
		{"REMOTE", `{"source":{"device":"d","pin":4,"emit":"x"}}`, []string{"n|invalid|" + sourceMsg}},
		{"REMOTE", `{"source":{"pin":4}}`, []string{"n|invalid|" + sourceMsg}},
		{"I2C_RD", `{}`, []string{"n|invalid|param addr is missing"}},
		{"I2C_RD", `{"addr":200}`, []string{"n|out_of_range|param addr must be within 8..119"}},
		{"I2C_RD", `{"addr":72,"reg":256}`, []string{"n|out_of_range|param reg must be within 0..255"}},
		{"I2C_RD", `{"addr":72,"every_ms":5}`, []string{"n|out_of_range|param every_ms must be within 10..60000"}},
		{"I2C_RD", `{"addr":"48"}`, []string{"n|invalid|param addr must be a 32-bit integer"}},
		{"I2C_WR", `{"addr":72,"format":"s16be"}`, []string{"n|invalid|param format must be one of u8, u16be, u16le"}},
		{"I2C_WR", `{"addr":72,"every_ms":100}`, []string{`n|invalid|unknown param "every_ms" for I2C_WR`}},
		{"I2C_DISP", `{}`, []string{"n|invalid|param addr is missing"}},
		{"I2C_DISP", `{"addr":39,"driver":"nope"}`, []string{"n|invalid|param driver must be one of hd44780, ssd1306"}},
		{"I2C_DISP", `{"addr":39,"prefix":"12345678901234567"}`, []string{"n|out_of_range|param prefix must be at most 16 characters"}},
		{"I2C_DISP", `{"addr":39,"prefix":"é"}`, []string{"n|invalid|param prefix must use printable ASCII"}},
		{"I2C_DISP", `{"addr":39,"prefix":"C:\\"}`, []string{`n|invalid|param prefix cannot use \ or ~ on an HD44780 LCD`}},
		{"I2C_DISP", `{"addr":60,"driver":"ssd1306","prefix":"a~b"}`, nil},
	}
	for _, tc := range cases {
		_, es := lowerJSON(t, tc.typ, tc.params)
		if got := flat(es); !slices.Equal(got, tc.want) {
			t.Errorf("%s %s:\n got %q\nwant %q", tc.typ, tc.params, got, tc.want)
		}
	}
}
