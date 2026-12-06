package panels_test

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/machiot/machiot/server/internal/audit"
	"github.com/machiot/machiot/server/internal/devices"
	"github.com/machiot/machiot/server/internal/live"
	"github.com/machiot/machiot/server/internal/orgs"
	"github.com/machiot/machiot/server/internal/panels"
	"github.com/machiot/machiot/server/internal/store/storetest"
	"github.com/machiot/machiot/server/internal/users"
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
	s.Audit = audit.New(pool, slog.New(slog.DiscardHandler))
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

func TestSaveHidesPublicControlsWhenTheyChange(t *testing.T) {
	e := setup(t)
	e.s.PublicSharing = panels.CapFull
	p, _ := e.s.Create(ctx, e.org, "user:u1", "Greenhouse", "")
	p, err := e.s.Save(ctx, e.org, "user:u1", p.ID, panels.Input{Name: "Greenhouse", Doc: switchOn(e.dev), Version: p.Version})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.SetSharing(ctx, e.org, p.ID, panels.SharingInput{Link: true, Display: panels.Everyone, Controls: panels.Everyone}); err != nil {
		t.Fatal(err)
	}
	// Moving and retitling a control keeps the confirmed targets.
	moved := switchOn(e.dev)
	moved.Widgets[0].Title, moved.Widgets[0].Layout.X = "Main pump", 3
	if p, err = e.s.Save(ctx, e.org, "user:u1", p.ID, panels.Input{Name: "Greenhouse", Doc: moved, Version: p.Version}); err != nil {
		t.Fatal(err)
	}
	if sh, _ := e.s.Sharing(ctx, e.org, p.ID); sh.Controls != panels.Everyone {
		t.Fatalf("after a move, controls = %q, want everyone", sh.Controls)
	}
	// A new target was never confirmed: controls go hidden, display stays.
	moved.Widgets[0].Targets[0].Pin = pin(5)
	if _, err = e.s.Save(ctx, e.org, "user:u1", p.ID, panels.Input{Name: "Greenhouse", Doc: moved, Version: p.Version}); err != nil {
		t.Fatal(err)
	}
	if sh, _ := e.s.Sharing(ctx, e.org, p.ID); sh.Controls != panels.Hidden || sh.Display != panels.Everyone || !sh.Link {
		t.Fatalf("after a retarget, sharing = %+v, want controls hidden", sh)
	}
}

