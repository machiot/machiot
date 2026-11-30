package cli

import (
	"context"
	"strings"
	"testing"

	"github.com/spf13/viper"
	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"

	"github.com/machiot/machiot/profiles"
	"github.com/machiot/machiot/server/internal/app"
	"github.com/machiot/machiot/server/internal/config"
	"github.com/machiot/machiot/server/internal/devices"
	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/orgs"
	"github.com/machiot/machiot/server/internal/sim"
)

// TestSimulatedPinToggle is a demo: a simulated device on MQTT and the
// CLI toggling its pin, with the ack and the reported state printed.
func TestSimulatedPinToggle(t *testing.T) {
	broker := serveEnv(t)
	cfg, err := config.Load(viper.New(), "")
	if err != nil {
		t.Fatal(err)
	}
	var devs *devices.Service
	var org orgs.Default
	a := fxtest.New(t, app.Options(cfg), fx.Populate(&devs, &org))
	a.RequireStart()
	defer a.RequireStop()

	ctx := context.Background()
	tok, err := devs.CreateToken(ctx, org.ID, "esp32-devkit", "sim-1")
	if err != nil {
		t.Fatal(err)
	}
	p, err := devs.Provision(ctx, tok.Value, "esp32-devkit", "0.0.0-sim")
	if err != nil {
		t.Fatal(err)
	}
	prof, err := profiles.Load("esp32-devkit")
	if err != nil {
		t.Fatal(err)
	}
	s, err := sim.Start(sim.Options{URL: "mqtt://" + broker, DeviceID: p.DeviceID, Secret: p.Secret, Profile: prof, FW: "0.0.0-sim"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	out, err := run(t, "cmd", "send", p.DeviceID, "pin.mode", `{"p":2,"m":"output"}`)
	if err != nil || !strings.Contains(out, "ack: ok") || !strings.Contains(out, "pin 2: output") {
		t.Fatalf("pin.mode: err=%v\n%s", err, out)
	}
	out, err = run(t, "cmd", "send", p.DeviceID, "pin.write", `{"p":2,"v":1}`)
	if err != nil || !strings.Contains(out, "ack: ok") || !strings.Contains(out, "pin 2: output 1 (reported)") {
		t.Fatalf("pin.write: err=%v\n%s", err, out)
	}
	for _, ps := range s.Pins() {
		if ps.P == 2 && ps.M == msg.ModeOutput && ps.V == 1 {
			return
		}
	}
	t.Fatalf("simulated pins = %+v, want pin 2 output 1", s.Pins())
}
