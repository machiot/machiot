package commands_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/machiot/machiot/server/internal/commands"
	"github.com/machiot/machiot/server/internal/store"
)

func TestFeatureAbsent(t *testing.T) {
	ctx := context.Background()
	s, pool, org, dev := loopSetup(t)
	send := func(name, args string) error {
		_, err := s.Create(ctx, org, dev, commands.New{Name: name, Args: json.RawMessage(args), CreatedBy: "user:u"})
		return err
	}
	if err := send("pin.write", `{"p":2,"v":1}`); err != nil { // never said hello: the profile's caps
		t.Fatalf("before hello: %v", err)
	}
	if err := store.System(ctx, pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE devices SET caps = '{ota,telem,loop}' WHERE id = $1`, dev)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ name, args string }{{"pin.write", `{"p":2,"v":1}`}, {"pwm.set", `{"p":2,"duty":10}`}, {"i2c.scan", `{}`}} {
		if err := send(c.name, c.args); !errors.Is(err, commands.ErrFeatureAbsent) {
			t.Errorf("%s on a loop build: %v, want ErrFeatureAbsent", c.name, err)
		}
	}
	// loop.stop is the loop service's (Create refuses it); CreateLoop checks the loop cap.
	if err := store.InOrg(ctx, pool, org, func(tx pgx.Tx) error {
		_, err := s.CreateLoop(ctx, tx, org, dev, "loop.stop", json.RawMessage(`{}`), "user:u")
		return err
	}); err != nil {
		t.Fatalf("loop.stop on a loop build: %v", err)
	}
}
