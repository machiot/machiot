package loops_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/machiot/machiot/profiles"
	"github.com/machiot/machiot/server/internal/loops"
	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/pins"
)

func TestCycleWarning(t *testing.T) {
	r := setup(t)
	l, err := r.svc.Save(ctx, r.org, r.dev, graph(t, fmt.Sprintf(remote, r.src)), "user:u")
	if err != nil || len(l.Warnings) != 0 {
		t.Fatalf("one-way link: %v %v", l.Warnings, err)
	}
	l, err = r.svc.Save(ctx, r.org, r.src, graph(t, fmt.Sprintf(remote, r.dev)), "user:u")
	if err != nil || len(l.Warnings) != 1 || l.Warnings[0].Reason != "cycle" || l.Warnings[0].Node != "far" {
		t.Fatalf("back link: %v %v", l.Warnings, err)
	}
	c, err := r.svc.Check(ctx, r.org, r.dev, graph(t, fmt.Sprintf(remote, r.dev)))
	if err != nil || len(c.Warnings) != 1 {
		t.Fatalf("self link: %v %v", c.Warnings, err)
	}
}

// onSCL drives DOUT 22, the esp32-devkit SCL, from DIN 4.
const onSCL = `{"nodes":[
	{"id":"lamp","type":"DOUT","params":{"pin":22}},
	{"id":"door","type":"DIN","params":{"pin":4}}],
	"wires":[{"from":"door","to":"lamp","port":0}]}`

func TestLoopPinsAgainstBus(t *testing.T) {
	r := setup(t)
	bus := pins.NewService(r.pool)
	prof, err := profiles.Load("esp32-devkit")
	if err != nil {
		t.Fatal(err)
	}
	want := msg.I2CBus{SDA: 21, SCL: 22, HZ: 100000}
	if _, err := r.svc.Save(ctx, r.org, r.dev, graph(t, onSCL), "user:u"); err != nil {
		t.Fatal(err)
	}
	if _, err := bus.PutBus(ctx, r.org, r.dev, prof, want); !errors.Is(err, pins.ErrBusInvalid) {
		t.Fatalf("bus over a loop pin: %v, want ErrBusInvalid", err)
	}
	if _, err := r.svc.Save(ctx, r.org, r.dev, graph(t, golden), "user:u"); err != nil {
		t.Fatal(err)
	}
	if _, err := bus.PutBus(ctx, r.org, r.dev, prof, want); err != nil {
		t.Fatal(err)
	}
	_, err = r.svc.Save(ctx, r.org, r.dev, graph(t, onSCL), "user:u")
	var es loops.Errors
	if !errors.As(err, &es) || es[0].Node != "lamp" || es[0].Reason != string(msg.ReasonReservedPin) {
		t.Fatalf("loop on a bus pin: %v", err)
	}
}
