package app

import (
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/machiot/machiot/server/internal/config"
	"github.com/machiot/machiot/server/internal/loadtest"
	"github.com/machiot/machiot/server/internal/sim"
)

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// TestLoad runs a fleet over all three transports against one server and
// sends ping commands at a fixed rate. Every PR runs it small; the nightly
// workflow sets MACHIOT_LOAD_DEVICES=10000.
func TestLoad(t *testing.T) {
	n, err := strconv.Atoi(envOr("MACHIOT_LOAD_DEVICES", "30"))
	if err != nil {
		t.Fatalf("MACHIOT_LOAD_DEVICES: %v", err)
	}
	dur, err := time.ParseDuration(envOr("MACHIOT_LOAD_DURATION", "5s"))
	if err != nil {
		t.Fatalf("MACHIOT_LOAD_DURATION: %v", err)
	}
	rate, err := strconv.ParseFloat(envOr("MACHIOT_LOAD_RATE", "20"), 64)
	if err != nil {
		t.Fatalf("MACHIOT_LOAD_RATE: %v", err)
	}
	tel, err := time.ParseDuration(envOr("MACHIOT_LOAD_TELEMETRY", "1s"))
	if err != nil {
		t.Fatalf("MACHIOT_LOAD_TELEMETRY: %v", err)
	}
	addr := freeAddr(t)
	ia := startIsolationWith(t, func(c *config.Config) {
		c.Metrics = config.Metrics{Enabled: true, Addr: addr}
		c.Limits.LoginAttemptsPerMin = 1_000_000 // one IP provisions the whole fleet
		c.Limits.APIRequestsPerMin = 1_000_000
		c.DB.MaxConns = 20
	})
	a := ia.a

	cs, err := sim.GrowFleet(t.Context(), ia.srv.URL, a.bearer, "esp32-devkit", "0.0.0-sim", nil, n)
	if err != nil {
		t.Fatalf("provisioned %d of %d: %v", len(cs), n, err)
	}
	f := sim.StartFleet(cs, sim.FleetOptions{
		Transports: []string{"mqtt", "ws", "http"},
		URLs: map[string]string{
			"mqtt": "mqtt://" + ia.cfg.Transport.MQTT.PlainAddr,
			"ws":   "ws" + strings.TrimPrefix(ia.srv.URL, "http") + "/v1/device/ws",
			"http": ia.srv.URL + "/v1/device",
		},
		FW:             "0.0.0-sim",
		TelemetryEvery: tel,
	})
	defer f.Close()
	if f.Failed != 0 {
		t.Fatalf("%d of %d devices failed to connect", f.Failed, n)
	}

	ids := make([]string, len(cs))
	for i, c := range cs {
		ids[i] = c.DeviceID
	}
	r, err := loadtest.Run(t.Context(), loadtest.Options{Server: ia.srv.URL, Bearer: a.bearer, Devices: ids,
		Duration: dur, Rate: rate, MetricsURL: "http://" + addr + "/metrics"})
	if err != nil {
		t.Fatal(err)
	}
	r.Devices = n
	t.Log("\n" + r.Markdown())
	if path := os.Getenv("MACHIOT_LOAD_REPORT"); path != "" {
		if err := os.WriteFile(path, []byte(r.Markdown()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if r.RowsPerSec == 0 {
		t.Error("no telemetry was stored during the run")
	}
	switch {
	case r.Connected != n:
		t.Errorf("peak connected %d, want %d", r.Connected, n)
	case r.Sent < int(rate*dur.Seconds())/2:
		t.Errorf("sent %d commands, want about %v", r.Sent, rate*dur.Seconds())
	case r.NotOK != 0 || r.Lost != 0:
		t.Errorf("%d commands not ok and %d without a result", r.NotOK, r.Lost)
	case r.P99 > 2*time.Second:
		t.Errorf("p99 command latency %v, want ≤ 2s", r.P99)
	}
}
