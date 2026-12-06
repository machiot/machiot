package panels

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"
)

func doc(t *testing.T, s string) Doc {
	t.Helper()
	var d Doc
	if err := json.Unmarshal([]byte(s), &d); err != nil {
		t.Fatal(err)
	}
	return d
}

func TestValidateAccepts(t *testing.T) {
	d := doc(t, `{"widgets":[
		{"id":"w1","type":"switch","title":"Pump","layout":{"x":0,"y":0,"w":3,"h":2},"targets":[{"device":"a","pin":4},{"device":"b","pin":4}]},
		{"id":"w2","type":"chart","title":"Temp","layout":{"x":3,"y":0,"w":9,"h":4},"targets":[{"device":"a","telemetry":"sys.net.rssi"}],"options":{"range":"1h"}},
		{"id":"w3","type":"button","title":"Scene","layout":{"x":0,"y":2,"w":3,"h":1},"targets":[{"device":"a","pin":5,"value":500,"pwm":true},{"device":"b","param":"speed","value":3}]},
		{"id":"w4","type":"text","title":"Notes","layout":{"x":0,"y":3,"w":4,"h":2},"targets":[]},
		{"id":"w5","type":"led","title":"Up","layout":{"x":4,"y":4,"w":3,"h":2},"targets":[{"device":"a","presence":true},{"device":"b","loop":true}]}]}`)
	if errs := Validate(d); len(errs) != 0 {
		t.Fatalf("Validate = %v, want none", errs)
	}
}

func TestValidateRejects(t *testing.T) {
	for name, tc := range map[string]struct{ doc, want string }{
		"unknown type":     {`{"widgets":[{"id":"w1","type":"radar","layout":{"x":0,"y":0,"w":3,"h":2},"targets":[]}]}`, "unknown widget type"},
		"duplicate id":     {`{"widgets":[{"id":"w1","type":"text","layout":{"x":0,"y":0,"w":4,"h":2},"targets":[]},{"id":"w1","type":"text","layout":{"x":4,"y":0,"w":4,"h":2},"targets":[]}]}`, "duplicate id"},
		"empty id":         {`{"widgets":[{"id":"","type":"text","layout":{"x":0,"y":0,"w":4,"h":2},"targets":[]}]}`, "id must be"},
		"long title":       {`{"widgets":[{"id":"w1","type":"text","title":"` + strings.Repeat("x", 65) + `","layout":{"x":0,"y":0,"w":4,"h":2},"targets":[]}]}`, "title"},
		"past 12 columns":  {`{"widgets":[{"id":"w1","type":"text","layout":{"x":10,"y":0,"w":4,"h":2},"targets":[]}]}`, "12 columns"},
		"huge x":           {`{"widgets":[{"id":"w1","type":"text","layout":{"x":` + fmt.Sprint(math.MaxInt) + `,"y":0,"w":` + fmt.Sprint(math.MaxInt) + `,"h":2},"targets":[]}]}`, "12 columns"},
		"huge w":           {`{"widgets":[{"id":"w1","type":"text","layout":{"x":0,"y":0,"w":` + fmt.Sprint(math.MaxInt) + `,"h":2},"targets":[]}]}`, "12 columns"},
		"huge y":           {`{"widgets":[{"id":"w1","type":"text","layout":{"x":0,"y":` + fmt.Sprint(math.MaxInt) + `,"w":4,"h":2},"targets":[]}]}`, "1000 rows"},
		"under min size":   {`{"widgets":[{"id":"w1","type":"chart","layout":{"x":0,"y":0,"w":2,"h":2},"targets":[{"device":"a","telemetry":"t"}]}]}`, "at least 4×3"},
		"no targets":       {`{"widgets":[{"id":"w1","type":"switch","layout":{"x":0,"y":0,"w":3,"h":2},"targets":[]}]}`, "1 to 16 targets"},
		"too many":         {`{"widgets":[{"id":"w1","type":"gauge","layout":{"x":0,"y":0,"w":3,"h":3},"targets":[{"device":"a","pin":1},{"device":"a","pin":2},{"device":"a","pin":3},{"device":"a","pin":4},{"device":"a","pin":5}]}]}`, "1 to 4 targets"},
		"two sources":      {`{"widgets":[{"id":"w1","type":"value","layout":{"x":0,"y":0,"w":3,"h":2},"targets":[{"device":"a","pin":1,"telemetry":"t"}]}]}`, "exactly one source"},
		"no source":        {`{"widgets":[{"id":"w1","type":"value","layout":{"x":0,"y":0,"w":3,"h":2},"targets":[{"device":"a"}]}]}`, "exactly one source"},
		"wrong source":     {`{"widgets":[{"id":"w1","type":"switch","layout":{"x":0,"y":0,"w":3,"h":2},"targets":[{"device":"a","telemetry":"t"}]}]}`, "switch takes pin"},
		"no device":        {`{"widgets":[{"id":"w1","type":"value","layout":{"x":0,"y":0,"w":3,"h":2},"targets":[{"device":"","pin":1}]}]}`, "device"},
		"value off-button": {`{"widgets":[{"id":"w1","type":"switch","layout":{"x":0,"y":0,"w":3,"h":2},"targets":[{"device":"a","pin":1,"value":1}]}]}`, "only a button"},
		"button no value":  {`{"widgets":[{"id":"w1","type":"button","layout":{"x":0,"y":0,"w":3,"h":2},"targets":[{"device":"a","pin":1}]}]}`, "needs a value"},
		"text targets":     {`{"widgets":[{"id":"w1","type":"text","layout":{"x":0,"y":0,"w":4,"h":2},"targets":[{"device":"a","pin":1}]}]}`, "no targets"},
		"pwm off a pin":    {`{"widgets":[{"id":"w1","type":"button","layout":{"x":0,"y":0,"w":3,"h":2},"targets":[{"device":"a","param":"speed","value":1,"pwm":true}]}]}`, "pwm needs a pin"},
		"button value 2":   {`{"widgets":[{"id":"w1","type":"button","layout":{"x":0,"y":0,"w":3,"h":2},"targets":[{"device":"a","pin":1,"value":2}]}]}`, "sends 0 or 1"},
		"button value -1":  {`{"widgets":[{"id":"w1","type":"button","layout":{"x":0,"y":0,"w":3,"h":2},"targets":[{"device":"a","pin":1,"value":-1}]}]}`, "sends 0 or 1"},
		"pwm value 1001":   {`{"widgets":[{"id":"w1","type":"button","layout":{"x":0,"y":0,"w":3,"h":2},"targets":[{"device":"a","pin":1,"value":1001,"pwm":true}]}]}`, "sends 0 to 1000"},
		"negative pin":     {`{"widgets":[{"id":"w1","type":"value","layout":{"x":0,"y":0,"w":3,"h":2},"targets":[{"device":"a","pin":-1}]}]}`, "pin"},
	} {
		t.Run(name, func(t *testing.T) {
			errs := Validate(doc(t, tc.doc))
			if len(errs) == 0 || !strings.Contains(errs.Error(), tc.want) {
				t.Fatalf("Validate = %v, want an error containing %q", errs, tc.want)
			}
			if errs[0].Widget == "" && name != "empty id" {
				t.Errorf("error %v names no widget", errs[0])
			}
		})
	}
}

