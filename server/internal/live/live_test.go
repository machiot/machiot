package live

import (
	"sync"
	"testing"
)

func TestHubScopesByOrg(t *testing.T) {
	h := NewHub()
	a, stopA := h.Subscribe("org-a")
	defer stopA()
	a2, stopA2 := h.Subscribe("org-a")
	defer stopA2()
	b, stopB := h.Subscribe("org-b")
	defer stopB()

	h.Publish("org-a", Event{Type: TypePresence, DeviceID: "dev-a", Data: Presence{Online: true}})
	for _, ch := range []<-chan Event{a, a2} {
		select {
		case e := <-ch:
			if e.DeviceID != "dev-a" || e.Data != (Presence{Online: true}) {
				t.Fatalf("got %+v", e)
			}
		default:
			t.Fatal("subscriber of org-a got nothing")
		}
	}
	select {
	case e := <-b:
		t.Fatalf("org-b got %+v", e)
	default:
	}
}

func TestHubDropsSlowSubscriber(t *testing.T) {
	h := NewHub()
	slow, stop := h.Subscribe("o")
	defer stop()
	fast, stopFast := h.Subscribe("o")
	defer stopFast()

	for i := 0; i < Buffer+5; i++ {
		h.Publish("o", Event{Type: TypePins, DeviceID: "d"})
		<-fast // fast keeps up and is never dropped
	}
	n := 0
	for range slow { // closed after the buffered events
		n++
	}
	if n != Buffer {
		t.Fatalf("slow subscriber got %d events before close, want %d", n, Buffer)
	}
	h.Publish("o", Event{Type: TypePins})
	if _, ok := <-fast; !ok {
		t.Fatal("fast subscriber was dropped")
	}
}

func TestHubStop(t *testing.T) {
	h := NewHub()
	ch, stop := h.Subscribe("o")
	stop()
	stop() // idempotent
	if _, ok := <-ch; ok {
		t.Fatal("channel still open after stop")
	}
	h.Publish("o", Event{}) // no subscribers: no panic

	var nilHub *Hub
	nilHub.Publish("o", Event{})
}

func TestHubConcurrent(t *testing.T) {
	h := NewHub()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				h.Publish("o", Event{Type: TypePins})
			}
		}()
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				_, stop := h.Subscribe("o")
				stop()
			}
		}()
	}
	wg.Wait()
}

func TestHubBulkyEventsOnlyToFollowers(t *testing.T) {
	h := NewHub()
	all, stopAll := h.Subscribe("o")
	defer stopAll()
	d1, stop1 := h.Follow("o", "d1")
	defer stop1()

	h.Publish("o", Event{Type: TypeTelemetry, DeviceID: "d1"})
	h.Publish("o", Event{Type: TypeTelemetry, DeviceID: "d2"})
	h.Publish("o", Event{Type: TypePresence, DeviceID: "d2"})

	if e := <-d1; e.Type != TypeTelemetry || e.DeviceID != "d1" {
		t.Fatalf("follower got %+v first", e)
	}
	if e := <-d1; e.Type != TypePresence { // d2's telemetry skipped; presence goes to everyone
		t.Fatalf("follower got %+v second", e)
	}
	if e := <-all; e.Type != TypePresence {
		t.Fatalf("plain subscriber got %+v", e)
	}
}

func TestFollowSeveral(t *testing.T) {
	h := NewHub()
	ch, stop := h.Follow("o", "a", "b")
	defer stop()
	for _, dev := range []string{"a", "c", "b"} {
		h.Publish("o", Event{Type: TypeTelemetry, DeviceID: dev})
	}
	got := []string{(<-ch).DeviceID, (<-ch).DeviceID}
	if got[0] != "a" || got[1] != "b" {
		t.Fatalf("got %v, want a then b", got)
	}
	select {
	case e := <-ch:
		t.Fatalf("unexpected %+v", e)
	default:
	}
}
