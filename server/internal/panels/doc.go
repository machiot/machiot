// Package panels stores the pages org members build from widgets (docs/panels.md).
package panels

import (
	_ "embed"
	"encoding/json"
)

// Cols is the grid width.
const Cols = 12

// MaxRows caps a panel's height in grid rows.
const MaxRows = 1000

// Doc is a panel's widgets and layout, saved whole.
type Doc struct {
	Widgets []Widget `json:"widgets"`
}

type Widget struct {
	ID      string          `json:"id"`
	Type    string          `json:"type"`
	Title   string          `json:"title"`
	Layout  Layout          `json:"layout"`
	Targets []Target        `json:"targets"`
	Options json.RawMessage `json:"options,omitempty"`
}

type Layout struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"w"`
	H int `json:"h"`
}

// Target is a device plus exactly one source. Value and PWM are what a button sends.
type Target struct {
	Device    string `json:"device"`
	Pin       *int   `json:"pin,omitempty"`
	Telemetry string `json:"telemetry,omitempty"`
	Presence  bool   `json:"presence,omitempty"`
	Loop      bool   `json:"loop,omitempty"`
	Param     string `json:"param,omitempty"`
	Value     *int64 `json:"value,omitempty"`
	PWM       bool   `json:"pwm,omitempty"`
}

// Sources lists the source kinds set on t; a valid target has exactly one.
func (t Target) Sources() []string {
	var s []string
	if t.Pin != nil {
		s = append(s, "pin")
	}
	if t.Telemetry != "" {
		s = append(s, "telemetry")
	}
	if t.Presence {
		s = append(s, "presence")
	}
	if t.Loop {
		s = append(s, "loop")
	}
	if t.Param != "" {
		s = append(s, "param")
	}
	return s
}

// Spec is one widget type's rules, from widgets.json.
type Spec struct {
	Kind    string   `json:"kind"` // display, control or layout
	Sources []string `json:"sources"`
	Min     int      `json:"min"`
	Max     int      `json:"max"`
	Size    [2]int   `json:"size"`    // default w, h
	MinSize [2]int   `json:"minSize"` // minimum w, h
}

//go:embed widgets.json
var widgetsJSON []byte

// Registry is every widget type. widgets.json is shared with web/src/features/panels/widgets/registry.ts.
var Registry = func() map[string]Spec {
	var m map[string]Spec
	if err := json.Unmarshal(widgetsJSON, &m); err != nil {
		panic("panels: widgets.json: " + err.Error())
	}
	return m
}()

// Devices lists the device IDs d's targets name, without repeats.
func Devices(d Doc) []string {
	seen := map[string]bool{}
	var out []string
	for _, w := range d.Widgets {
		for _, t := range w.Targets {
			if !seen[t.Device] {
				seen[t.Device] = true
				out = append(out, t.Device)
			}
		}
	}
	return out
}
