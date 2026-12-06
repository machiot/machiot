package loops_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/machiot/machiot/server/internal/commands"
	"github.com/machiot/machiot/server/internal/config"
	"github.com/machiot/machiot/server/internal/devices"
	"github.com/machiot/machiot/server/internal/live"
	"github.com/machiot/machiot/server/internal/loops"
	"github.com/machiot/machiot/server/internal/orgs"
	"github.com/machiot/machiot/server/internal/store"
	"github.com/machiot/machiot/server/internal/store/storetest"
)

var ctx = context.Background()

// golden is the 17e golden graph.
const golden = `{"nodes":[
	{"id":"lamp","type":"DOUT","params":{"pin":2,"fail_safe":1}},
	{"id":"door","type":"DIN","params":{"pin":4}}],
	"wires":[{"from":"door","to":"lamp","port":0}]}`

// withParam compares a DIN with a PARAM; setpoint is loop.param index 0.
const withParam = `{"nodes":[
	{"id":"door","type":"DIN","params":{"pin":4}},
	{"id":"set","type":"PARAM","params":{"name":"setpoint","default":0,"min":0,"max":1}},
	{"id":"hot","type":"GT"},
	{"id":"lamp","type":"DOUT","params":{"pin":2,"fail_safe":0}}],
	"wires":[{"from":"door","to":"hot","port":0},{"from":"set","to":"hot","port":1},{"from":"hot","to":"lamp","port":0}]}`

// remote drives a DOUT from another device's pin 4.
const remote = `{"nodes":[
	{"id":"far","type":"REMOTE","params":{"source":{"device":%q,"pin":4}}},
	{"id":"lamp","type":"DOUT","params":{"pin":2,"fail_safe":0}}],
	"wires":[{"from":"far","to":"lamp","port":0}]}`

type rig struct {
	svc  *loops.Service
	cmds *commands.Service
	pool *pgxpool.Pool
	org  string
	dev  string // the device the loop runs on
	src  string // a second device in the same org
	third string // a third device in the same org
}

