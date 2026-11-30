package app

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/machiot/machiot/profiles"
	"github.com/machiot/machiot/server/internal/sim"
)

// TestStatsEndToEnd: a simulated device's stats reach the telemetry API as
// sys.* keys.
func TestStatsEndToEnd(t *testing.T) {
	ia := startIsolation(t)
	prof, err := profiles.Load("esp32-devkit")
	if err != nil {
		t.Fatal(err)
	}
	s, err := sim.Start(sim.Options{URL: "ws" + ia.srv.URL[len("http"):] + "/v1/device/ws",
		DeviceID: ia.a.device, Secret: ia.a.deviceSecret, Profile: prof, FW: "0.0.0-sim", StatsEvery: 200 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)

	deadline := time.Now().Add(10 * time.Second)
	for {
		st, b := ia.send(t, ia.a, "cookie", "GET", "/api/v1/devices/"+ia.a.device+"/telemetry/keys", "")
		var r struct {
			Keys []string `json:"keys"`
		}
		_ = json.Unmarshal([]byte(b), &r)
		if st == http.StatusOK && slices.Contains(r.Keys, "sys.task.sample_inputs.max") && slices.Contains(r.Keys, "sys.mem.free") {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("no stats after 10 s: %d %s", st, b)
		}
		time.Sleep(100 * time.Millisecond)
	}
}
