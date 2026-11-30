package app

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/machiot/machiot/profiles"
	"github.com/machiot/machiot/server/internal/config"
	"github.com/machiot/machiot/server/internal/loadtest"
	"github.com/machiot/machiot/server/internal/sim"
)

// chaosApp is startIsolation with metrics on; it returns the metrics URL.
func chaosApp(t *testing.T) (*isoApp, string) {
	t.Helper()
	addr := freeAddr(t)
	ia := startIsolationWith(t, func(c *config.Config) { c.Metrics = config.Metrics{Enabled: true, Addr: addr} })
	return ia, "http://" + addr + "/metrics"
}

// chaosSim runs a's device with chaos over WebSocket.
func chaosSim(t *testing.T, ia *isoApp, ch sim.Chaos) *sim.Sim {
	t.Helper()
	prof, err := profiles.Load("esp32-devkit")
	if err != nil {
		t.Fatal(err)
	}
	s, err := sim.Start(sim.Options{URL: "ws" + ia.srv.URL[len("http"):] + "/v1/device/ws",
		DeviceID: ia.a.device, Secret: ia.a.deviceSecret, Profile: prof, FW: "0.0.0-sim", Chaos: ch})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

// pings queues n ping commands for a's device and returns their IDs.
func pings(t *testing.T, ia *isoApp, n int) []string {
	t.Helper()
	var ids []string
	for range n {
		st, b := ia.send(t, ia.a, "token", "POST", "/api/v1/devices/"+ia.a.device+"/commands", `{"name":"ping"}`)
		var c struct{ ID string }
		if st != http.StatusCreated || json.Unmarshal([]byte(b), &c) != nil {
			t.Fatalf("POST ping: %d %s", st, b)
		}
		ids = append(ids, c.ID)
	}
	return ids
}

// allOK waits until every command is ok, failing on any other final status.
// On timeout it names the commands still unacked, so a flake is diagnosable.
func allOK(t *testing.T, ia *isoApp, ids []string, within time.Duration) {
	t.Helper()
	left := map[string]bool{}
	for _, id := range ids {
		left[id] = true
	}
	for end := time.Now().Add(within); len(left) > 0 && time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		for id := range left {
			_, b := ia.send(t, ia.a, "token", "GET", "/api/v1/commands/"+id, "")
			var c struct{ Status string }
			_ = json.Unmarshal([]byte(b), &c)
			switch c.Status {
			case "ok":
				delete(left, id)
			case "rejected", "error", "expired":
				t.Fatalf("command %s ended %s", id, c.Status)
			}
		}
	}
	if len(left) > 0 {
		var unacked []string
		for _, id := range ids {
			if left[id] {
				unacked = append(unacked, id)
			}
		}
		t.Fatalf("%d of %d commands not ok within %v; unacked: %v", len(left), len(ids), within, unacked)
	}
}

// scrape returns one series from the metrics endpoint, or fails the test.
func scrape(t *testing.T, url, series string) float64 {
	t.Helper()
	m, err := loadtest.Scrape(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	return m[series]
}

// TestChaosDuplicateAndReplay: duplicated and replayed uplinks are dropped
// by the gateway's dedupe and never act twice.
func TestChaosDuplicateAndReplay(t *testing.T) {
	// Duplicates and replays double the uplinks; raise the device limits so
	// the acks are not rate limited (TestChaosFlood tests the limit itself).
	addr := freeAddr(t)
	ia := startIsolationWith(t, func(c *config.Config) {
		c.Metrics = config.Metrics{Enabled: true, Addr: addr}
		c.Limits.DeviceMsgsPerSec, c.Limits.DeviceBurst = 500, 500
	})
	metrics := "http://" + addr + "/metrics"
	chaosSim(t, ia, sim.Chaos{Duplicate: true, Replay: true})
	allOK(t, ia, pings(t, ia, 12), 10*time.Second)
	if n := scrape(t, metrics, `machiotd_device_messages_dropped_total{reason="duplicate"}`); n == 0 {
		t.Fatal("no duplicate was dropped")
	}
}

// TestChaosFlood: a device over its rate is throttled, not disconnected.
func TestChaosFlood(t *testing.T) {
	ia, metrics := chaosApp(t)
	chaosSim(t, ia, sim.Chaos{Flood: 200}) // limits.device_msgs_per_sec is 20 in serveConfig
	time.Sleep(2 * time.Second)
	if n := scrape(t, metrics, `machiotd_device_messages_dropped_total{reason="rate_limited"}`); n == 0 {
		t.Fatal("nothing was rate limited")
	}
	_, b := ia.send(t, ia.a, "token", "GET", "/api/v1/devices/"+ia.a.device, "")
	var d struct{ Online bool }
	if json.Unmarshal([]byte(b), &d) != nil || !d.Online {
		t.Fatalf("flooding device is not online: %s", b)
	}
}

// TestChaosDropLink: commands queued while the link keeps dropping are all
// delivered and acked once it is back (hello resend, then the 5 s sweep).
func TestChaosDropLink(t *testing.T) {
	ia, _ := chaosApp(t)
	chaosSim(t, ia, sim.Chaos{DropLink: 300 * time.Millisecond})
	var ids []string
	for range 4 {
		ids = append(ids, pings(t, ia, 1)...)
		time.Sleep(250 * time.Millisecond)
	}
	allOK(t, ia, ids, 20*time.Second)
}

// TestChaosDropLinkHTTP is TestChaosDropLink over the HTTP long-poll link.
func TestChaosDropLinkHTTP(t *testing.T) {
	ia, _ := chaosApp(t)
	prof, err := profiles.Load("esp32-devkit")
	if err != nil {
		t.Fatal(err)
	}
	s, err := sim.Start(sim.Options{URL: ia.srv.URL + "/v1/device",
		DeviceID: ia.a.device, Secret: ia.a.deviceSecret, Profile: prof, FW: "0.0.0-sim",
		Chaos: sim.Chaos{DropLink: 300 * time.Millisecond}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	var ids []string
	for range 4 {
		ids = append(ids, pings(t, ia, 1)...)
		time.Sleep(250 * time.Millisecond)
	}
	allOK(t, ia, ids, 20*time.Second)
}

// TestChaosSkewAndSlowLink: the server keeps its own clock and waits out a
// slow device.
func TestChaosSkewAndSlowLink(t *testing.T) {
	ia, _ := chaosApp(t)
	chaosSim(t, ia, sim.Chaos{ClockSkew: -2 * time.Hour, SlowLink: 200 * time.Millisecond})
	allOK(t, ia, pings(t, ia, 3), 10*time.Second)
}