func TestSharing(t *testing.T) {
	e := setup(t)
	e.s.PublicSharing = panels.CapFull
	p, err := e.s.Create(ctx, e.org, "user:u1", "Greenhouse", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.Save(ctx, e.org, "user:u1", p.ID, panels.Input{Name: "Greenhouse", Doc: switchOn(e.dev), Version: p.Version}); err != nil {
		t.Fatal(err)
	}
	if sh, err := e.s.Sharing(ctx, e.org, p.ID); err != nil || sh.Link || sh.Display != panels.Hidden || sh.Cap != panels.CapFull {
		t.Fatalf("fresh = %+v, %v", sh, err)
	}

	sh, err := e.s.SetSharing(ctx, e.org, p.ID, panels.SharingInput{Link: true, Display: panels.Everyone, Controls: panels.Everyone})
	if err != nil || !sh.Link || len(sh.Token) != 26 || sh.HasPassword {
		t.Fatalf("link on = %+v, %v", sh, err)
	}
	got, err := e.s.ByToken(ctx, sh.Token)
	if err != nil || got.ID != p.ID || got.OrgID != e.org || got.Epoch != 1 || len(got.Doc.Widgets) != 1 {
		t.Fatalf("by token = %+v, %v", got, err)
	}
	if l, _ := e.s.List(ctx, e.org); !l[0].Public || !l[0].PublicControls {
		t.Fatalf("summary = %+v", l[0])
	}

	pw := "correct horse battery"
	sh, err = e.s.SetSharing(ctx, e.org, p.ID, panels.SharingInput{Link: true, Password: &pw, Display: panels.Everyone, Controls: panels.Password})
	if err != nil || !sh.HasPassword {
		t.Fatalf("password = %+v, %v", sh, err)
	}
	got, _ = e.s.ByToken(ctx, sh.Token)
	if ok, _ := users.VerifyPassword(got.PwHash, pw); !ok || got.Epoch != 2 || got.Controls != panels.Password {
		t.Fatalf("after password = %+v", got)
	}

	// Same token, password untouched: the epoch stays.
	sh, _ = e.s.SetSharing(ctx, e.org, p.ID, panels.SharingInput{Link: true, Display: panels.Password, Controls: panels.Password})
	if got, _ := e.s.ByToken(ctx, sh.Token); got.Epoch != 2 {
		t.Fatalf("epoch after level change = %d", got.Epoch)
	}

	events, stop := e.hub.Subscribe(e.org)
	defer stop()
	old := sh.Token
	sh, err = e.s.Regenerate(ctx, e.org, p.ID)
	if err != nil || sh.Token == old || len(sh.Token) != 26 {
		t.Fatalf("regenerate = %+v, %v", sh, err)
	}
	select {
	case ev := <-events:
		if ev.Data != (panels.Event{ID: p.ID, Op: "upsert"}) {
			t.Fatalf("event = %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("no panel event")
	}
	if _, err := e.s.ByToken(ctx, old); !errors.Is(err, panels.ErrNotFound) {
		t.Fatalf("old token = %v", err)
	}
	if got, _ := e.s.ByToken(ctx, sh.Token); got.Epoch != 3 {
		t.Fatalf("epoch after regenerate = %d", got.Epoch)
	}

	// The cap: view serves controls as Hidden; off serves nothing.
	e.s.PublicSharing = panels.CapView
	if got, _ := e.s.ByToken(ctx, sh.Token); got.Controls != panels.Hidden || got.Display != panels.Password {
		t.Fatalf("view cap = %+v", got)
	}
	e.s.PublicSharing = panels.CapOff
	if _, err := e.s.ByToken(ctx, sh.Token); !errors.Is(err, panels.ErrNotFound) {
		t.Fatalf("off cap = %v", err)
	}

	// Link off drops the token; regenerate then refuses.
	e.s.PublicSharing = panels.CapFull
	sh, err = e.s.SetSharing(ctx, e.org, p.ID, panels.SharingInput{Display: panels.Hidden, Controls: panels.Hidden})
	if err != nil || sh.Link || sh.Token != "" {
		t.Fatalf("link off = %+v, %v", sh, err)
	}
	var se *panels.SharingError
	if _, err := e.s.Regenerate(ctx, e.org, p.ID); !errors.As(err, &se) {
		t.Fatalf("regenerate with link off = %v", err)
	}
}

func TestSharingAudited(t *testing.T) {
	e := setup(t)
	e.s.PublicSharing = panels.CapFull
	p, _ := e.s.Create(ctx, e.org, "user:u1", "Greenhouse", "")
	if _, err := e.s.SetSharing(ctx, e.org, p.ID, panels.SharingInput{Link: true, Display: panels.Everyone, Controls: panels.Hidden}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.Regenerate(ctx, e.org, p.ID); err != nil {
		t.Fatal(err)
	}
	evs, err := e.s.Audit.List(ctx, e.org, "", 10)
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]string{}
	for _, ev := range evs {
		kinds[ev.Kind] = ev.SubjectID
	}
	if kinds[audit.PanelSharingSet] != p.ID || kinds[audit.PanelLinkRegenerated] != p.ID {
		t.Fatalf("events = %+v", evs)
	}
}

// Badges show what the cap lets through, not just what is stored.
func TestBadgesFollowCap(t *testing.T) {
	e := setup(t)
	e.s.PublicSharing = panels.CapFull
	p, _ := e.s.Create(ctx, e.org, "user:u1", "Greenhouse", "")
	if _, err := e.s.SetSharing(ctx, e.org, p.ID, panels.SharingInput{Link: true, Display: panels.Everyone, Controls: panels.Everyone}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		cap             string
		public, control bool
	}{{panels.CapFull, true, true}, {panels.CapView, true, false}, {panels.CapOff, false, false}} {
		e.s.PublicSharing = c.cap
		got, err := e.s.Get(ctx, e.org, p.ID)
		l, _ := e.s.List(ctx, e.org)
		if err != nil || got.Public != c.public || got.PublicControls != c.control || l[0].Public != c.public || l[0].PublicControls != c.control {
			t.Errorf("cap %s: get %v/%v list %v/%v, want %v/%v", c.cap, got.Public, got.PublicControls, l[0].Public, l[0].PublicControls, c.public, c.control)
		}
	}
}

func TestSharingRefusals(t *testing.T) {
	e := setup(t)
	p, err := e.s.Create(ctx, e.org, "user:u1", "Greenhouse", "")
	if err != nil {
		t.Fatal(err)
	}
	short := "short"
	for _, c := range []struct {
		name string
		cap  string
		in   panels.SharingInput
	}{
		{"cap off", panels.CapOff, panels.SharingInput{Link: true, Display: panels.Everyone, Controls: panels.Hidden}},
		{"cap view controls", panels.CapView, panels.SharingInput{Link: true, Display: panels.Everyone, Controls: panels.Everyone}},
		{"bad level", panels.CapFull, panels.SharingInput{Link: true, Display: "public", Controls: panels.Hidden}},
		{"password level, no password", panels.CapFull, panels.SharingInput{Link: true, Display: panels.Password, Controls: panels.Hidden}},
		{"short password", panels.CapFull, panels.SharingInput{Link: true, Password: &short, Display: panels.Everyone, Controls: panels.Hidden}},
	} {
		e.s.PublicSharing = c.cap
		var se *panels.SharingError
		if _, err := e.s.SetSharing(ctx, e.org, p.ID, c.in); !errors.As(err, &se) {
			t.Errorf("%s: err = %v, want a SharingError", c.name, err)
		}
	}
	e.s.PublicSharing = panels.CapView
	if _, err := e.s.SetSharing(ctx, e.org, p.ID, panels.SharingInput{Link: true, Display: panels.Everyone, Controls: panels.Hidden}); err != nil {
		t.Fatalf("view cap, display only: %v", err)
	}
	if _, err := e.s.SetSharing(ctx, e.org, "nope", panels.SharingInput{Display: panels.Hidden, Controls: panels.Hidden}); !errors.Is(err, panels.ErrNotFound) {
		t.Fatalf("unknown panel = %v", err)
	}
}
