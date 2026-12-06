package loops_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/machiot/machiot/server/internal/alerts"
	"github.com/machiot/machiot/server/internal/loops"
	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/store"
)

// ins lists dev's loop.in commands oldest first as "i v ok status".
func ins(t *testing.T, r rig, dev string) []string {
	t.Helper()
	list, err := r.cmds.List(ctx, r.org, dev)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for i := len(list) - 1; i >= 0; i-- {
		if list[i].Name != "loop.in" {
			continue
		}
		var a struct{ I, V, OK int }
		if err := json.Unmarshal(list[i].Args, &a); err != nil {
			t.Fatal(err)
		}
		out = append(out, fmt.Sprintf("%d %d %d %s", a.I, a.V, a.OK, list[i].Status))
	}
	return out
}

// sql runs one statement as the system role.
func sql(t *testing.T, r rig, q string, args ...any) {
	t.Helper()
	if err := store.System(ctx, r.pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, q, args...)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func TestHelloNoServerLoopStopsDevice(t *testing.T) {
	r := setup(t)
	if d, err := r.svc.Hello(ctx, r.org, r.dev, nil); d != nil || err != nil { // a board without the loop capability
		t.Fatalf("nil hello: %v %v", d, err)
	}
	d, err := r.svc.Hello(ctx, r.org, r.dev, &msg.LoopHello{ID: "deadbeef", State: msg.LoopRun})
	if d == nil || d.Run || err != nil {
		t.Fatalf("got %v %v", d, err)
	}
	if q := queued(t, r); len(q) != 0 {
		t.Fatalf("queued %q", q)
	}
}

func TestHelloSameIDSendsParams(t *testing.T) {
	r := setup(t)
	l, err := r.svc.Save(ctx, r.org, r.dev, graph(t, withParam), "user:u")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.SetParam(ctx, r.org, r.dev, "setpoint", 1, "user:u"); err != nil {
		t.Fatal(err)
	}
	before := len(queued(t, r))
	d, err := r.svc.Hello(ctx, r.org, r.dev, &msg.LoopHello{ID: l.SourceID, State: msg.LoopStop})
	if err != nil || d == nil || !d.Run || len(d.Params) != 1 || d.Params[0] != 1 { // a first save runs
		t.Fatalf("desired %+v, %v", d, err)
	}
	if n := len(queued(t, r)); n != before {
		t.Fatalf("same id queued %d more commands", n-before)
	}
	got, err := r.svc.Get(ctx, r.org, r.dev)
	if err != nil || got.ReportedID != l.SourceID || got.ReportedState != "stop" {
		t.Fatalf("reported %+v, %v", got, err)
	}
}

func TestHelloDifferentIDQueuesNothing(t *testing.T) {
	r := setup(t)
	if _, err := r.svc.Save(ctx, r.org, r.dev, graph(t, withParam), "user:u"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.SetParam(ctx, r.org, r.dev, "setpoint", 1, "user:u"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.SetRun(ctx, r.org, r.dev, true, "user:u"); err != nil {
		t.Fatal(err)
	}
	before := len(queued(t, r))
	d, err := r.svc.Hello(ctx, r.org, r.dev, &msg.LoopHello{State: msg.LoopStop})
	if err != nil || d == nil || !d.Run || len(d.Params) != 1 || d.Params[0] != 1 {
		t.Fatalf("desired %+v, %v", d, err)
	}
	if n := len(queued(t, r)); n != before {
		t.Fatalf("hello queued %d commands", n-before)
	}
}

func TestHelloSendsSourceValues(t *testing.T) {
	r := setup(t)
	if _, err := r.svc.Save(ctx, r.org, r.dev, graph(t, fmt.Sprintf(remote, r.src)), "user:u"); err != nil {
		t.Fatal(err)
	}
	h := &msg.LoopHello{State: msg.LoopStop}
	hello := func() {
		t.Helper()
		if _, err := r.svc.Hello(ctx, r.org, r.dev, h); err != nil {
			t.Fatal(err)
		}
	}
	hello() // the source never reported pin 4
	sql(t, r, `INSERT INTO pins (org_id, device_id, pin, reported_value) VALUES ($1, $2, 4, 7)`, r.org, r.src)
	hello() // known, but the source is offline
	sql(t, r, `UPDATE devices SET online = true WHERE id = $1`, r.src)
	hello()
	want := []string{"0 0 0 pending", "0 0 0 pending", "0 7 1 pending"}
	if got := ins(t, r, r.dev); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("loop.in %q, want %q", got, want)
	}
}

// emitter has an EMIT_EVT "ev" fed by DIN 4.
const emitter = `{"nodes":[
	{"id":"door","type":"DIN","params":{"pin":4}},
	{"id":"ev","type":"EMIT_EVT","params":{"name":"door"}}],
	"wires":[{"from":"door","to":"ev","port":0}]}`

// remoteEmit is a REMOTE on emit "ev" of device %q driving DOUT 2.
const remoteEmit = `{"nodes":[
	{"id":"far","type":"REMOTE","params":{"source":{"device":%q,"emit":"ev"}}},
	{"id":"lamp","type":"DOUT","params":{"pin":2,"fail_safe":0}}],
	"wires":[{"from":"far","to":"lamp","port":0}]}`

func TestRelayPin(t *testing.T) {
	r := setup(t)
	if _, err := r.svc.Save(ctx, r.org, r.dev, graph(t, fmt.Sprintf(remote, r.src)), "user:u"); err != nil {
		t.Fatal(err)
	}
	for _, ev := range []msg.Event{{P: 4, V: 1, K: "change"}, {P: 5, V: 1, K: "change"}} {
		if err := r.svc.Relay(ctx, r.org, r.src, ev); err != nil {
			t.Fatal(err)
		}
	}
	if got := ins(t, r, r.dev); fmt.Sprint(got) != "[0 1 1 pending]" {
		t.Fatalf("loop.in %q, want only pin 4's", got)
	}
}

func TestRelayEmit(t *testing.T) {
	r := setup(t)
	if _, err := r.svc.Save(ctx, r.org, r.src, graph(t, emitter), "user:u"); err != nil {
		t.Fatal(err)
	}
	cc, err := r.svc.Check(ctx, r.org, r.src, graph(t, emitter)) // for the slot of "ev"
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.Save(ctx, r.org, r.dev, graph(t, fmt.Sprintf(remoteEmit, r.src)), "user:u"); err != nil {
		t.Fatal(err)
	}
	n := cc.Slots["ev"]
	if err := r.svc.Relay(ctx, r.org, r.src, msg.Event{K: "loop", N: &n, V: 5}); err != nil {
		t.Fatal(err)
	}
	if got := ins(t, r, r.dev); fmt.Sprint(got) != "[0 5 1 pending]" {
		t.Fatalf("loop.in %q", got)
	}
	// hello sends the stored emitted value to a reconnecting subscriber
	sql(t, r, `UPDATE devices SET online = true WHERE id = $1`, r.src)
	if _, err := r.svc.Hello(ctx, r.org, r.dev, &msg.LoopHello{State: msg.LoopStop}); err != nil {
		t.Fatal(err)
	}
	if got := ins(t, r, r.dev); fmt.Sprint(got) != "[0 5 1 pending 0 5 1 pending]" {
		t.Fatalf("loop.in after hello %q", got)
	}
}

func TestUnlink(t *testing.T) {
	r := setup(t)
	if _, err := r.svc.Save(ctx, r.org, r.dev, graph(t, fmt.Sprintf(remote, r.src)), "user:u"); err != nil {
		t.Fatal(err)
	}
	if err := r.svc.Unlink(ctx, r.org, r.src); err != nil {
		t.Fatal(err)
	}
	if got := ins(t, r, r.dev); fmt.Sprint(got) != "[0 0 0 pending]" {
		t.Fatalf("loop.in %q", got)
	}
	var nilSvc *loops.Service
	if err := nilSvc.Unlink(ctx, r.org, r.src); err != nil {
		t.Fatal(err)
	}
}

func TestRelayFault(t *testing.T) {
	r := setup(t)
	r.svc.Alerts = alerts.NewService(r.pool)
	if _, err := r.svc.Save(ctx, r.org, r.dev, graph(t, golden), "user:u"); err != nil {
		t.Fatal(err)
	}
	for _, ev := range []msg.Event{{K: "loop_fault", R: "budget"}, {K: "loop_fault", R: "budget"}} {
		if err := r.svc.Relay(ctx, r.org, r.dev, ev); err != nil {
			t.Fatal(err)
		}
	}
	l, err := r.svc.Get(ctx, r.org, r.dev)
	if err != nil || l.ReportedState != "fault" || l.ReportedR != "budget" {
		t.Fatalf("reported_state %q, reported_r %q, %v", l.ReportedState, l.ReportedR, err)
	}
	var kinds string
	if err := store.System(ctx, r.pool, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT string_agg(kind || '/' || subject, ',' ORDER BY kind) FROM alerts WHERE device_id = $1`, r.dev).Scan(&kinds)
	}); err != nil {
		t.Fatal(err)
	}
	if kinds != "loop_fault/budget" {
		t.Fatalf("alerts %q", kinds)
	}
}

func TestSaveResetsEmitted(t *testing.T) {
	r := setup(t)
	if _, err := r.svc.Save(ctx, r.org, r.dev, graph(t, golden), "user:u"); err != nil {
		t.Fatal(err)
	}
	sql(t, r, `UPDATE loops SET emitted = '{"0": 5}' WHERE device_id = $1`, r.dev)
	if _, err := r.svc.Save(ctx, r.org, r.dev, graph(t, withParam), "user:u"); err != nil {
		t.Fatal(err)
	}
	var emitted string
	if err := store.System(ctx, r.pool, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT emitted::text FROM loops WHERE device_id = $1`, r.dev).Scan(&emitted)
	}); err != nil {
		t.Fatal(err)
	}
	if emitted != "{}" {
		t.Fatalf("emitted after redeploy = %s, want {}", emitted)
	}
}

