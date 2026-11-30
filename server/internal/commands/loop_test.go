package commands_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/machiot/machiot/server/internal/commands"
	"github.com/machiot/machiot/server/internal/config"
	"github.com/machiot/machiot/server/internal/devices"
	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/orgs"
	"github.com/machiot/machiot/server/internal/store"
	"github.com/machiot/machiot/server/internal/store/storetest"
)

// loopSetup returns a commands service, its pool, the default org and one device.
func loopSetup(t *testing.T) (*commands.Service, *pgxpool.Pool, string, string) {
	t.Helper()
	ctx := context.Background()
	pool := storetest.New(t)
	org, err := orgs.EnsureDefault(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	reg := devices.NewService(pool, time.Minute)
	tok, err := reg.CreateToken(ctx, org.ID, "esp32-devkit", "d")
	if err != nil {
		t.Fatal(err)
	}
	p, err := reg.Provision(ctx, tok.Value, "esp32-devkit", "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	cmds := commands.NewService(pool, config.Commands{DefaultTTL: 30 * time.Second, MaxTTL: time.Hour})
	return cmds, pool, org.ID, p.DeviceID
}

func createLoop(t *testing.T, s *commands.Service, pool *pgxpool.Pool, org, dev, name, args string) commands.Command {
	t.Helper()
	var c commands.Command
	err := store.InOrg(context.Background(), pool, org, func(tx pgx.Tx) error {
		var err error
		c, err = s.CreateLoop(context.Background(), tx, org, dev, name, json.RawMessage(args), "user:u")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestCreateLoopRefusesOtherNames(t *testing.T) {
	s, pool, org, dev := loopSetup(t)
	err := store.InOrg(context.Background(), pool, org, func(tx pgx.Tx) error {
		_, err := s.CreateLoop(context.Background(), tx, org, dev, "pin.write", json.RawMessage(`{"p":2,"v":1}`), "")
		return err
	})
	if err == nil {
		t.Fatal("CreateLoop accepted pin.write")
	}
	err = store.InOrg(context.Background(), pool, org, func(tx pgx.Tx) error {
		_, err := s.CreateLoop(context.Background(), tx, org, "01NOSUCHDEVICE0000000000000", "loop.stop", json.RawMessage(`{}`), "")
		return err
	})
	if !errors.Is(err, commands.ErrNotFound) {
		t.Fatalf("missing device: %v, want ErrNotFound", err)
	}
}

func TestCreateLoopInExpiresInFiveSeconds(t *testing.T) {
	s, pool, org, dev := loopSetup(t)
	var c commands.Command
	err := store.InOrg(context.Background(), pool, org, func(tx pgx.Tx) error {
		var err error
		c, err = s.CreateLoopIn(context.Background(), tx, org, dev, json.RawMessage(`{"i":0,"v":1,"ok":1}`), "loop:src")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if c.Name != "loop.in" || c.Status != commands.Pending {
		t.Fatalf("got %s %s", c.Name, c.Status)
	}
	if ttl := c.Exp.Sub(c.CreatedAt); ttl > commands.LoopInTTL+time.Second || ttl < commands.LoopInTTL-time.Second {
		t.Fatalf("exp is %v after creation, want about %v", ttl, commands.LoopInTTL)
	}
}

func TestAckOfServiceOnlyCommandIsRecorded(t *testing.T) {
	s, pool, org, dev := loopSetup(t)
	ctx := context.Background()
	var in commands.Command
	if err := store.InOrg(ctx, pool, org, func(tx pgx.Tx) error {
		var err error
		in, err = s.CreateLoopIn(ctx, tx, org, dev, json.RawMessage(`{"i":0,"v":1,"ok":1}`), "loop:src")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if c, err := s.Ack(ctx, org, dev, msg.Ack{Ref: in.ID, S: msg.StatusOK}); err != nil || c.Status != msg.StatusOK {
		t.Fatalf("ok ack: %+v, %v", c, err) // validate refuses the name; the ack must not roll back
	}
	run := createLoop(t, s, pool, org, dev, "loop.run", `{}`)
	if c, err := s.Ack(ctx, org, dev, msg.Ack{Ref: run.ID, S: msg.StatusRejected, R: msg.ReasonOutOfRange}); err != nil || c.Status != msg.StatusRejected {
		t.Fatalf("rejected ack: %+v, %v", c, err)
	}
}
