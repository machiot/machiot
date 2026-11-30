package api

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/machiot/machiot/server/internal/i2c/hd44780"
	"github.com/machiot/machiot/server/internal/i2c/ssd1306"
	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/users"
)

func TestI2CDeviceRoutes(t *testing.T) {
	f := testAPI(t)
	viewer := f.token(t, users.Viewer, users.ScopeDevicesRead)
	operator := f.token(t, users.Operator, users.ScopeDevicesRead, users.ScopeCommandsWrite)
	id := f.device(t, "lab-1") // esp32-devkit, which has the i2c cap
	path := "/api/v1/devices/" + id + "/i2c/devices"
	const missing = "/api/v1/devices/01NOSUCHDEVICE0000000000000/i2c/devices"
	list := func() []any {
		t.Helper()
		res := do(t, f.srv, "GET", path, viewer, "")
		devs, ok := res.body["devices"].([]any)
		if res.status != http.StatusOK || !ok {
			t.Fatalf("list: %d %v", res.status, res.body)
		}
		return devs
	}

	if devs := list(); len(devs) != 0 {
		t.Fatalf("list before attach: %v, want []", devs)
	}
	if res := do(t, f.srv, "POST", path, viewer, `{"addr":60,"driver":"ssd1306"}`); res.status != http.StatusForbidden {
		t.Fatalf("viewer attach: %d, want 403", res.status)
	}
	for _, body := range []string{`{"addr":7,"driver":"ssd1306"}`, `{"addr":60,"driver":"st7735"}`, `{"addr":60}`} {
		if res := do(t, f.srv, "POST", path, operator, body); res.status != http.StatusUnprocessableEntity || res.body["code"] != "invalid_device" {
			t.Fatalf("attach %s: %d %v, want 422 invalid_device", body, res.status, res.body)
		}
	}
	if res := do(t, f.srv, "POST", path, operator, `{"addr":60,"driver":"ssd1306","rotate":true}`); res.status != http.StatusBadRequest {
		t.Fatalf("unknown field: %d, want 400", res.status)
	}

	// The bus is off: attaching does not need it.
	res := do(t, f.srv, "POST", path, operator, `{"addr":60,"driver":"ssd1306"}`)
	if res.status != http.StatusCreated || res.body["addr"] != 60.0 || res.body["driver"] != "ssd1306" ||
		res.body["inited"] != false || res.body["created_at"] == nil {
		t.Fatalf("attach: %d %v", res.status, res.body)
	}
	if res := do(t, f.srv, "POST", path, operator, `{"addr":60,"driver":"ssd1306"}`); res.status != http.StatusConflict || res.body["code"] != "addr_taken" {
		t.Fatalf("attach twice: %d %v, want 409 addr_taken", res.status, res.body)
	}
	if devs := list(); len(devs) != 1 || devs[0].(map[string]any)["addr"] != 60.0 {
		t.Fatalf("list after attach: %v", devs)
	}

	if res := do(t, f.srv, "DELETE", path+"/60", viewer, ""); res.status != http.StatusForbidden {
		t.Fatalf("viewer detach: %d, want 403", res.status)
	}
	if res := do(t, f.srv, "DELETE", path+"/60", operator, ""); res.status != http.StatusNoContent {
		t.Fatalf("detach: %d %v", res.status, res.body)
	}
	for _, p := range []string{path + "/60", path + "/x"} {
		if res := do(t, f.srv, "DELETE", p, operator, ""); res.status != http.StatusNotFound || res.body["code"] != "not_found" {
			t.Fatalf("detach %s: %d %v, want 404 not_found", p, res.status, res.body)
		}
	}
	if devs := list(); len(devs) != 0 {
		t.Fatalf("list after detach: %v, want []", devs)
	}

	for _, c := range []struct{ method, path, body string }{
		{"GET", missing, ""},
		{"POST", missing, `{"addr":60,"driver":"ssd1306"}`},
		{"DELETE", missing + "/60", ""},
	} {
		if res := do(t, f.srv, c.method, c.path, operator, c.body); res.status != http.StatusNotFound {
			t.Fatalf("%s %s: %d, want 404", c.method, c.path, res.status)
		}
	}
}

