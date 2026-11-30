package api

import (
	"net/http"
	"testing"

	"github.com/machiot/machiot/server/internal/devices"
	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/users"
)

func TestAlertRoutes(t *testing.T) {
	f := testAPI(t)
	id := f.device(t, "hot")
	if err := f.deps.Alerts.Check(ctx, devices.Device{ID: id, OrgID: f.org, Board: "esp32-devkit"}, msg.Stats{Mem: &msg.MemStats{Min: 1}}); err != nil {
		t.Fatal(err)
	}
	viewer := f.token(t, users.Viewer, users.ScopeDevicesRead)
	r := do(t, f.srv, "GET", "/api/v1/alerts?open=true&device="+id, viewer, "")
	list, _ := r.body["alerts"].([]any)
	if r.status != http.StatusOK || len(list) != 1 {
		t.Fatalf("list: %d %v", r.status, r.body)
	}
	alertID := list[0].(map[string]any)["id"].(string)

	if r := do(t, f.srv, "POST", "/api/v1/alerts/"+alertID+"/ack", viewer, ""); r.status != http.StatusForbidden {
		t.Fatalf("viewer ack: %d, want 403", r.status)
	}
	op := f.token(t, users.Operator, users.ScopeDevicesRead, users.ScopeDevicesWrite)
	r = do(t, f.srv, "POST", "/api/v1/alerts/"+alertID+"/ack", op, "")
	if r.status != http.StatusOK || r.body["acked_at"] == nil {
		t.Fatalf("ack: %d %v", r.status, r.body)
	}
	if r := do(t, f.srv, "GET", "/api/v1/alerts?open=true", viewer, ""); len(r.body["alerts"].([]any)) != 0 {
		t.Fatalf("open after ack: %v", r.body)
	}
	if r := do(t, f.srv, "GET", "/api/v1/alerts", viewer, ""); len(r.body["alerts"].([]any)) != 1 {
		t.Fatalf("all after ack: %v", r.body)
	}
	for path, code := range map[string]string{"/api/v1/alerts?open=maybe": "invalid_request", "/api/v1/alerts?limit=x": "invalid_request"} {
		if r := do(t, f.srv, "GET", path, viewer, ""); r.status != http.StatusBadRequest || r.body["code"] != code {
			t.Errorf("%s: %d %v", path, r.status, r.body)
		}
	}
	if r := do(t, f.srv, "POST", "/api/v1/alerts/nope/ack", op, ""); r.status != http.StatusNotFound || r.body["code"] != "not_found" {
		t.Fatalf("unknown ack: %d %v", r.status, r.body)
	}
}
