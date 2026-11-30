package commands

import (
	"reflect"
	"testing"

	"github.com/machiot/machiot/server/internal/live"
	"github.com/machiot/machiot/server/internal/msg"
)

func TestCommandEvents(t *testing.T) {
	s, _, org, _, dev := setup(t)
	s.Live = live.NewHub()
	ch, stop := s.Live.Subscribe(org)
	defer stop()
	next := func(typ string, data any) {
		t.Helper()
		select {
		case e := <-ch:
			if e.Type != typ || e.DeviceID != dev || !reflect.DeepEqual(e.Data, data) {
				t.Fatalf("got %+v, want %s %+v", e, typ, data)
			}
		default:
			t.Fatalf("no %s event", typ)
		}
	}

	w := mustCreate(t, s, org, dev, "pin.write", `{"p":2,"v":1}`)
	next(live.TypeCommand, live.CommandStatus{ID: w.ID, Status: w.Status})
	next(live.TypePins, nil)

	if _, err := s.Ack(ctx, org, dev, ack(w.ID, msg.StatusOK, "", "")); err != nil {
		t.Fatal(err)
	}
	next(live.TypeCommand, live.CommandStatus{ID: w.ID, Status: msg.StatusOK})
	next(live.TypePins, nil)
	if _, err := s.Ack(ctx, org, dev, ack(w.ID, msg.StatusOK, "", "")); err == nil {
		t.Fatal("second ack accepted")
	}

	p := mustCreate(t, s, org, dev, "ping", "")
	next(live.TypeCommand, live.CommandStatus{ID: p.ID, Status: p.Status}) // not a pin command: no pins event
	clock(s, p.Exp)
	if n, err := s.ExpireDue(ctx); err != nil || n != 1 {
		t.Fatalf("ExpireDue = %d, %v; want 1", n, err)
	}
	next(live.TypeCommand, live.CommandStatus{ID: p.ID, Status: msg.StatusExpired})

	select {
	case e := <-ch:
		t.Fatalf("unexpected %+v (a duplicate ack publishes nothing)", e)
	default:
	}
}
