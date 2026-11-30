package api

import (
	"net/http"
	"strings"
	"testing"

	"github.com/machiot/machiot/server/internal/users"
)

func TestListCommands(t *testing.T) {
	f := testAPI(t)
	viewer := f.token(t, users.Viewer, users.ScopeDevicesRead)
	operator := f.token(t, users.Operator, users.ScopeDevicesRead, users.ScopeCommandsWrite)
	id := f.device(t, "lab-1")
	path := "/api/v1/devices/" + id + "/commands"

	res := do(t, f.srv, "GET", path, viewer, "")
	if list, ok := res.body["commands"].([]any); res.status != http.StatusOK || !ok || len(list) != 0 {
		t.Fatalf("empty list: %d %v", res.status, res.body)
	}
	if r := do(t, f.srv, "POST", path, operator, `{"name":"ping"}`); r.status != http.StatusCreated {
		t.Fatalf("send: %d %v", r.status, r.body)
	}
	res = do(t, f.srv, "GET", path, viewer, "")
	list, _ := res.body["commands"].([]any)
	if res.status != http.StatusOK || len(list) != 1 || list[0].(map[string]any)["name"] != "ping" {
		t.Fatalf("list: %d %v", res.status, res.body)
	}
	if r := do(t, f.srv, "GET", "/api/v1/devices/01NOSUCHDEVICE0000000000000/commands", viewer, ""); r.status != http.StatusNotFound {
		t.Fatalf("missing device: %d, want 404", r.status)
	}
}

func TestCommandRoutes(t *testing.T) {
	f := testAPI(t)
	viewer := f.token(t, users.Viewer, users.ScopeDevicesRead)
	operator := f.token(t, users.Operator, users.ScopeDevicesRead, users.ScopeCommandsWrite)
	id := f.device(t, "lab-1")
	const missing = "01NOSUCHDEVICE0000000000000"

	// No pin state yet.
	res := do(t, f.srv, "GET", "/api/v1/devices/"+id+"/pins", viewer, "")
	if pins, ok := res.body["pins"].([]any); res.status != http.StatusOK || !ok || len(pins) != 0 {
		t.Fatalf("pins before: %d %v", res.status, res.body)
	}
	if res := do(t, f.srv, "GET", "/api/v1/devices/"+missing+"/pins", viewer, ""); res.status != http.StatusNotFound {
		t.Fatalf("pins of a missing device: %d, want 404", res.status)
	}

	// Sending: operator only, validated, device checked.
	if res := do(t, f.srv, "POST", "/api/v1/devices/"+id+"/commands", viewer, `{"name":"ping"}`); res.status != http.StatusForbidden {
		t.Fatalf("viewer send: %d, want 403", res.status)
	}
	if res := do(t, f.srv, "POST", "/api/v1/devices/"+id+"/commands", operator, `{"name":"pin.mode","args":{"p":2,"m":"output"}}`); res.status != http.StatusCreated {
		t.Fatalf("send pin.mode: %d %v", res.status, res.body)
	}
	res = do(t, f.srv, "POST", "/api/v1/devices/"+id+"/commands", operator, `{"name":"pin.write","args":{"p":2,"v":1},"ttl_seconds":60}`)
	if res.status != http.StatusCreated || res.body["status"] != "pending" || res.body["device_id"] != id || res.body["result"] != nil {
		t.Fatalf("send: %d %v", res.status, res.body)
	}
	if by, _ := res.body["created_by"].(string); !strings.HasPrefix(by, "token:") {
		t.Fatalf("created_by %q, want token:<id>", by)
	}
	cmdID := res.body["id"].(string)
	for body, code := range map[string]string{
		`{"name":"ota.start"}`:                     "invalid_command",
		`{"name":"pin.write","args":{"p":2}}`:      "invalid_command",
		`{"name":"ping","ttl_seconds":999999999}`:  "invalid_command",
		`{"name":"ping","ttl_seconds":9223372037}`: "invalid_command",
		`{"name":"ping","ttl_seconds":-1}`:         "invalid_command",
		`{"name":"ping","device_id":"x"}`:          "invalid_request",
	} {
		if res := do(t, f.srv, "POST", "/api/v1/devices/"+id+"/commands", operator, body); res.status != http.StatusBadRequest || res.body["code"] != code {
			t.Fatalf("body %s: %d %v, want 400 %s", body, res.status, res.body, code)
		}
	}
	if res := do(t, f.srv, "POST", "/api/v1/devices/"+missing+"/commands", operator, `{"name":"ping"}`); res.status != http.StatusNotFound {
		t.Fatalf("send to a missing device: %d, want 404", res.status)
	}

	// Reading the command back, and the desired pin it set.
	if res := do(t, f.srv, "GET", "/api/v1/commands/"+cmdID, viewer, ""); res.status != http.StatusOK || res.body["name"] != "pin.write" {
		t.Fatalf("get command: %d %v", res.status, res.body)
	}
	if res := do(t, f.srv, "GET", "/api/v1/commands/01NOSUCHCOMMAND000000000000", viewer, ""); res.status != http.StatusNotFound {
		t.Fatalf("missing command: %d, want 404", res.status)
	}
	res = do(t, f.srv, "GET", "/api/v1/devices/"+id+"/pins", viewer, "")
	pins, _ := res.body["pins"].([]any)
	if len(pins) != 1 {
		t.Fatalf("pins after: %v", res.body)
	}
	p := pins[0].(map[string]any)
	if p["pin"] != float64(2) || p["mode"] != "output" || p["value"] != float64(1) || p["pending"] != true || p["reported_value"] != nil {
		t.Fatalf("pin JSON %v", p)
	}
}