// textOps returns the ops of each command in a text reply, checking that each
// is an i2c.xfer to 60.
func textOps(t *testing.T, res reply) [][]msg.I2COp {
	t.Helper()
	raw, _ := json.Marshal(res.body["commands"])
	var cs []struct {
		Name string `json:"name"`
		Args struct {
			A   int         `json:"a"`
			Ops []msg.I2COp `json:"ops"`
		} `json:"args"`
	}
	if err := json.Unmarshal(raw, &cs); err != nil {
		t.Fatalf("commands: %v (%v)", err, res.body)
	}
	out := make([][]msg.I2COp, 0, len(cs))
	for i, c := range cs {
		if c.Name != "i2c.xfer" || c.Args.A != 60 || len(c.Args.Ops) == 0 {
			t.Fatalf("command %d: %+v", i, c)
		}
		out = append(out, c.Args.Ops)
	}
	return out
}

func TestI2CTextRoute(t *testing.T) {
	f := testAPI(t)
	viewer := f.token(t, users.Viewer, users.ScopeDevicesRead)
	operator := f.token(t, users.Operator, users.ScopeDevicesRead, users.ScopeCommandsWrite)
	id := f.device(t, "lab-1") // esp32-devkit: bus 21/22, max_envelope 4096
	base := "/api/v1/devices/" + id + "/i2c"
	text := base + "/devices/60/text"
	const missing = "/api/v1/devices/01NOSUCHDEVICE0000000000000/i2c/devices/60/text"

	if res := do(t, f.srv, "POST", base+"/devices", operator, `{"addr":60,"driver":"ssd1306"}`); res.status != http.StatusCreated {
		t.Fatalf("attach: %d %v", res.status, res.body)
	}
	if res := do(t, f.srv, "POST", text, operator, `{"lines":["hello"]}`); res.status != http.StatusUnprocessableEntity || res.body["code"] != "device_mismatch" {
		t.Fatalf("bus off: %d %v, want 422 device_mismatch", res.status, res.body)
	}
	if res := do(t, f.srv, "PUT", base, operator, `{"sda":21,"scl":22,"hz":400000}`); res.status != http.StatusOK {
		t.Fatalf("bus on: %d %v", res.status, res.body)
	}

	if res := do(t, f.srv, "POST", text, viewer, `{"lines":["hello"]}`); res.status != http.StatusForbidden {
		t.Fatalf("viewer text: %d, want 403", res.status)
	}
	for _, body := range []string{`{"lines":["1","2","3","4","5","6","7","8","9"]}`, `{"lines":["0123456789012345678901"]}`} {
		if res := do(t, f.srv, "POST", text, operator, body); res.status != http.StatusUnprocessableEntity || res.body["code"] != "invalid_text" {
			t.Fatalf("text %s: %d %v, want 422 invalid_text", body, res.status, res.body)
		}
	}
	if res := do(t, f.srv, "POST", text, operator, `{"lines":[],"invert":true}`); res.status != http.StatusBadRequest {
		t.Fatalf("unknown field: %d, want 400", res.status)
	}
	for _, p := range []string{base + "/devices/61/text", base + "/devices/x/text", missing} {
		if res := do(t, f.srv, "POST", p, operator, `{"lines":["hello"]}`); res.status != http.StatusNotFound || res.body["code"] != "not_found" {
			t.Fatalf("text %s: %d %v, want 404 not_found", p, res.status, res.body)
		}
	}

	// Nothing has acked yet, so every text still starts with the init write.
	for _, body := range []string{`{"lines":["hello","world"]}`, `{}`} {
		res := do(t, f.srv, "POST", text, operator, body)
		if res.status != http.StatusCreated {
			t.Fatalf("text %s: %d %v", body, res.status, res.body)
		}
		if ops := textOps(t, res); len(ops) != 1 || !ssd1306.IsInit(ops[0][0]) {
			t.Fatalf("text %s on the ESP32: %d commands, want 1 starting with init", body, len(ops))
		}
	}

	// The ESP8266's max_envelope (2048) splits a frame in two, each with init.
	tok, err := f.deps.Devices.CreateToken(ctx, f.org, "esp8266-nodemcu", "lab-2")
	if err != nil {
		t.Fatal(err)
	}
	prov, err := f.deps.Devices.Provision(ctx, tok.Value, "esp8266-nodemcu", "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	base = "/api/v1/devices/" + prov.DeviceID + "/i2c"
	if res := do(t, f.srv, "PUT", base, operator, `{"sda":4,"scl":5,"hz":400000}`); res.status != http.StatusOK {
		t.Fatalf("esp8266 bus on: %d %v", res.status, res.body)
	}
	if res := do(t, f.srv, "POST", base+"/devices", operator, `{"addr":60,"driver":"ssd1306"}`); res.status != http.StatusCreated {
		t.Fatalf("esp8266 attach: %d %v", res.status, res.body)
	}
	res := do(t, f.srv, "POST", base+"/devices/60/text", operator, `{"lines":["hello"]}`)
	if res.status != http.StatusCreated {
		t.Fatalf("esp8266 text: %d %v", res.status, res.body)
	}
	ops := textOps(t, res)
	if len(ops) != 2 || !ssd1306.IsInit(ops[0][0]) || !ssd1306.IsInit(ops[1][0]) {
		t.Fatalf("esp8266 text: %d commands, want 2 each starting with init", len(ops))
	}

	// An LCD at 0x27: a full 20×4 text is one command, within the ESP8266's envelope.
	if res := do(t, f.srv, "POST", base+"/devices", operator, `{"addr":39,"driver":"hd44780"}`); res.status != http.StatusCreated {
		t.Fatalf("lcd attach: %d %v", res.status, res.body)
	}
	full := `{"lines":["01234567890123456789","01234567890123456789","01234567890123456789","01234567890123456789"]}`
	if res := do(t, f.srv, "POST", base+"/devices/39/text", operator, full); res.status != http.StatusCreated || len(res.body["commands"].([]any)) != 1 {
		t.Fatalf("lcd text: %d %v, want 201 with one command", res.status, res.body)
	}
	// Not inited yet, and a clear always re-inits: both start with the init write.
	for _, body := range []string{`{"lines":["hi"],"backlight":false}`, `{"lines":[]}`} {
		res := do(t, f.srv, "POST", base+"/devices/39/text", operator, body)
		raw, _ := json.Marshal(res.body["commands"])
		var cs []struct {
			Args msg.I2CXfer `json:"args"`
		}
		if err := json.Unmarshal(raw, &cs); err != nil || res.status != http.StatusCreated || len(cs) != 1 || !hd44780.IsInit(cs[0].Args.Ops[0]) {
			t.Fatalf("lcd text %s: %d %v, want one command starting with init", body, res.status, res.body)
		}
	}
	// An ADC is no display.
	if res := do(t, f.srv, "POST", base+"/devices", operator, `{"addr":72,"driver":"ads1115"}`); res.status != http.StatusCreated {
		t.Fatalf("adc attach: %d %v", res.status, res.body)
	}
	if res := do(t, f.srv, "POST", base+"/devices/72/text", operator, `{"lines":["hi"]}`); res.status != http.StatusUnprocessableEntity || res.body["code"] != "invalid_text" {
		t.Fatalf("adc text: %d %v, want 422 invalid_text", res.status, res.body)
	}
	// Nor are the RTC and the EEPROM.
	for _, d := range []struct{ addr, body string }{{"104", `{"addr":104,"driver":"ds3231"}`}, {"87", `{"addr":87,"driver":"at24c32"}`}} {
		if res := do(t, f.srv, "POST", base+"/devices", operator, d.body); res.status != http.StatusCreated {
			t.Fatalf("attach %s: %d %v", d.body, res.status, res.body)
		}
		if res := do(t, f.srv, "POST", base+"/devices/"+d.addr+"/text", operator, `{"lines":["hi"]}`); res.status != http.StatusUnprocessableEntity {
			t.Fatalf("text to %s: %d %v, want 422", d.addr, res.status, res.body)
		}
	}
	if res := do(t, f.srv, "POST", base+"/devices/39/text", operator, `{"lines":["1","2","3","4","5"]}`); res.status != http.StatusUnprocessableEntity || res.body["code"] != "invalid_text" {
		t.Fatalf("lcd five lines: %d %v, want 422 invalid_text", res.status, res.body)
	}
}

func TestI2CStreamRoute(t *testing.T) {
	f := testAPI(t)
	viewer := f.token(t, users.Viewer, users.ScopeDevicesRead)
	operator := f.token(t, users.Operator, users.ScopeDevicesRead, users.ScopeCommandsWrite)
	id := f.device(t, "lab-1") // esp32-devkit
	base := "/api/v1/devices/" + id + "/i2c"
	for _, body := range []string{`{"addr":72,"driver":"ads1115"}`, `{"addr":73,"driver":"ads1115"}`, `{"addr":60,"driver":"ssd1306"}`} {
		if res := do(t, f.srv, "POST", base+"/devices", operator, body); res.status != http.StatusCreated {
			t.Fatalf("attach %s: %d %v", body, res.status, res.body)
		}
	}
	patch := func(addr, body string) reply {
		t.Helper()
		return do(t, f.srv, "PATCH", base+"/devices/"+addr, operator, body)
	}

	if res := do(t, f.srv, "PATCH", base+"/devices/72", viewer, `{"range":2}`); res.status != http.StatusForbidden {
		t.Fatalf("viewer patch: %d, want 403", res.status)
	}
	if res := patch("72", `{"stream_ms":1000}`); res.status != http.StatusConflict || res.body["code"] != "bus_off" {
		t.Fatalf("stream with the bus off: %d %v, want 409 bus_off", res.status, res.body)
	}
	if res := do(t, f.srv, "PUT", base, operator, `{"sda":21,"scl":22,"hz":400000}`); res.status != http.StatusOK {
		t.Fatalf("bus on: %d %v", res.status, res.body)
	}
	for _, c := range []struct{ addr, body, code string }{
		{"60", `{"stream_ms":1000}`, "not_streamable"},
		{"72", `{"stream_ms":50}`, "invalid_stream"},
		{"72", `{"range":6}`, "invalid_stream"},
		{"72", `{"stream_ms":"fast"}`, "invalid_stream"},
	} {
		if res := patch(c.addr, c.body); res.status != http.StatusUnprocessableEntity || res.body["code"] != c.code {
			t.Errorf("patch %s %s: %d %v, want 422 %s", c.addr, c.body, res.status, res.body, c.code)
		}
	}
	if res := patch("99", `{"range":2}`); res.status != http.StatusNotFound {
		t.Fatalf("nothing at 99: %d, want 404", res.status)
	}
	if res := patch("72", `{"range":2,"gain":1}`); res.status != http.StatusBadRequest {
		t.Fatalf("unknown field: %d, want 400", res.status)
	}

	res := patch("72", `{"stream_ms":100,"range":2}`)
	if res.status != http.StatusOK || res.body["stream_ms"] != 100.0 || res.body["range"] != 2.0 {
		t.Fatalf("stream 72: %d %v", res.status, res.body)
	}
	if res := patch("73", `{"stream_ms":100}`); res.status != http.StatusUnprocessableEntity || res.body["code"] != "job_limit" {
		t.Fatalf("over the job limit: %d %v, want 422 job_limit", res.status, res.body)
	}
	if res := patch("72", `{"range":3}`); res.status != http.StatusOK || res.body["stream_ms"] != 100.0 || res.body["range"] != 3.0 {
		t.Fatalf("range only: %d %v, want stream_ms kept", res.status, res.body)
	}
	list := do(t, f.srv, "GET", base+"/devices", viewer, "")
	devs, _ := list.body["devices"].([]any)
	if len(devs) != 3 {
		t.Fatalf("list: %d %v", list.status, list.body)
	}
	d60, d72 := devs[0].(map[string]any), devs[1].(map[string]any) // by address
	if v, ok := d60["stream_ms"]; !ok || v != nil || d60["range"] != 1.0 || d72["stream_ms"] != 100.0 || d72["range"] != 3.0 {
		t.Fatalf("list = %v", devs)
	}
	if res := patch("72", `{"stream_ms":null}`); res.status != http.StatusOK || res.body["stream_ms"] != nil || res.body["range"] != 3.0 {
		t.Fatalf("stop: %d %v", res.status, res.body)
	}
	missing := "/api/v1/devices/01NOSUCHDEVICE0000000000000/i2c/devices/72"
	if res := do(t, f.srv, "PATCH", missing, operator, `{"range":2}`); res.status != http.StatusNotFound {
		t.Fatalf("missing device: %d, want 404", res.status)
	}
}