func TestAckUpdatesReportedState(t *testing.T) {
	r := setup(t)
	if _, err := r.svc.Save(ctx, r.org, r.dev, graph(t, withParam), "user:u"); err != nil {
		t.Fatal(err)
	}
	ackOK := func(name string) {
		t.Helper()
		list, err := r.cmds.List(ctx, r.org, r.dev)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range list {
			if c.Name == name {
				if _, err := r.cmds.Ack(ctx, r.org, r.dev, msg.Ack{Ref: c.ID, S: msg.StatusOK}); err != nil {
					t.Fatal(err)
				}
				return
			}
		}
		t.Fatalf("no %s", name)
	}
	if _, err := r.svc.SetRun(ctx, r.org, r.dev, true, "user:u"); err != nil {
		t.Fatal(err)
	}
	ackOK("loop.run")
	if got, err := r.svc.Get(ctx, r.org, r.dev); err != nil || got.ReportedState != "run" {
		t.Fatalf("after ok run: %+v, %v", got, err)
	}
	if _, err := r.svc.SetRun(ctx, r.org, r.dev, false, "user:u"); err != nil {
		t.Fatal(err)
	}
	ackOK("loop.stop")
	if got, err := r.svc.Get(ctx, r.org, r.dev); err != nil || got.ReportedState != "stop" {
		t.Fatalf("after ok stop: %+v, %v", got, err)
	}
}

