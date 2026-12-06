package api

import (
	"net/http"
	"testing"

	"github.com/machiot/machiot/server/internal/users"
)

const loopGraph = `{"nodes":[
	{"id":"door","type":"DIN","params":{"pin":4}},
	{"id":"set","type":"PARAM","params":{"name":"setpoint","default":0,"min":0,"max":1}},
	{"id":"hot","type":"GT"},
	{"id":"lamp","type":"DOUT","params":{"pin":2,"fail_safe":0}}],
	"wires":[{"from":"door","to":"hot","port":0},{"from":"set","to":"hot","port":1},{"from":"hot","to":"lamp","port":0}]}`

func TestLoopRoutes(t *testing.T) {
	f := testAPI(t)
	viewer := f.token(t, users.Viewer, users.ScopeDevicesRead)
	operator := f.token(t, users.Operator, users.ScopeDevicesRead, users.ScopeCommandsWrite)
	id := f.device(t, "lab-1")
	base := "/api/v1/devices/" + id + "/loop"

	if res := do(t, f.srv, "GET", base, viewer, ""); res.status != http.StatusNotFound {
		t.Fatalf("GET before deploy: %d", res.status)
	}
	if res := do(t, f.srv, "PUT", base, viewer, loopGraph); res.status != http.StatusForbidden {
		t.Fatalf("viewer PUT: %d, want 403", res.status)
	}
	res := do(t, f.srv, "PUT", base+"?dry_run=1", operator, loopGraph)
	if res.status != http.StatusOK || res.body["source_id"] == "" || res.body["bytes"] == nil {
		t.Fatalf("dry run: %d %v", res.status, res.body)
	}
	if res := do(t, f.srv, "GET", base, viewer, ""); res.status != http.StatusNotFound {
		t.Fatalf("a dry run stored a loop: %d", res.status)
	}
	res = do(t, f.srv, "PUT", base, operator, `{"nodes":[{"id":"x","type":"NOPE"}],"wires":[]}`)
	if res.status != http.StatusUnprocessableEntity || res.body["code"] != "compile_failed" {
		t.Fatalf("bad graph: %d %v", res.status, res.body)
	}
	if errs, _ := res.body["details"].(map[string]any)["errors"].([]any); len(errs) == 0 || errs[0].(map[string]any)["node"] != "x" {
		t.Fatalf("bad graph details: %v", res.body)
	}
	if res := do(t, f.srv, "PUT", base, operator, `{"nodes":[],"wires":[],"extra":1}`); res.status != http.StatusBadRequest {
		t.Fatalf("unknown key: %d %v", res.status, res.body)
	}

	res = do(t, f.srv, "PUT", base, operator, loopGraph)
	if res.status != http.StatusOK || res.body["run"] != true || res.body["device_id"] != id {
		t.Fatalf("deploy: %d %v", res.status, res.body)
	}
	if ps, _ := res.body["params"].([]any); len(ps) != 1 || ps[0].(map[string]any)["name"] != "setpoint" {
		t.Fatalf("deploy params: %v", res.body["params"])
	}
	// Wires run forward, ties in graph order: door, set, hot, lamp.
	if s, _ := res.body["slots"].(map[string]any); len(s) != 4 || s["door"] != float64(0) || s["lamp"] != float64(3) {
		t.Fatalf("deploy slots: %v", res.body["slots"])
	}

	if res := do(t, f.srv, "POST", base+"/run", operator, ""); res.status != http.StatusOK || res.body["run"] != true {
		t.Fatalf("run: %d %v", res.status, res.body)
	}
	// The loop build's hello: no gpio or pwm, so a pin command is feature_absent.
	if err := f.deps.Devices.MarkOnline(ctx, f.org, id, "1.0.0", 1, []string{"ota", "telem", "loop"}); err != nil {
		t.Fatal(err)
	}
	res = do(t, f.srv, "POST", "/api/v1/devices/"+id+"/commands", operator, `{"name":"pin.write","args":{"p":2,"v":1}}`)
	if res.status != http.StatusConflict || res.body["code"] != "feature_absent" {
		t.Fatalf("pin.write on a loop build: %d %v", res.status, res.body)
	}

	if res := do(t, f.srv, "PUT", base+"/params/nope", operator, `{"value":1}`); res.status != http.StatusNotFound {
		t.Fatalf("unknown param: %d", res.status)
	}
	if res := do(t, f.srv, "PUT", base+"/params/setpoint", operator, `{"value":5}`); res.status != http.StatusBadRequest {
		t.Fatalf("param out of range: %d", res.status)
	}
	res = do(t, f.srv, "PUT", base+"/params/setpoint", operator, `{"value":1}`)
	if ps, _ := res.body["params"].([]any); res.status != http.StatusOK || ps[0].(map[string]any)["value"] != float64(1) {
		t.Fatalf("param: %d %v", res.status, res.body)
	}
	if in, _ := res.body["inputs"].([]any); len(in) != 1 || in[0].(map[string]any)["pin"] != float64(4) {
		t.Fatalf("inputs: %v", res.body["inputs"])
	}
	for _, c := range []struct {
		path, body string
		want       int
	}{
		{"/inputs/4", `{"value":1}`, http.StatusAccepted},
		{"/inputs/4", `{"value":null}`, http.StatusAccepted},
		{"/inputs/4", `{"value":2}`, http.StatusBadRequest},  // a DIN takes 0 or 1
		{"/inputs/2", `{"value":1}`, http.StatusNotFound},    // an output, not an input
		{"/inputs/x", `{"value":1}`, http.StatusBadRequest},  // not a pin
	} {
		if res := do(t, f.srv, "PUT", base+c.path, operator, c.body); res.status != c.want {
			t.Fatalf("PUT %s %s: %d %v, want %d", c.path, c.body, res.status, res.body, c.want)
		}
	}
	if res := do(t, f.srv, "PUT", base+"/inputs/4", viewer, `{"value":1}`); res.status != http.StatusForbidden {
		t.Fatalf("viewer press: %d, want 403", res.status)
	}

	if res := do(t, f.srv, "DELETE", base, operator, ""); res.status != http.StatusNoContent {
		t.Fatalf("delete: %d", res.status)
	}
	if res := do(t, f.srv, "GET", base, viewer, ""); res.status != http.StatusNotFound {
		t.Fatalf("GET after delete: %d", res.status)
	}
	if res := do(t, f.srv, "POST", base+"/stop", operator, ""); res.status != http.StatusNotFound {
		t.Fatalf("stop after delete: %d", res.status)
	}
	// A direct build says hello with gpio again: its pin commands are accepted.
	if err := f.deps.Devices.MarkOnline(ctx, f.org, id, "1.0.0", 1, []string{"gpio", "ota"}); err != nil {
		t.Fatal(err)
	}
	if res := do(t, f.srv, "POST", "/api/v1/devices/"+id+"/commands", operator, `{"name":"pin.write","args":{"p":2,"v":1}}`); res.status != http.StatusCreated {
		t.Fatalf("pin.write after delete: %d %v", res.status, res.body)
	}
}