func setup(t *testing.T) rig {
	t.Helper()
	pool := storetest.New(t)
	org, err := orgs.EnsureDefault(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	reg := devices.NewService(pool, time.Minute)
	provision := func(name string) string {
		tok, err := reg.CreateToken(ctx, org.ID, "esp32-devkit", name)
		if err != nil {
			t.Fatal(err)
		}
		p, err := reg.Provision(ctx, tok.Value, "esp32-devkit", "1.0.0")
		if err != nil {
			t.Fatal(err)
		}
		return p.DeviceID
	}
	cmds := commands.NewService(pool, config.Commands{DefaultTTL: 30 * time.Second, MaxTTL: time.Hour})
	return rig{svc: loops.NewService(pool, cmds), cmds: cmds, pool: pool, org: org.ID, dev: provision("a"), src: provision("b"), third: provision("c")}
}

func graph(t *testing.T, raw string) loops.Graph {
	t.Helper()
	g, err := loops.ParseGraph([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	return g
}

// queued lists the device's commands oldest first as "name args status".
func queued(t *testing.T, r rig) []string {
	t.Helper()
	list, err := r.cmds.List(ctx, r.org, r.dev)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]string, len(list))
	for i, c := range list {
		out[len(list)-1-i] = fmt.Sprintf("%s %s %s", c.Name, c.Args, c.Status)
	}
	return out
}

func TestSave(t *testing.T) {
	r := setup(t)
	if _, err := r.svc.Get(ctx, r.org, r.dev); !errors.Is(err, loops.ErrNotFound) {
		t.Fatalf("Get before save: %v, want ErrNotFound", err)
	}
	l, err := r.svc.Save(ctx, r.org, r.dev, graph(t, golden), "user:u")
	if err != nil {
		t.Fatal(err)
	}
	if !l.Run || l.UpdatedBy != "user:u" || len(l.Params) != 0 || l.Params == nil || l.SourceID == "" || l.FirmwareID != nil {
		t.Fatalf("saved %+v", l)
	}
	got, err := r.svc.Get(ctx, r.org, r.dev)
	if err != nil {
		t.Fatal(err)
	}
	var g loops.Graph
	if err := json.Unmarshal(got.Graph, &g); err != nil || len(g.Nodes) != 2 || g.Nodes[0].ID != "lamp" {
		t.Fatalf("stored graph %s: %v", got.Graph, err)
	}
	if q := queued(t, r); len(q) != 0 {
		t.Fatalf("Save queued %q; nothing is sent until a run or a deploy", q)
	}
}

func TestSaveCompileErrors(t *testing.T) {
	r := setup(t)
	_, err := r.svc.Save(ctx, r.org, r.dev, graph(t, `{"nodes":[{"id":"x","type":"NOPE"}],"wires":[]}`), "user:u")
	var es loops.Errors
	if !errors.As(err, &es) || len(es) == 0 || es[0].Node != "x" {
		t.Fatalf("unknown type: %v, want Errors naming x", err)
	}
	if _, err := r.svc.Get(ctx, r.org, r.dev); !errors.Is(err, loops.ErrNotFound) {
		t.Fatalf("a failed save stored a loop: %v", err)
	}
	if _, err := r.svc.Save(ctx, r.org, "01NOSUCHDEVICE0000000000000", graph(t, golden), "user:u"); !errors.Is(err, loops.ErrNotFound) {
		t.Fatalf("missing device: %v", err)
	}
}

func TestCheckDoesNotStore(t *testing.T) {
	r := setup(t)
	c, err := r.svc.Check(ctx, r.org, r.dev, graph(t, golden))
	if err != nil || c.SourceID == 0 {
		t.Fatalf("Check: %v %v", c.SourceID, err)
	}
	if _, err := r.svc.Get(ctx, r.org, r.dev); !errors.Is(err, loops.ErrNotFound) {
		t.Fatalf("Check stored a loop: %v", err)
	}
	if q := queued(t, r); len(q) != 0 {
		t.Fatalf("Check queued %q", q)
	}
}

func TestSaveLinks(t *testing.T) {
	r := setup(t)
	if _, err := r.svc.Save(ctx, r.org, r.dev, graph(t, fmt.Sprintf(remote, r.src)), "user:u"); err != nil {
		t.Fatal(err)
	}
	links := func() []string {
		var out []string
		err := store.InOrg(ctx, r.pool, r.org, func(tx pgx.Tx) error {
			rows, err := tx.Query(ctx, `SELECT src_device, src_kind, src_ref, remote_idx FROM loop_links WHERE dst_device = $1`, r.dev)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var dev, kind, ref string
				var idx int
				if err := rows.Scan(&dev, &kind, &ref, &idx); err != nil {
					return err
				}
				out = append(out, fmt.Sprintf("%t %s %s %d", dev == r.src, kind, ref, idx))
			}
			return rows.Err()
		})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if got := links(); len(got) != 1 || got[0] != "true pin 4 0" {
		t.Fatalf("links %q", got)
	}
	// A save without the REMOTE drops the link.
	if _, err := r.svc.Save(ctx, r.org, r.dev, graph(t, golden), "user:u"); err != nil {
		t.Fatal(err)
	}
	if got := links(); len(got) != 0 {
		t.Fatalf("links after save %q", got)
	}
	// A source outside the organisation is invisible under RLS, so it reads as missing.
	_, err := r.svc.Save(ctx, r.org, r.dev, graph(t, fmt.Sprintf(remote, "01OTHERORGDEVICE00000000000")), "user:u")
	var es loops.Errors
	if !errors.As(err, &es) || len(es) != 1 || es[0].Node != "far" || es[0].Reason != "invalid" {
		t.Fatalf("unknown source: %v", err)
	}
}

func TestSaveKeepsParamValues(t *testing.T) {
	r := setup(t)
	if _, err := r.svc.Save(ctx, r.org, r.dev, graph(t, withParam), "user:u"); err != nil {
		t.Fatal(err)
	}
	// Set the stored value directly; SetParam is covered below.
	err := store.InOrg(ctx, r.pool, r.org, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE loops SET params = '[{"name":"setpoint","value":1,"default":0,"min":0,"max":1}]' WHERE device_id = $1`, r.dev)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	l, err := r.svc.Save(ctx, r.org, r.dev, graph(t, withParam), "user:u")
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Params) != 1 || l.Params[0] != (loops.Value{Name: "setpoint", Value: 1, Default: 0, Min: 0, Max: 1}) {
		t.Fatalf("params %+v", l.Params)
	}
}

func TestSetRun(t *testing.T) {
	r := setup(t)
	if _, err := r.svc.SetRun(ctx, r.org, r.dev, true, "user:u"); !errors.Is(err, loops.ErrNotFound) {
		t.Fatalf("run without a loop: %v", err)
	}
	if _, err := r.svc.Save(ctx, r.org, r.dev, graph(t, golden), "user:u"); err != nil {
		t.Fatal(err)
	}
	l, err := r.svc.SetRun(ctx, r.org, r.dev, true, "user:v")
	if err != nil || !l.Run || l.UpdatedBy != "user:v" {
		t.Fatalf("SetRun: %+v %v", l, err)
	}
	if q := queued(t, r); strings.Join(q, "\n") != "loop.run {} pending" {
		t.Fatalf("queued %q", q)
	}
	if l, err = r.svc.SetRun(ctx, r.org, r.dev, false, "user:u"); err != nil || l.Run {
		t.Fatalf("SetRun stop: %+v %v", l, err)
	}
	if q := queued(t, r); strings.Join(q, "\n") != "loop.run {} pending\nloop.stop {} pending" {
		t.Fatalf("queued %q", q)
	}
	if d, err := r.svc.Desired(ctx, r.org, r.dev); err != nil || d == nil || d.Run {
		t.Fatalf("Desired: %+v %v", d, err)
	}
}

func TestSetParam(t *testing.T) {
	r := setup(t)
	if _, err := r.svc.Save(ctx, r.org, r.dev, graph(t, withParam), "user:u"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.SetParam(ctx, r.org, r.dev, "nope", 1, "user:u"); !errors.Is(err, loops.ErrUnknownParam) {
		t.Fatalf("unknown param: %v", err)
	}
	if _, err := r.svc.SetParam(ctx, r.org, r.dev, "setpoint", 2, "user:u"); !errors.Is(err, loops.ErrOutOfRange) {
		t.Fatalf("out of range: %v", err)
	}
	hub := live.NewHub()
	r.svc.Live = hub
	events, stop := hub.Subscribe(r.org)
	defer stop()
	l, err := r.svc.SetParam(ctx, r.org, r.dev, "setpoint", 1, "user:u")
	if err != nil || l.Params[0].Value != 1 {
		t.Fatalf("SetParam: %+v %v", l, err)
	}
	// Open panels learn of the change: a loop event with the reported state unchanged.
	select {
	case e := <-events:
		if e.Type != live.TypeLoop || e.DeviceID != r.dev || e.Data != nil {
			t.Fatalf("event %+v", e)
		}
	case <-time.After(time.Second):
		t.Fatal("no live event for the param change")
	}
	if q := queued(t, r); len(q) != 1 || q[0] != `loop.param {"i":0,"v":1} pending` {
		t.Fatalf("queued %q", q)
	}
	d, err := r.svc.Desired(ctx, r.org, r.dev)
	if err != nil || d == nil || !d.Run || len(d.Params) != 1 || d.Params[0] != 1 {
		t.Fatalf("Desired: %+v %v", d, err)
	}
}

func TestForce(t *testing.T) {
	r := setup(t)
	if _, err := r.svc.Save(ctx, r.org, r.dev, graph(t, golden), "user:u"); err != nil {
		t.Fatal(err)
	}
	one, two := int32(1), int32(2)
	if err := r.svc.Force(ctx, r.org, r.dev, 2, &one, "user:u"); !errors.Is(err, loops.ErrUnknownInput) {
		t.Fatalf("force an output: %v", err)
	}
	if err := r.svc.Force(ctx, r.org, r.dev, 4, &two, "user:u"); !errors.Is(err, loops.ErrOutOfRange) {
		t.Fatalf("2 on a digital input: %v", err)
	}
	if err := r.svc.Force(ctx, r.org, r.dev, 4, &one, "user:u"); err != nil {
		t.Fatal(err)
	}
	if err := r.svc.Force(ctx, r.org, r.dev, 4, nil, "user:u"); err != nil {
		t.Fatal(err)
	}
	if q := queued(t, r); len(q) != 2 || q[0] != `loop.force {"p":4,"v":1} pending` || q[1] != `loop.force {"p":4} pending` {
		t.Fatalf("queued %q", q)
	}
	if in := loops.InputsOf(graph(t, golden)); len(in) != 1 || in[0] != (loops.Input{Pin: 4}) {
		t.Fatalf("InputsOf: %+v", in)
	}
}

func TestDelete(t *testing.T) {
	r := setup(t)
	if err := r.svc.Delete(ctx, r.org, r.dev, "user:u"); !errors.Is(err, loops.ErrNotFound) {
		t.Fatalf("delete without a loop: %v", err)
	}
	if _, err := r.svc.Save(ctx, r.org, r.dev, graph(t, fmt.Sprintf(remote, r.src)), "user:u"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.SetRun(ctx, r.org, r.dev, true, "user:u"); err != nil {
		t.Fatal(err)
	}
	if err := r.svc.Delete(ctx, r.org, r.dev, "user:u"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.Get(ctx, r.org, r.dev); !errors.Is(err, loops.ErrNotFound) {
		t.Fatalf("Get after delete: %v", err)
	}
	if d, err := r.svc.Desired(ctx, r.org, r.dev); err != nil || d != nil {
		t.Fatalf("Desired after delete: %+v %v", d, err)
	}
	if q := queued(t, r); len(q) == 0 || q[len(q)-1] != "loop.stop {} pending" {
		t.Fatalf("queued %q", q)
	}
	var n int
	err := store.InOrg(ctx, r.pool, r.org, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM loop_links`).Scan(&n)
	})
	if err != nil || n != 0 {
		t.Fatalf("links after delete: %d %v", n, err)
	}
}

// A server upgrade can generate different code from a stored graph: a deploy stores the new id, so
// MarkDeployed matches and the loop does not stay "pending deploy" until it is saved again.
func TestStoredSourceAdoptsTheNewSourceID(t *testing.T) {
	r := setup(t)
	if _, err := r.svc.Save(ctx, r.org, r.dev, graph(t, golden), "user:u"); err != nil {
		t.Fatal(err)
	}
	var id, stored string
	err := store.InOrg(ctx, r.pool, r.org, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE loops SET source_id = 'deadbeef' WHERE device_id = $1`, r.dev); err != nil {
			return err // as a loop saved by an older server
		}
		c, err := loops.StoredSource(ctx, tx, r.org, r.dev)
		if err != nil {
			return err
		}
		id = fmt.Sprintf("%08x", c.SourceID)
		return tx.QueryRow(ctx, `SELECT source_id FROM loops WHERE device_id = $1`, r.dev).Scan(&stored)
	})
	if err != nil {
		t.Fatal(err)
	}
	if stored != id {
		t.Fatalf("source_id %q, want the deployed %q", stored, id)
	}
}
