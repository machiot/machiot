package api

import (
	"fmt"
	"testing"

	"github.com/machiot/machiot/server/internal/users"
)

func TestRolloutRoutes(t *testing.T) {
	f := testAPI(t)
	admin := f.token(t, users.Admin, users.ScopeOTAWrite)
	op := f.token(t, users.Operator, users.ScopeOTAWrite, users.ScopeDevicesRead)
	viewer := f.token(t, users.Viewer, users.ScopeDevicesRead)
	image := "firmware image"
	st, fw := upload(t, f, admin, "board=esp32-devkit&version=1.1.0", f.sign([]byte(image)), image)
	if st != 201 {
		t.Fatalf("upload: %d %v", st, fw)
	}
	a, b := f.device(t, "a"), f.device(t, "b") // offline, so their jobs stay queued
	body := fmt.Sprintf(`{"firmware_id":%q,"devices":[%q,%q]}`, fw["id"], a, b)

	if r := do(t, f.srv, "POST", "/api/v1/rollouts", viewer, body); r.status != 403 {
		t.Fatalf("viewer create: %d", r.status)
	}
	for name, c := range map[string]struct {
		body   string
		status int
		code   string
	}{
		"no firmware_id": {`{}`, 400, "invalid_request"},
		"unknown image":  {`{"firmware_id":"nope"}`, 404, "not_found"},
		"unknown device": {fmt.Sprintf(`{"firmware_id":%q,"devices":["nope"]}`, fw["id"]), 400, "invalid_request"},
	} {
		if r := do(t, f.srv, "POST", "/api/v1/rollouts", op, c.body); r.status != c.status || r.body["code"] != c.code {
			t.Errorf("%s: %d %v", name, r.status, r.body)
		}
	}
	r := do(t, f.srv, "POST", "/api/v1/rollouts", op, body)
	jobs, _ := r.body["jobs"].(map[string]any)
	if r.status != 201 || r.body["status"] != "running" || r.body["version"] != "1.1.0" || jobs["queued"] != float64(2) {
		t.Fatalf("create: %d %v", r.status, r.body)
	}
	id := r.body["id"].(string)
	if r := do(t, f.srv, "POST", "/api/v1/rollouts", op, body); r.status != 409 || r.body["code"] != "no_devices" {
		t.Fatalf("again: %d %v", r.status, r.body)
	}

	if r := do(t, f.srv, "GET", "/api/v1/rollouts", viewer, ""); r.status != 200 || len(r.body["rollouts"].([]any)) != 1 {
		t.Fatalf("list: %d %v", r.status, r.body)
	}
	if r := do(t, f.srv, "GET", "/api/v1/rollouts/"+id, viewer, ""); r.status != 200 || r.body["firmware_id"] != fw["id"] {
		t.Fatalf("get: %d %v", r.status, r.body)
	}
	if r := do(t, f.srv, "GET", "/api/v1/rollouts/"+id+"/jobs", viewer, ""); r.status != 200 || len(r.body["jobs"].([]any)) != 2 {
		t.Fatalf("jobs: %d %v", r.status, r.body)
	}
	for _, p := range []string{"GET /api/v1/rollouts/nope", "GET /api/v1/rollouts/nope/jobs", "POST /api/v1/rollouts/nope/cancel"} {
		var method, path string
		fmt.Sscan(p, &method, &path)
		if r := do(t, f.srv, method, path, op, ""); r.status != 404 || r.body["code"] != "not_found" {
			t.Errorf("%s: %d %v", p, r.status, r.body)
		}
	}
	if r := do(t, f.srv, "POST", "/api/v1/rollouts/"+id+"/cancel", viewer, ""); r.status != 403 {
		t.Fatalf("viewer cancel: %d", r.status)
	}
	r = do(t, f.srv, "POST", "/api/v1/rollouts/"+id+"/cancel", op, "")
	jobs, _ = r.body["jobs"].(map[string]any)
	if r.status != 200 || r.body["status"] != "cancelled" || jobs["cancelled"] != float64(2) {
		t.Fatalf("cancel: %d %v", r.status, r.body)
	}
}
