package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/machiot/machiot/server/internal/devices"
	"github.com/machiot/machiot/server/internal/store"
	"github.com/machiot/machiot/server/internal/store/storetest"
)

// run executes the CLI with args and returns combined stdout and stderr.
func run(t *testing.T, args ...string) (string, error) {
	t.Helper()
	root := NewRoot()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs(args)
	err := root.Execute()
	return out.String(), err
}

// devEnv sets the environment for a valid development configuration.
func devEnv(t *testing.T, dbURL string) {
	t.Helper()
	t.Setenv("MACHIOT_SERVER_PUBLIC_URL", "http://localhost:8443")
	t.Setenv("MACHIOT_SERVER_DEV_MODE", "true")
	t.Setenv("MACHIOT_DB_URL", dbURL)
	t.Setenv("MACHIOT_METRICS_ENABLED", "false") // no listener on 127.0.0.1:9090 for parallel test packages
}

func TestVersionFlag(t *testing.T) {
	old := Version
	Version = "1.2.3-test"
	t.Cleanup(func() { Version = old })

	out, err := run(t, "--version")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if want := "machiotd version 1.2.3-test"; !strings.Contains(out, want) {
		t.Fatalf("got %q, want it to contain %q", out, want)
	}
}

func TestConfigValidate(t *testing.T) {
	devEnv(t, "postgres://machiotd:secret@localhost:5432/machiotd")
	out, err := run(t, "config", "validate")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !strings.Contains(out, "configuration is valid") {
		t.Fatalf("got %q", out)
	}
}

func TestConfigValidateReportsErrors(t *testing.T) {
	devEnv(t, "")
	out, err := run(t, "config", "validate")
	if err == nil || !strings.Contains(out, "db.url") {
		t.Fatalf("want db.url error, got err=%v out=%q", err, out)
	}
}

func TestDevFlagSetsDevMode(t *testing.T) {
	devEnv(t, "postgres://machiotd:secret@localhost:5432/machiotd")
	t.Setenv("MACHIOT_SERVER_DEV_MODE", "false")
	if _, err := run(t, "config", "validate"); err == nil {
		t.Fatal("without --dev, missing TLS files must fail validation")
	}
	if out, err := run(t, "--dev", "config", "validate"); err != nil {
		t.Fatalf("--dev must waive TLS files: %v\n%s", err, out)
	}
}

func TestConfigPrintRedacts(t *testing.T) {
	devEnv(t, "postgres://machiotd:secret@localhost:5432/machiotd")
	out, err := run(t, "config", "print")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if strings.Contains(out, "secret") || !strings.Contains(out, "db.url = postgres://machiotd:REDACTED@") {
		t.Fatalf("bad output:\n%s", out)
	}
}

func TestMigrateUpAndDown(t *testing.T) {
	devEnv(t, storetest.URL(t))
	if out, err := run(t, "migrate", "up"); err != nil || !strings.Contains(out, "migrations applied") {
		t.Fatalf("up: err=%v out=%q", err, out)
	}
	if out, err := run(t, "migrate", "down"); err != nil || !strings.Contains(out, "rolled back one migration") {
		t.Fatalf("down: err=%v out=%q", err, out)
	}
}

func TestDeviceLifecycle(t *testing.T) {
	url := storetest.URL(t)
	devEnv(t, url)

	out, err := run(t, "device", "add", "--board", "esp32-devkit", "--name", "lab-1")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	token := strings.TrimSpace(lines[len(lines)-1])
	if len(token) != 43 || !strings.Contains(out, "single use") {
		t.Fatalf("unexpected output:\n%s", out)
	}

	// Provision as a device would; the CLI migrated the database already.
	ctx := context.Background()
	pool, err := store.Open(ctx, url, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	p, err := devices.NewService(pool, time.Minute).Provision(ctx, token, "esp32-devkit", "1.0.0")
	if err != nil {
		t.Fatal(err)
	}

	out, err = run(t, "device", "list")
	if err != nil || !strings.Contains(out, p.DeviceID) || !strings.Contains(out, "lab-1") || !strings.Contains(out, "active") {
		t.Fatalf("list: err=%v\n%s", err, out)
	}
	if out, err = run(t, "device", "revoke", p.DeviceID); err != nil || !strings.Contains(out, "revoked "+p.DeviceID) {
		t.Fatalf("revoke: err=%v\n%s", err, out)
	}
	if out, _ = run(t, "device", "list"); !strings.Contains(out, "revoked") {
		t.Fatalf("list after revoke:\n%s", out)
	}
	if _, err = run(t, "device", "revoke", "01JC6Z7Q8M2W3X4Y5Z6A7B8C9D"); err == nil {
		t.Fatal("revoking an unknown device must fail")
	}
	if _, err = run(t, "device", "add", "--board", "no-such-board"); err == nil {
		t.Fatal("an unknown board must fail")
	}
	if _, err = run(t, "device", "add"); err == nil {
		t.Fatal("--board is required")
	}
}
