package panels

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func ids(ws []Widget) string {
	var s []string
	for _, w := range ws {
		s = append(s, w.ID)
	}
	return strings.Join(s, " ")
}

func TestVisitorLevels(t *testing.T) {
	doc := Doc{Widgets: []Widget{
		{ID: "v", Type: "value", Layout: Layout{X: 0, Y: 0, W: 3, H: 2}},
		{ID: "t", Type: "text", Layout: Layout{X: 3, Y: 0, W: 3, H: 2}},
		{ID: "s", Type: "switch", Layout: Layout{X: 6, Y: 0, W: 3, H: 2}},
		{ID: "x", Type: "hologram", Layout: Layout{X: 9, Y: 0, W: 3, H: 2}}, // unknown type: never sent
	}}
	for _, c := range []struct {
		display, controls, public, unlocked string
		locked                              bool
	}{
		{Everyone, Everyone, "v t s", "v t s", false},
		{Everyone, Password, "v t", "v t s", true},
		{Everyone, Hidden, "v t", "v t", false},
		{Password, Everyone, "s", "v t s", true},
		{Password, Password, "", "v t s", true},
		{Password, Hidden, "", "v t", true},
		{Hidden, Everyone, "s", "s", false},
		{Hidden, Password, "", "s", true},
		{Hidden, Hidden, "", "", false},
	} {
		sh := Shared{Display: c.display, Controls: c.controls, Doc: doc}
		if got := ids(sh.Widgets(false)); got != c.public {
			t.Errorf("%s/%s public = %q, want %q", c.display, c.controls, got, c.public)
		}
		if got := ids(sh.Widgets(true)); got != c.unlocked {
			t.Errorf("%s/%s unlocked = %q, want %q", c.display, c.controls, got, c.unlocked)
		}
		if sh.Locked(false) != c.locked || sh.Locked(true) {
			t.Errorf("%s/%s locked = %v/%v, want %v/false", c.display, c.controls, sh.Locked(false), sh.Locked(true), c.locked)
		}
		if _, ok := sh.Widget(false, "s"); ok != strings.Contains(c.public, "s") {
			t.Errorf("%s/%s Widget(s) = %v", c.display, c.controls, ok)
		}
	}
}

func TestEffective(t *testing.T) {
	for _, c := range []struct {
		cap, level      string
		hasPw, controls bool
		want            string
	}{
		{CapFull, Password, false, false, Hidden},
		{CapFull, Password, true, true, Password},
		{CapFull, Everyone, false, true, Everyone},
		{CapView, Everyone, false, true, Hidden},
		{CapView, Everyone, false, false, Everyone},
		{CapOff, Everyone, false, false, Hidden},
	} {
		if got := effective(c.cap, c.level, c.hasPw, c.controls); got != c.want {
			t.Errorf("effective(%+v) = %s", c, got)
		}
	}
}

func TestPack(t *testing.T) {
	got := Pack([]Widget{
		{ID: "b", Layout: Layout{X: 0, Y: 6, W: 6, H: 2}},
		{ID: "a", Layout: Layout{X: 6, Y: 2, W: 6, H: 2}},
		{ID: "c", Layout: Layout{X: 4, Y: 9, W: 4, H: 1}},
	})
	want := []Widget{
		{ID: "a", Layout: Layout{X: 6, Y: 0, W: 6, H: 2}},
		{ID: "b", Layout: Layout{X: 0, Y: 0, W: 6, H: 2}},
		{ID: "c", Layout: Layout{X: 4, Y: 2, W: 4, H: 1}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Pack = %+v", got)
	}
}

func TestPublicHidesDevices(t *testing.T) {
	p4, p5 := 4, 5
	one := int64(1)
	got := Public([]Widget{
		{ID: "w1", Type: "button", Title: "Scene", Targets: []Target{
			{Device: "dev-a", Pin: &p4, Value: &one}, {Device: "dev-b", Pin: &p5, PWM: true, Value: &one}, {Device: "dev-a", Param: "speed", Value: &one}}},
		{ID: "w2", Type: "value", Targets: []Target{{Device: "dev-a", Telemetry: "temp"}}},
		{ID: "w3", Type: "led", Targets: []Target{{Device: "dev-a", Presence: true}, {Device: "dev-a", Loop: true}}},
	})
	b, _ := json.Marshal(got)
	if strings.Contains(string(b), "dev-") {
		t.Fatalf("device id leaked: %s", b)
	}
	want := []PublicTarget{{"w1.0", "Device 1 · pin 4", "pin"}, {"w1.1", "Device 2 · PWM 5", "pin"}, {"w1.2", "Device 1 · speed", "param"}}
	if !reflect.DeepEqual(got[0].Targets, want) {
		t.Fatalf("w1 targets = %+v", got[0].Targets)
	}
	if got[1].Targets[0] != (PublicTarget{"w2.0", "temp", "telemetry"}) {
		t.Fatalf("w2 = %+v", got[1].Targets)
	}
	if got[2].Targets[0].Label != "online" || got[2].Targets[1].Label != "loop" {
		t.Fatalf("w3 = %+v", got[2].Targets)
	}
}