// A device whose build has no loop feature: every loop route that sends a command answers 409
// feature_absent, and DELETE still removes the stored loop.
func TestLoopRoutesWithoutLoopCap(t *testing.T) {
	f := testAPI(t)
	operator := f.token(t, users.Operator, users.ScopeDevicesRead, users.ScopeCommandsWrite)
	id := f.device(t, "lab-2")
	base := "/api/v1/devices/" + id + "/loop"
	if err := f.deps.Devices.MarkOnline(ctx, f.org, id, "1.0.0", 1, []string{"gpio", "ota"}); err != nil {
		t.Fatal(err)
	}
	if res := do(t, f.srv, "PUT", base, operator, loopGraph); res.status != http.StatusOK {
		t.Fatalf("save: %d %v", res.status, res.body)
	}
	for _, c := range []struct{ method, path, body string }{
		{"POST", base + "/run", ""},
		{"POST", base + "/stop", ""},
		{"PUT", base + "/params/setpoint", `{"value":1}`},
		{"PUT", base + "/inputs/4", `{"value":1}`},
	} {
		res := do(t, f.srv, c.method, c.path, operator, c.body)
		if res.status != http.StatusConflict || res.body["code"] != "feature_absent" {
			t.Fatalf("%s %s without the loop cap: %d %v, want 409 feature_absent", c.method, c.path, res.status, res.body)
		}
	}
	if res := do(t, f.srv, "DELETE", base, operator, ""); res.status != http.StatusNoContent {
		t.Fatalf("delete without the loop cap: %d %v", res.status, res.body)
	}
	if res := do(t, f.srv, "GET", base, operator, ""); res.status != http.StatusNotFound {
		t.Fatalf("GET after delete: %d", res.status)
	}
}
