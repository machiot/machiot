package sim

import (
	"bytes"
	"testing"
	"time"

	"github.com/machiot/machiot/server/internal/msg"
)

func TestParseChaos(t *testing.T) {
	c, err := ParseChaos("drop-link, clock-skew=-1h,replay,duplicate,slow-link=50ms,flood")
	want := Chaos{DropLink: 30 * time.Second, ClockSkew: -time.Hour, Replay: true, Duplicate: true, SlowLink: 50 * time.Millisecond, Flood: 100}
	if err != nil || c != want {
		t.Fatalf("got %+v, %v; want %+v", c, err, want)
	}
	if c, err := ParseChaos(""); err != nil || c != (Chaos{}) {
		t.Fatalf("empty spec: %+v, %v", c, err)
	}
	for _, bad := range []string{"tornado", "drop-link=0", "flood=-3", "flood=20000", "slow-link=fast", "clock-skew=0"} {
		if _, err := ParseChaos(bad); err == nil {
			t.Errorf("%q: no error", bad)
		}
	}
}

// capture replaces the link with a recorder.
func capture(t *testing.T, ch Chaos) (*Sim, *[][]byte) {
	t.Helper()
	s := testSim(t)
	s.o.Chaos = ch
	var got [][]byte
	s.pub = func(_ msg.Type, b []byte) { got = append(got, b) }
	return s, &got
}

func send(s *Sim, ty msg.Type) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sendLocked(uplink(ty, map[string]any{"pins": []any{}}))
}

func TestDuplicateSendsTwice(t *testing.T) {
	s, got := capture(t, Chaos{Duplicate: true})
	send(s, msg.TypeState)
	if len(*got) != 2 || !bytes.Equal((*got)[0], (*got)[1]) {
		t.Fatalf("sent %d messages, want the same one twice", len(*got))
	}
}

func TestReplayResendsAnEarlierUplink(t *testing.T) {
	s, got := capture(t, Chaos{Replay: true})
	send(s, msg.TypeHello) // never replayed
	for range 10 {
		send(s, msg.TypeState)
	}
	if len(*got) != 12 {
		t.Fatalf("sent %d messages, want 11 and one replay", len(*got))
	}
	replay := (*got)[11]
	if bytes.Equal(replay, (*got)[0]) {
		t.Fatal("replayed the hello")
	}
	for _, b := range (*got)[1:11] {
		if bytes.Equal(b, replay) {
			return
		}
	}
	t.Fatal("the replay is not byte for byte an earlier uplink")
}

func TestClockSkew(t *testing.T) {
	s, got := capture(t, Chaos{ClockSkew: time.Hour})
	send(s, msg.TypeState)
	e, err := s.codec.Decode((*got)[0])
	if err != nil {
		t.Fatal(err)
	}
	if d := time.Unix(e.TS, 0).Sub(time.Now()); d < 59*time.Minute || d > 61*time.Minute {
		t.Fatalf("ts is %v from now, want about +1h", d)
	}
}

func TestSlowLink(t *testing.T) {
	s, _ := capture(t, Chaos{SlowLink: 100 * time.Millisecond})
	t0 := time.Now()
	send(s, msg.TypeState)
	if d := time.Since(t0); d < 100*time.Millisecond {
		t.Fatalf("sent after %v, want at least 100ms", d)
	}
}
