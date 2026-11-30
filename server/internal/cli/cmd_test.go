package cli

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/machiot/machiot/server/internal/devices"
	"github.com/machiot/machiot/server/internal/store"
	"github.com/machiot/machiot/server/internal/store/storetest"
)

// provisioned returns the ID of a new esp32-devkit device on a fresh database
// whose dev environment is set for the CLI.
func provisioned(t *testing.T) string {
	t.Helper()
	url := storetest.URL(t)
	devEnv(t, url)
	out, err := run(t, "device", "add", "--board", "esp32-devkit")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	ctx := context.Background()
	pool, err := store.Open(ctx, url, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	p, err := devices.NewService(pool, time.Minute).Provision(ctx, strings.TrimSpace(lines[len(lines)-1]), "esp32-devkit", "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	return p.DeviceID
}

func TestCmdSend(t *testing.T) {
	id := provisioned(t)

	out, err := run(t, "cmd", "send", id, "pin.write", `{"p":2,"v":1}`, "--wait", "0")
	if err != nil || !strings.Contains(out, "queued") {
		t.Fatalf("--wait 0: err=%v\n%s", err, out)
	}
	// Nobody is connected, so the ack never comes.
	out, err = run(t, "cmd", "send", id, "ping", "--wait", "300ms")
	if err == nil || !strings.Contains(err.Error(), "no ack within 300ms") {
		t.Fatalf("timeout: err=%v\n%s", err, out)
	}
	if _, err = run(t, "cmd", "send", id, "pin.write", `not json`); err == nil || !strings.Contains(err.Error(), "invalid") {
		t.Fatalf("bad args: err=%v", err)
	}
	if _, err = run(t, "cmd", "send", id, "ota.start", `{}`); err == nil {
		t.Fatal("ota.start must be refused")
	}
	if _, err = run(t, "cmd", "send", "01JC6Z7Q8M2W3X4Y5Z6A7B8C9D", "ping"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("unknown device: err=%v", err)
	}
	if _, err = run(t, "cmd", "send", id); err == nil {
		t.Fatal("the command name is required")
	}
}
