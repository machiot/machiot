package api

import (
	"net/http"
	"testing"

	"github.com/machiot/machiot/server/internal/users"
)

func TestBusRoutes(t *testing.T) {
	f := testAPI(t)
	viewer := f.token(t, users.Viewer, users.ScopeDevicesRead)
	operator := f.token(t, users.Operator, users.ScopeDevicesRead, users.ScopeCommandsWrite)
	id := f.device(t, "lab-1") // esp32-devkit: SDA 21, SCL 22
	path := "/api/v1/devices/" + id + "/i2c"
	const missing = "/api/v1/devices/01NOSUCHDEVICE0000000000000/i2c"
	send := func(body string) reply {
		return do(t, f.srv, "POST", "/api/v1/devices/"+id+"/commands", operator, body)
	}

	if res := do(t, f.srv, "GET", path, viewer, ""); res.status != http.StatusOK || len(res.body) != 0 {
		t.Fatalf("no bus yet: %d %v, want 200 {}", res.status, res.body)
	}
	if res := send(`{"name":"i2c.scan"}`); res.status != http.StatusUnprocessableEntity || res.body["code"] != "device_mismatch" {
		t.Fatalf("scan with the bus off: %d %v, want 422 device_mismatch", res.status, res.body)
	}
	if res := do(t, f.srv, "PUT", path, viewer, `{"sda":21,"scl":22,"hz":400000}`); res.status != http.StatusForbidden {
		t.Fatalf("viewer put: %d, want 403", res.status)
	}
	for _, body := range []string{`{"sda":4,"scl":5,"hz":400000}`, `{"sda":21,"scl":22}`} {
		if res := do(t, f.srv, "PUT", path, operator, body); res.status != http.StatusUnprocessableEntity || res.body["code"] != "invalid_bus" {
			t.Fatalf("put %s: %d %v, want 422 invalid_bus", body, res.status, res.body)
		}
	}
	if res := do(t, f.srv, "PUT", path, operator, `{"sda":21,"scl":22,"hz":400000,"pullups":true}`); res.status != http.StatusBadRequest {
		t.Fatalf("unknown field: %d, want 400", res.status)
	}
	if res := send(`{"name":"pin.mode","args":{"p":21,"m":"output"}}`); res.status != http.StatusCreated {
		t.Fatalf("pin.mode 21 before the bus: %d %v", res.status, res.body)
	}
	if res := do(t, f.srv, "PUT", path, operator, `{"sda":21,"scl":22,"hz":400000}`); res.status != http.StatusUnprocessableEntity || res.body["code"] != "invalid_bus" {
		t.Fatalf("put over an output pin: %d %v, want 422 invalid_bus", res.status, res.body)
	}
	if res := send(`{"name":"pin.mode","args":{"p":21,"m":"input"}}`); res.status != http.StatusCreated {
		t.Fatalf("pin.mode 21 input: %d %v", res.status, res.body)
	}

	res := do(t, f.srv, "PUT", path, operator, `{"sda":21,"scl":22,"hz":400000}`)
	desired, _ := res.body["desired"].(map[string]any)
	if res.status != http.StatusOK || desired["sda"] != 21.0 || desired["hz"] != 400000.0 || res.body["pending"] != true || res.body["reported"] != nil {
		t.Fatalf("put: %d %v", res.status, res.body)
	}
	if res := do(t, f.srv, "GET", path, viewer, ""); res.status != http.StatusOK || res.body["desired"] == nil || res.body["updated_at"] == nil {
		t.Fatalf("get after put: %d %v", res.status, res.body)
	}
	if res := send(`{"name":"pin.mode","args":{"p":21,"m":"output"}}`); res.status != http.StatusUnprocessableEntity || res.body["code"] != "device_mismatch" {
		t.Fatalf("pin.mode on SDA: %d %v, want 422 device_mismatch", res.status, res.body)
	}
	if res := send(`{"name":"i2c.scan"}`); res.status != http.StatusCreated {
		t.Fatalf("scan with the bus on: %d %v", res.status, res.body)
	}

	if res := do(t, f.srv, "DELETE", path, operator, ""); res.status != http.StatusOK || res.body["desired"] != nil {
		t.Fatalf("delete: %d %v", res.status, res.body)
	}
	if res := send(`{"name":"i2c.scan"}`); res.status != http.StatusUnprocessableEntity {
		t.Fatalf("scan after delete: %d, want 422", res.status)
	}
	for _, m := range []string{"GET", "PUT", "DELETE"} {
		if res := do(t, f.srv, m, missing, operator, `{"sda":21,"scl":22,"hz":400000}`); res.status != http.StatusNotFound {
			t.Fatalf("%s of a missing device: %d, want 404", m, res.status)
		}
	}
}

func TestPinsListShowsTheBus(t *testing.T) {
	f := testAPI(t)
	viewer := f.token(t, users.Viewer, users.ScopeDevicesRead)
	operator := f.token(t, users.Operator, users.ScopeDevicesRead, users.ScopeCommandsWrite)
	id := f.device(t, "lab-1")
	if res := do(t, f.srv, "POST", "/api/v1/devices/"+id+"/commands", operator, `{"name":"pin.mode","args":{"p":23,"m":"output"}}`); res.status != http.StatusCreated {
		t.Fatalf("pin.mode 23: %d %v", res.status, res.body)
	}
	if res := do(t, f.srv, "PUT", "/api/v1/devices/"+id+"/i2c", operator, `{"sda":21,"scl":22,"hz":100000}`); res.status != http.StatusOK {
		t.Fatalf("put: %d %v", res.status, res.body)
	}
	res := do(t, f.srv, "GET", "/api/v1/devices/"+id+"/pins", viewer, "")
	list, _ := res.body["pins"].([]any)
	if res.status != http.StatusOK || len(list) != 3 {
		t.Fatalf("pins: %d %v, want 21, 22 and 23", res.status, res.body)
	}
	for i, want := range []struct {
		pin      float64
		reserved any
	}{{21, "I2C bus"}, {22, "I2C bus"}, {23, nil}} {
		p := list[i].(map[string]any)
		if p["pin"] != want.pin || p["reserved"] != want.reserved {
			t.Fatalf("pins[%d] = %v, want pin %v reserved %v", i, p, want.pin, want.reserved)
		}
	}

	if res := do(t, f.srv, "DELETE", "/api/v1/devices/"+id+"/i2c", operator, ""); res.status != http.StatusOK {
		t.Fatalf("delete: %d", res.status)
	}
	res = do(t, f.srv, "GET", "/api/v1/devices/"+id+"/pins", viewer, "")
	if list, _ := res.body["pins"].([]any); len(list) != 1 {
		t.Fatalf("pins after delete: %v, want only 23", res.body)
	}
}