func TestValidateWidgetCap(t *testing.T) {
	var d Doc
	for i := range MaxWidgets + 1 {
		d.Widgets = append(d.Widgets, Widget{ID: fmt.Sprintf("w%d", i), Type: "text", Layout: Layout{W: 2, H: 1, Y: i}})
	}
	if errs := Validate(d); len(errs) == 0 || !strings.Contains(errs.Error(), "at most") {
		t.Fatalf("Validate = %v, want the widget cap", errs)
	}
}

func TestValidateFollowCap(t *testing.T) {
	var d Doc
	for i := range MaxFollow + 1 {
		d.Widgets = append(d.Widgets, Widget{ID: fmt.Sprintf("w%d", i), Type: "value", Layout: Layout{W: 2, H: 2, Y: i * 2},
			Targets: []Target{{Device: fmt.Sprintf("d%d", i), Telemetry: "t"}}})
	}
	errs := Validate(d)
	if len(errs) != 1 || errs[0].Widget != fmt.Sprintf("w%d", MaxFollow) || !strings.Contains(errs[0].Message, "telemetry from at most 32 devices per panel") {
		t.Fatalf("Validate = %v, want the follow cap on the 33rd widget", errs)
	}
	// The same device on every widget counts once.
	d.Widgets = d.Widgets[:0]
	for i := range MaxFollow + 1 {
		d.Widgets = append(d.Widgets, Widget{ID: fmt.Sprintf("w%d", i), Type: "value", Layout: Layout{W: 2, H: 2, Y: i * 2},
			Targets: []Target{{Device: "same", Telemetry: "t"}}})
	}
	if errs := Validate(d); len(errs) != 0 {
		t.Fatalf("Validate = %v, want none for one device", errs)
	}
}
