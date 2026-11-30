package ota

import (
	"bytes"
	"errors"
	"testing"
	"time"

	"github.com/machiot/machiot/server/internal/commands"
	"github.com/machiot/machiot/server/internal/config"
	"github.com/machiot/machiot/server/internal/devices"
)

type rfix struct {
	*fixture
	r    *Rollouts
	devs *devices.Service
	cmds *commands.Service
	fw   Firmware
}

// rolloutSetup uploads esp32-devkit 1.1.0 and builds Rollouts with at most
// limit devices updating at once.
func rolloutSetup(t *testing.T, limit int) *rfix {
	t.Helper()
	f := setup(t)
	image := []byte("firmware image")
	fw, err := f.s.Upload(ctx, f.org, "esp32-devkit", "1.1.0", f.sign(image), bytes.NewReader(image))
	if err != nil {
		t.Fatal(err)
	}
	cmds := commands.NewService(f.s.pool, config.Commands{DefaultTTL: 30 * time.Second, MaxTTL: time.Hour})
	r := NewRollouts(f.s.pool, cmds, config.Config{
		Server: config.Server{PublicURL: "https://iot.example.com/"},
		OTA:    config.OTA{RollbackWindow: 2 * time.Minute, MaxConcurrent: limit},
	})
	return &rfix{fixture: f, r: r, devs: devices.NewService(f.s.pool, time.Hour), cmds: cmds, fw: fw}
}

func (f *rfix) device(t *testing.T, board, fw string) string {
	t.Helper()
	tok, err := f.devs.CreateToken(ctx, f.org, board, "d")
	if err != nil {
		t.Fatal(err)
	}
	p, err := f.devs.Provision(ctx, tok.Value, board, fw)
	if err != nil {
		t.Fatal(err)
	}
	return p.DeviceID
}

func TestRolloutCreateAndCancel(t *testing.T) {
	f := rolloutSetup(t, 50)
	a := f.device(t, "esp32-devkit", "1.0.0")
	f.device(t, "esp32-devkit", "1.1.0") // already runs the image
	other := f.device(t, "esp8266-nodemcu", "1.0.0")

	for name, ids := range map[string][]string{"other board": {a, other}, "unknown": {"nope"}} {
		if _, err := f.r.Create(ctx, f.org, f.fw.ID, ids, "test"); !errors.Is(err, ErrBadTarget) {
			t.Errorf("%s: %v, want ErrBadTarget", name, err)
		}
	}
	if _, err := f.r.Create(ctx, f.org, "nope", nil, "test"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown image: %v", err)
	}
	ro, err := f.r.Create(ctx, f.org, f.fw.ID, nil, "test")
	if err != nil {
		t.Fatal(err)
	}
	if ro.Status != "running" || ro.Version != "1.1.0" || ro.Board != "esp32-devkit" || ro.Jobs["queued"] != 1 {
		t.Fatalf("rollout %+v, want one queued job", ro)
	}
	if _, err := f.r.Create(ctx, f.org, f.fw.ID, []string{a, a}, "test"); !errors.Is(err, ErrNoDevices) {
		t.Fatalf("device with an active job: %v, want ErrNoDevices", err)
	}
	jobs, err := f.r.Jobs(ctx, f.org, ro.ID)
	if err != nil || len(jobs) != 1 || jobs[0].DeviceID != a || jobs[0].FromVersion != "1.0.0" || jobs[0].Status != "queued" {
		t.Fatalf("jobs = %+v, %v", jobs, err)
	}
	if list, err := f.r.List(ctx, f.org); err != nil || len(list) != 1 || list[0].ID != ro.ID {
		t.Fatalf("list = %+v, %v", list, err)
	}
	if _, err := f.r.Get(ctx, "org-other", ro.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("other org get: %v", err)
	}
	if _, err := f.r.Cancel(ctx, "org-other", ro.ID, "test"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("other org cancel: %v", err)
	}
	c, err := f.r.Cancel(ctx, f.org, ro.ID, "test")
	if err != nil || c.Status != "cancelled" || c.Jobs["cancelled"] != 1 || c.FinishedAt == nil {
		t.Fatalf("cancel = %+v, %v", c, err)
	}
	if again, err := f.r.Cancel(ctx, f.org, ro.ID, "test"); err != nil || again.Status != "cancelled" {
		t.Fatalf("cancel again = %+v, %v", again, err)
	}
	if _, err := f.r.Create(ctx, f.org, f.fw.ID, []string{a}, "test"); err != nil {
		t.Fatalf("a cancelled job frees the device: %v", err)
	}
}
