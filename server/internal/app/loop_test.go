package app

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/machiot/machiot/loopfmt"
	"github.com/machiot/machiot/profiles"
	"github.com/machiot/machiot/server/internal/loops"
	"github.com/machiot/machiot/server/internal/sim"
	"github.com/machiot/machiot/server/internal/store"
)

// TestLoopEndToEnd: a's loop drives pin 2 from pin 4 of a second device b.
func TestLoopEndToEnd(t *testing.T) {
	ia := startIsolation(t)
	ctx := context.Background()
	pt, err := ia.devs.CreateToken(ctx, ia.a.org, "esp32-devkit", "a-source")
	if err != nil {
		t.Fatal(err)
	}
	b, err := ia.devs.Provision(ctx, pt.Value, "esp32-devkit", "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	g := fmt.Sprintf(`{"nodes":[
		{"id":"far","type":"REMOTE","params":{"source":{"device":%q,"pin":4},"on_stale":"fallback","fallback":0}},
		{"id":"lamp","type":"DOUT","params":{"pin":2,"fail_safe":0}}],
		"wires":[{"from":"far","to":"lamp","port":0}]}`, b.DeviceID)
	path := "/api/v1/devices/" + ia.a.device + "/loop"
	if st, body := ia.send(t, ia.a, "cookie", "PUT", path, g); st != http.StatusOK {
		t.Fatalf("deploy: %d %s", st, body)
	}
	if st, body := ia.send(t, ia.a, "cookie", "POST", path+"/run", ""); st != http.StatusOK {
		t.Fatalf("run: %d %s", st, body)
	}

	// The sim runs the nodes a firmware build of the graph carries: compile it the same way.
	gr, err := loops.ParseGraph([]byte(g))
	if err != nil {
		t.Fatal(err)
	}
	prof, err := profiles.Load("esp32-devkit")
	if err != nil {
		t.Fatal(err)
	}
	comp, err := loops.Compile(gr, prof)
	if err != nil {
		t.Fatal(err)
	}
	nodes := comp.Nodes
	start := func(id, secret string, loop []loopfmt.Node) *sim.Sim {
		s, err := sim.Start(sim.Options{URL: "ws" + ia.srv.URL[len("http"):] + "/v1/device/ws",
			DeviceID: id, Secret: secret, Profile: prof, FW: "0.0.0-sim", Loop: loop})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.Close)
		return s
	}
	// a is a loop build of the deployed graph; hello re-sends run and the REMOTE's source value.
	sa := start(ia.a.device, ia.a.deviceSecret, nodes)
	sb := start(b.DeviceID, b.Secret, nil)
	pin2 := func() int {
		for _, p := range sa.Pins() {
			if p.P == 2 {
				return p.V
			}
		}
		return -1
	}
	online := func(id string) bool {
		var on bool
		if err := store.System(ctx, ia.pool, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT online FROM devices WHERE id = $1`, id).Scan(&on)
		}); err != nil {
			t.Fatal(err)
		}
		return on
	}
	until(t, "a runs its loop with pin 2 low", func() bool { return pin2() == 0 })
	until(t, "b is online", func() bool { return online(b.DeviceID) })

	// b's sim drops SetInput events until its hello reply arrives, and a level
	// it already holds sends nothing. So each retry toggles the level: the
	// first change after the reply goes out, and pin 2 follows it.
	v := 1
	for deadline := time.Now().Add(10 * time.Second); pin2() != 1; time.Sleep(200 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting: a's pin 2 never followed b's pin 4")
		}
		sb.SetInput(4, v)
		v = 1 - v
	}

	// The cut-off is the database clock, so the ok 0 must be created after it.
	var cut time.Time
	if err := store.System(ctx, ia.pool, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT now()`).Scan(&cut)
	}); err != nil {
		t.Fatal(err)
	}
	sb.Close() // cut b's link
	until(t, "a acked a loop.in ok 0 created after b dropped", func() bool {
		var n int
		if err := store.System(ctx, ia.pool, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT count(*) FROM commands WHERE device_id = $1 AND name = 'loop.in'
				AND args->>'ok' = '0' AND status = 'ok' AND created_at > $2`, ia.a.device, cut).Scan(&n)
		}); err != nil {
			t.Fatal(err)
		}
		return n > 0
	})
	until(t, "a's pin 2 falls back to 0 once b's value is stale", func() bool { return pin2() == 0 })
	time.Sleep(3 * sim.ScanEvery)
	if v := pin2(); v != 0 {
		t.Fatalf("pin 2 = %d after b dropped; want the REMOTE fallback 0 with the loop still running", v)
	}
}