func TestRefreshResendsSourceValues(t *testing.T) {
	r := setup(t)
	if _, err := r.svc.Save(ctx, r.org, r.dev, graph(t, fmt.Sprintf(remote, r.src)), "user:u"); err != nil {
		t.Fatal(err)
	}
	sql(t, r, `INSERT INTO pins (org_id, device_id, pin, reported_value) VALUES ($1, $2, 4, 1)`, r.org, r.src)
	if err := r.svc.RefreshPins(ctx, r.org, r.src); err != nil { // the source's state, no value change
		t.Fatal(err)
	}
	if got := ins(t, r, r.dev); fmt.Sprint(got) != "[0 1 1 pending]" {
		t.Fatalf("after state %q", got)
	}
	// an emit source: hello re-sends the stored value
	r2 := setup(t)
	if _, err := r2.svc.Save(ctx, r2.org, r2.src, graph(t, emitter), "user:u"); err != nil {
		t.Fatal(err)
	}
	cc, _ := r2.svc.Check(ctx, r2.org, r2.src, graph(t, emitter))
	if _, err := r2.svc.Save(ctx, r2.org, r2.dev, graph(t, fmt.Sprintf(remoteEmit, r2.src)), "user:u"); err != nil {
		t.Fatal(err)
	}
	n := cc.Slots["ev"]
	if err := r2.svc.Relay(ctx, r2.org, r2.src, msg.Event{K: "loop", N: &n, V: 5}); err != nil {
		t.Fatal(err)
	}
	if err := r2.svc.RefreshEmitted(ctx, r2.org, r2.src); err != nil {
		t.Fatal(err)
	}
	if got := ins(t, r2, r2.dev); fmt.Sprint(got) != "[0 5 1 pending 0 5 1 pending]" {
		t.Fatalf("after source hello %q", got)
	}
}

