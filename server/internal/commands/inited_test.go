package commands

import (
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/machiot/machiot/server/internal/i2c/hd44780"
	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/pins"
	"github.com/machiot/machiot/server/internal/store"
)

func TestInitAckMarksTheDisplay(t *testing.T) {
	s, pool, org, _, dev := setup(t)
	if err := store.InOrg(ctx, pool, org, func(tx pgx.Tx) error {
		return pins.SetBus(ctx, tx, org, dev, &msg.I2CBus{SDA: 21, SCL: 22, HZ: 400000})
	}); err != nil {
		t.Fatal(err)
	}
	p := pins.NewService(pool)
	if _, err := p.Attach(ctx, org, dev, 60, "ssd1306"); err != nil {
		t.Fatal(err)
	}
	inited := func() bool {
		t.Helper()
		a, err := p.AttachedAt(ctx, org, dev, 60)
		if err != nil {
			t.Fatal(err)
		}
		return a.Inited
	}
	const initXfer = `{"a":60,"ops":[{"w":"00AED580A83FD300408D142000A1C8DA1281CFD9F1DB40A4A6AF"},{"w":"0021007F220007"}]}`

	c := mustCreate(t, s, org, dev, "i2c.xfer", initXfer)
	if _, err := s.Ack(ctx, org, dev, ack(c.ID, msg.StatusError, msg.ReasonNack, "")); err != nil {
		t.Fatal(err)
	}
	if inited() {
		t.Fatal("a nacked init marked the display inited")
	}
	c = mustCreate(t, s, org, dev, "i2c.xfer", `{"a":60,"ops":[{"w":"0021007F220007"}]}`)
	if _, err := s.Ack(ctx, org, dev, ack(c.ID, msg.StatusOK, "", "")); err != nil {
		t.Fatal(err)
	}
	if inited() {
		t.Fatal("an xfer without the init write marked the display inited")
	}
	c = mustCreate(t, s, org, dev, "i2c.xfer", `{"a":61,"ops":[{"w":"00AED580A83FD300408D142000A1C8DA1281CFD9F1DB40A4A6AF"}]}`)
	if _, err := s.Ack(ctx, org, dev, ack(c.ID, msg.StatusOK, "", "")); err != nil {
		t.Fatalf("init to an address with nothing attached: %v", err)
	}
	if inited() {
		t.Fatal("an init to 61 marked the display at 60")
	}
	c = mustCreate(t, s, org, dev, "i2c.xfer", initXfer)
	if _, err := s.Ack(ctx, org, dev, ack(c.ID, msg.StatusOK, "", "")); err != nil {
		t.Fatal(err)
	}
	if !inited() {
		t.Fatal("an ok init left the display not inited")
	}
}

func TestInitAckMarksTheLCD(t *testing.T) {
	s, pool, org, _, dev := setup(t)
	if err := store.InOrg(ctx, pool, org, func(tx pgx.Tx) error {
		return pins.SetBus(ctx, tx, org, dev, &msg.I2CBus{SDA: 21, SCL: 22, HZ: 400000})
	}); err != nil {
		t.Fatal(err)
	}
	p := pins.NewService(pool)
	if _, err := p.Attach(ctx, org, dev, 0x27, "hd44780"); err != nil {
		t.Fatal(err)
	}
	arg, err := hd44780.Command(0x27, []string{"hi"}, true, false, 128)
	if err != nil {
		t.Fatal(err)
	}
	c := mustCreate(t, s, org, dev, "i2c.xfer", string(arg))
	if _, err := s.Ack(ctx, org, dev, ack(c.ID, msg.StatusOK, "", "")); err != nil {
		t.Fatal(err)
	}
	if a, err := p.AttachedAt(ctx, org, dev, 0x27); err != nil || !a.Inited {
		t.Fatalf("an ok LCD init left it not inited: %+v %v", a, err)
	}
}
