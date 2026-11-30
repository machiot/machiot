package app

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/machiot/machiot/profiles"
	"github.com/machiot/machiot/server/internal/sim"
)

// TestTelemetryEndToEnd: a simulated device's telemetry reaches the query API.
func TestTelemetryEndToEnd(t *testing.T) {
	ia := startIsolation(t)
	prof, err := profiles.Load("esp32-devkit")
	if err != nil {
		t.Fatal(err)
	}
	s, err := sim.Start(sim.Options{URL: "ws" + ia.srv.URL[len("http"):] + "/v1/device/ws",
		DeviceID: ia.a.device, Secret: ia.a.deviceSecret, Profile: prof, FW: "0.0.0-sim", TelemetryEvery: 200 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)

	path := "/api/v1/devices/" + ia.a.device + "/telemetry?key=sim.temp&key=sys.rssi"
	deadline := time.Now().Add(10 * time.Second)
	for {
		st, b := ia.send(t, ia.a, "cookie", "GET", path, "")
		var r struct {
			Series []struct {
				Key    string `json:"key"`
				Points []any  `json:"points"`
			} `json:"series"`
		}
		_ = json.Unmarshal([]byte(b), &r)
		if st == http.StatusOK && len(r.Series) == 2 && len(r.Series[0].Points) > 0 && len(r.Series[1].Points) > 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("no telemetry after 10 s: %d %s", st, b)
		}
		time.Sleep(100 * time.Millisecond)
	}
}
