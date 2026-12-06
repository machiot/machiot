package api

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/machiot/machiot/server/internal/users"
)

func TestDeviceRoutes(t *testing.T) {
	f := testAPI(t)
	viewer := f.token(t, users.Viewer, users.ScopeDevicesRead)
	admin := f.token(t, users.Admin, users.ScopeDevicesRead, users.ScopeDevicesWrite)
	id := f.device(t, "lab-1")

	res := do(t, f.srv, "GET", "/api/v1/devices", viewer, "")
	list, _ := res.body["devices"].([]any)
	if res.status != http.StatusOK || len(list) != 1 {
		t.Fatalf("list: %d %v", res.status, res.body)
	}
	d := list[0].(map[string]any)
	if d["id"] != id || d["name"] != "lab-1" || d["board"] != "esp32-devkit" || d["status"] != "active" || d["online"] != false {
		t.Fatalf("device JSON %v", d)
	}
	if _, leaked := d["org_id"]; leaked {
		t.Fatalf("device JSON has org_id: %v", d)
	}

	if res := do(t, f.srv, "GET", "/api/v1/devices/"+id, viewer, ""); res.status != http.StatusOK || res.body["id"] != id {
		t.Fatalf("get: %d %v", res.status, res.body)
	}
	if res := do(t, f.srv, "GET", "/api/v1/devices/01NOSUCHDEVICE0000000000000", viewer, ""); res.status != http.StatusNotFound || res.body["code"] != "not_found" {
		t.Fatalf("get missing: %d %v", res.status, res.body)
	}

	// Provisioning tokens: admin only, board checked, secret not cached.
	if res := do(t, f.srv, "POST", "/api/v1/provisioning-tokens", viewer, `{"board":"esp32-devkit"}`); res.status != http.StatusForbidden {
		t.Fatalf("viewer token create: %d, want 403", res.status)
	}
	res = do(t, f.srv, "POST", "/api/v1/provisioning-tokens", admin, `{"board":"esp32-devkit","name":"lab-2"}`)
	if res.status != http.StatusCreated || res.body["token"] == "" || res.body["expires_at"] == nil {
		t.Fatalf("token create: %d %v", res.status, res.body)
	}
	if cc := res.header.Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("Cache-Control %q", cc)
	}
	if _, err := f.deps.Devices.Provision(ctx, res.body["token"].(string), "esp32-devkit", "1.0.0"); err != nil {
		t.Fatalf("the returned token does not provision: %v", err)
	}
	if res := do(t, f.srv, "POST", "/api/v1/provisioning-tokens", admin, `{"board":"no-such-board"}`); res.status != http.StatusUnprocessableEntity || res.body["code"] != "unknown_board" {
		t.Fatalf("unknown board: %d %v", res.status, res.body)
	}
	longName := fmt.Sprintf(`{"board":"esp32-devkit","name":"%s"}`, strings.Repeat("n", 101))
	for _, body := range []string{`{}`, `{"board":"esp32-devkit","org_id":"x"}`, longName} {
		if res := do(t, f.srv, "POST", "/api/v1/provisioning-tokens", admin, body); res.status != http.StatusBadRequest {
			t.Fatalf("body %.60s...: %d, want 400", body, res.status)
		}
	}

	// Rename: admin only; the name is trimmed, bounded and recorded.
	if res := do(t, f.srv, "PATCH", "/api/v1/devices/"+id, viewer, `{"name":"Pump"}`); res.status != http.StatusForbidden {
		t.Fatalf("viewer rename: %d, want 403", res.status)
	}
	if res := do(t, f.srv, "PATCH", "/api/v1/devices/"+id, admin, `{"name":"  Pump  "}`); res.status != http.StatusOK || res.body["name"] != "Pump" {
		t.Fatalf("rename: %d %v", res.status, res.body)
	}
	if res := do(t, f.srv, "GET", "/api/v1/devices/"+id, viewer, ""); res.body["name"] != "Pump" {
		t.Fatalf("after rename: %v", res.body)
	}
	for _, body := range []string{`{}`, `{"name":"   "}`, `{"name":"a\nb"}`, fmt.Sprintf(`{"name":"%s"}`, strings.Repeat("n", 101))} {
		if res := do(t, f.srv, "PATCH", "/api/v1/devices/"+id, admin, body); res.status != http.StatusBadRequest {
			t.Fatalf("rename body %.40s: %d, want 400", body, res.status)
		}
	}
	if res := do(t, f.srv, "PATCH", "/api/v1/devices/01NOSUCHDEVICE0000000000000", admin, `{"name":"x"}`); res.status != http.StatusNotFound {
		t.Fatalf("rename missing: %d, want 404", res.status)
	}

	// Revoke: admin only; afterwards the device is listed as revoked.
	if res := do(t, f.srv, "DELETE", "/api/v1/devices/"+id, viewer, ""); res.status != http.StatusForbidden {
		t.Fatalf("viewer revoke: %d, want 403", res.status)
	}
	if res := do(t, f.srv, "DELETE", "/api/v1/devices/"+id, admin, ""); res.status != http.StatusNoContent {
		t.Fatalf("revoke: %d %v", res.status, res.body)
	}
	if res := do(t, f.srv, "GET", "/api/v1/devices/"+id, viewer, ""); res.body["status"] != "revoked" {
		t.Fatalf("after revoke: %v", res.body)
	}
	if res := do(t, f.srv, "DELETE", "/api/v1/devices/01NOSUCHDEVICE0000000000000", admin, ""); res.status != http.StatusNotFound {
		t.Fatalf("revoke missing: %d, want 404", res.status)
	}
}