// A subscriber whose build has no loop feature is skipped: the source's value still reaches the
// others, and its own hello still succeeds.
func TestRelaySkipsDeviceWithoutLoop(t *testing.T) {
	r := setup(t)
	for _, dev := range []string{r.dev, r.third} {
		if _, err := r.svc.Save(ctx, r.org, dev, graph(t, fmt.Sprintf(remote, r.src)), "user:u"); err != nil {
			t.Fatal(err)
		}
	}
	sql(t, r, `UPDATE devices SET caps = '{ota}' WHERE id = $1`, r.dev) // no loop cap
	if err := r.svc.Relay(ctx, r.org, r.src, msg.Event{P: 4, V: 1, K: "change"}); err != nil {
		t.Fatalf("Relay: %v", err)
	}
	if got := ins(t, r, r.third); fmt.Sprint(got) != "[0 1 1 pending]" {
		t.Fatalf("subscriber with the loop cap: loop.in %q", got)
	}
	if got := ins(t, r, r.dev); len(got) != 0 {
		t.Fatalf("subscriber without the loop cap: loop.in %q, want none", got)
	}
	if _, err := r.svc.Hello(ctx, r.org, r.dev, &msg.LoopHello{ID: "deadbeef", State: msg.LoopStop}); err != nil {
		t.Fatalf("Hello on a device without the loop cap: %v", err)
	}
}

// A save that changes only a tunable param keeps the id and retunes a device running that build.
func TestSaveTunesARunningBuild(t *testing.T) {
	r := setup(t)
	l, err := r.svc.Save(ctx, r.org, r.dev, graph(t, withParam), "user:u")
	if err != nil {
		t.Fatal(err)
	}
	wider := strings.Replace(withParam, `"max":1}`, `"max":5}`, 1)
	if l2, err := r.svc.Save(ctx, r.org, r.dev, graph(t, wider), "user:u"); err != nil || l2.SourceID != l.SourceID {
		t.Fatalf("retuned id %s, want %s: %v", l2.SourceID, l.SourceID, err)
	}
	if q := queued(t, r); len(q) != 0 { // no device runs it yet
		t.Fatalf("queued %q", q)
	}
	d, err := r.svc.Hello(ctx, r.org, r.dev, &msg.LoopHello{ID: l.SourceID, State: msg.LoopRun})
	if err != nil || d.Tune == nil || d.Tune.ID != l.SourceID || !strings.Contains(fmt.Sprint(d.Tune.T), " 0 327680]") {
		t.Fatalf("desired %+v, %v", d, err)
	}
	if _, err := r.svc.Save(ctx, r.org, r.dev, graph(t, withParam), "user:u"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.Save(ctx, r.org, r.dev, graph(t, withParam), "user:u"); err != nil { // unchanged: nothing more
		t.Fatal(err)
	}
	q := queued(t, r)
	if len(q) != 1 || !strings.HasPrefix(q[0], "loop.tune ") || !strings.Contains(q[0], `"id":"`+l.SourceID+`"`) ||
		!strings.Contains(q[0], ",0,65536]]") {
		t.Fatalf("queued %q", q)
	}
	moved := strings.Replace(withParam, `"pin":2,`, `"pin":5,`, 1)
	l3, err := r.svc.Save(ctx, r.org, r.dev, graph(t, moved), "user:u")
	if err != nil || l3.SourceID == l.SourceID {
		t.Fatalf("a moved pin kept id %s: %v", l3.SourceID, err)
	}
	if d, _ := r.svc.Desired(ctx, r.org, r.dev); d.Tune != nil || len(queued(t, r)) != 1 {
		t.Fatalf("another build got a tune: %+v", d)
	}
}
