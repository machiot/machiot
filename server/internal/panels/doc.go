package panels

import (
	_ "embed"
	"encoding/json"
)

const Cols = 12

const MaxRows = 1000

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

type Spec struct {
	Kind    string   `json:"kind"`
	Sources []string `json:"sources"`
	Min     int      `json:"min"`
	Max     int      `json:"max"`
	Size    [2]int   `json:"size"`
	MinSize [2]int   `json:"minSize"`
}

//go:embed widgets.json
var widgetsJSON []byte

var Registry = func() map[string]Spec {
	var m map[string]Spec
	if err := json.Unmarshal(widgetsJSON, &m); err != nil {
		panic("panels: widgets.json: " + err.Error())
	}
	return m
}()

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
