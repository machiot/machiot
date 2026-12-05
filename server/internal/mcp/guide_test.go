package mcp

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestLoopGuide(t *testing.T) {
	g := loopGuideText()
	for _, want := range []string{"| `DOUT` |", "Params by type", "\"wires\"", "check_loop", "REMOTE"} {
		if !strings.Contains(g, want) {
			t.Errorf("guide lacks %q", want)
		}
	}
	if strings.Contains(g, "## User guide") || strings.Contains(g, "## Firmware") {
		t.Error("guide holds sections it should cut")
	}
}

// The worked example in the preface must compile.
func TestLoopGuideExampleCompiles(t *testing.T) {
	f := newFixture(t)
	id := f.device(t, "plant")
	authz := f.token(t, "operator", "devices:read", "commands:write")
	start := strings.Index(guidePreface, "```json\n") + len("```json\n")
	end := strings.Index(guidePreface[start:], "```") + start
	var g map[string]any
	if err := json.Unmarshal([]byte(guidePreface[start:end]), &g); err != nil {
		t.Fatal(err)
	}
	g["device_id"] = id
	raw, _ := json.Marshal(g)
	var check tool
	for _, tl := range tools {
		if tl.name == "check_loop" {
			check = tl
		}
	}
	m, target, body, err := check.request(raw)
	if err != nil {
		t.Fatal(err)
	}
	status, reply := f.x.do(ctx, authz, m, target, body)
	if status != 200 {
		t.Fatalf("%d %s", status, reply)
	}
}
