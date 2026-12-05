package panels_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/machiot/machiot/server/internal/devices"
	"github.com/machiot/machiot/server/internal/live"
	"github.com/machiot/machiot/server/internal/orgs"
	"github.com/machiot/machiot/server/internal/panels"
	"github.com/machiot/machiot/server/internal/store/storetest"
)

var ctx = context.Background()

type env struct {
	s    *panels.Service
	org  string
	dev  string
	hub  *live.Hub
	devs *devices.Service
}

func setup(t *testing.T) env {
	t.Helper()
	pool := storetest.New(t)
	org, err := orgs.EnsureDefault(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	devs := devices.NewService(pool, 15*time.Minute)
	tok, err := devs.CreateToken(ctx, org.ID, "esp32-devkit", "a")
	if err != nil {
		t.Fatal(err)
	}
	p, err := devs.Provision(ctx, tok.Value, "esp32-devkit", "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	s := panels.NewService(pool)
	s.Live = live.NewHub()
	return env{s: s, org: org.ID, dev: p.DeviceID, hub: s.Live, devs: devs}
}

func pin(n int) *int { return &n }

func switchOn(dev string) panels.Doc {
	return panels.Doc{Widgets: []panels.Widget{{ID: "w1", Type: "switch", Title: "Pump",
		Layout: panels.Layout{W: 3, H: 2}, Targets: []panels.Target{{Device: dev, Pin: pin(4)}}}}}
}

func TestCreateSaveGet(t *testing.T) {
	e := setup(t)
	events, stop := e.hub.Subscribe(e.org)
	defer stop()

	p, err := e.s.Create(ctx, e.org, "user:u1", "Greenhouse", "sprout")
	if err != nil {
		t.Fatal(err)
	}
	if p.Version != 1 || len(p.Doc.Widgets) != 0 || p.Position != 0 {
		t.Fatalf("created %+v", p)
	}
	if ev := <-events; ev.Type != live.TypePanel || ev.Data.(panels.Event) != (panels.Event{ID: p.ID, Op: "upsert"}) {
		t.Fatalf("event %+v", ev)
	}

	saved, err := e.s.Save(ctx, e.org, "user:u1", p.ID, panels.Input{Name: "Greenhouse 2", Icon: "sprout", Doc: switchOn(e.dev), Version: 1})
	if err != nil {
		t.Fatal(err)
	}
	if saved.Version != 2 || saved.Name != "Greenhouse 2" || saved.UpdatedBy != "user:u1" {
		t.Fatalf("saved %+v", saved)
	}
	got, err := e.s.Get(ctx, e.org, p.ID)
	if err != nil || len(got.Doc.Widgets) != 1 || got.Doc.Widgets[0].Targets[0].Device != e.dev {
		t.Fatalf("Get = %+v, %v", got, err)
	}
}

func TestSaveConflictAndForce(t *testing.T) {
	e := setup(t)
	p, _ := e.s.Create(ctx, e.org, "user:u1", "P", "")
	if _, err := e.s.Save(ctx, e.org, "user:u1", p.ID, panels.Input{Name: "P", Doc: panels.Doc{}, Version: 1}); err != nil {
		t.Fatal(err)
	}
	_, err := e.s.Save(ctx, e.org, "user:u2", p.ID, panels.Input{Name: "P", Doc: panels.Doc{}, Version: 1})
	var c *panels.ConflictError
	if !errors.As(err, &c) || c.Current != 2 {
		t.Fatalf("stale save = %v, want a conflict at version 2", err)
	}
	forced, err := e.s.Save(ctx, e.org, "user:u2", p.ID, panels.Input{Name: "P", Doc: panels.Doc{}, Version: 1, Force: true})
	if err != nil || forced.Version != 3 {
		t.Fatalf("forced = %+v, %v", forced, err)
	}
}

func TestSaveRejectsForeignAndUnknownDevices(t *testing.T) {
	e := setup(t)
	p, _ := e.s.Create(ctx, e.org, "user:u1", "P", "")
	_, err := e.s.Save(ctx, e.org, "user:u1", p.ID, panels.Input{Name: "P", Doc: switchOn("dev-elsewhere"), Version: 1})
	var errs panels.Errors
	if !errors.As(err, &errs) || errs[0].Widget != "w1" {
		t.Fatalf("save = %v, want a w1 device error", err)
	}
}

func TestSaveKeepsDeletedDevices(t *testing.T) {
	e := setup(t)
	p, _ := e.s.Create(ctx, e.org, "user:u1", "P", "")
	p, err := e.s.Save(ctx, e.org, "user:u1", p.ID, panels.Input{Name: "P", Doc: switchOn(e.dev), Version: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.devs.Revoke(ctx, e.org, e.dev); err != nil {
		t.Fatal(err)
	}
	// The device is gone but was already on the panel: saving again must work.
	if _, err := e.s.Save(ctx, e.org, "user:u1", p.ID, panels.Input{Name: "P2", Doc: switchOn(e.dev), Version: p.Version}); err != nil {
		t.Fatalf("save after revoke = %v", err)
	}
}

func TestNameAndIcon(t *testing.T) {
	e := setup(t)
	for _, tc := range []struct{ name, icon string }{{"", ""}, {"   ", ""}, {string(make([]byte, 65)), ""}, {"ok", "Not An Icon!"}} {
		if _, err := e.s.Create(ctx, e.org, "user:u1", tc.name, tc.icon); !errors.Is(err, panels.ErrInvalid) {
			t.Errorf("Create(%q, %q) = %v, want ErrInvalid", tc.name, tc.icon, err)
		}
	}
}

func TestListOrderDelete(t *testing.T) {
	e := setup(t)
	a, _ := e.s.Create(ctx, e.org, "user:u1", "A", "")
	b, _ := e.s.Create(ctx, e.org, "user:u1", "B", "")
	if err := e.s.Order(ctx, e.org, []string{b.ID, a.ID}); err != nil {
		t.Fatal(err)
	}
	list, _ := e.s.List(ctx, e.org)
	if len(list) != 2 || list[0].ID != b.ID || list[1].ID != a.ID {
		t.Fatalf("List = %+v", list)
	}
	if err := e.s.Order(ctx, e.org, []string{a.ID, a.ID}); !errors.Is(err, panels.ErrBadOrder) {
		t.Fatalf("duplicate order = %v, want ErrBadOrder", err)
	}
	if err := e.s.Order(ctx, e.org, []string{a.ID}); !errors.Is(err, panels.ErrBadOrder) {
		t.Fatalf("partial order = %v, want ErrBadOrder", err)
	}
	if err := e.s.Delete(ctx, e.org, a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.Get(ctx, e.org, a.ID); !errors.Is(err, panels.ErrNotFound) {
		t.Fatalf("Get deleted = %v", err)
	}
	if err := e.s.Delete(ctx, e.org, a.ID); !errors.Is(err, panels.ErrNotFound) {
		t.Fatalf("Delete twice = %v", err)
	}
}
