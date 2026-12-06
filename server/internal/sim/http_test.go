package sim

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/machiot/machiot/profiles"
	"github.com/machiot/machiot/server/internal/msg"
)

// startFake starts a sim on a fake HTTP polling server. Hello POSTs are
// counted in hellos (caller-owned, so handlers may read it before startFake
// returns) and answered; other POSTs go to post, GETs /commands go to get.
func startFake(t *testing.T, hellos *atomic.Int32, post, get http.HandlerFunc) *Sim {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			get(w, r)
			return
		}
		var batch []msg.Envelope
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &batch)
		if len(batch) > 0 && batch[0].T == msg.TypeHello {
			hellos.Add(1)
			_, _ = w.Write([]byte("[]"))
			return
		}
		post(w, r)
	}))
	t.Cleanup(srv.Close)
	p, err := profiles.Load("esp32-devkit")
	if err != nil {
		t.Fatal(err)
	}
	s, err := Start(Options{URL: srv.URL, DeviceID: "d1", Secret: "s", Profile: p, FW: "1.0.0",
		Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

func answer(w http.ResponseWriter, code int, body string) {
	w.WriteHeader(code)
	_, _ = w.Write([]byte(body))
}

// pauseThenEmpty answers an empty poll after a short pause, so the poller
// keeps running without spinning.
func pauseThenEmpty(w http.ResponseWriter, r *http.Request) {
	select {
	case <-r.Context().Done():
	case <-time.After(20 * time.Millisecond):
		_, _ = w.Write([]byte("[]"))
	}
}

// A hello that replaces the session while a poll is open is not a reason for
// another hello: the sender already started the new session.
func TestPollDoesNotRehelloAfterOwnHello(t *testing.T) {
	var sent, polling, pollAnswered atomic.Bool
	var hellos atomic.Int32
	s := startFake(t, &hellos,
		func(w http.ResponseWriter, _ *http.Request) { // the first uplink gets 409: start a new session
			if sent.CompareAndSwap(false, true) {
				// Only once a poll is open, so the new hello lands while it waits.
				for deadline := time.Now().Add(5 * time.Second); !polling.Load() && time.Now().Before(deadline); {
					time.Sleep(time.Millisecond)
				}
				answer(w, http.StatusConflict, `{"code":"hello_required","message":"start the session with a hello","details":{}}`)
				return
			}
			_, _ = w.Write([]byte("[]"))
		},
		func(w http.ResponseWriter, r *http.Request) { // the first poll: wait for the new hello, then 409
			polling.Store(true)
			deadline := time.Now().Add(5 * time.Second)
			for hellos.Load() < 2 && time.Now().Before(deadline) {
				time.Sleep(5 * time.Millisecond)
			}
			if sent.Load() && hellos.Load() == 2 && !pollAnswered.Swap(true) {
				answer(w, http.StatusConflict, `{"code":"session_closed","message":"replaced by a new hello","details":{}}`)
				return
			}
			pauseThenEmpty(w, r)
		})
	s.mu.Lock()
	s.sendLocked(uplink(msg.TypeTelem, msg.Telem{}))
	s.mu.Unlock()
	time.Sleep(500 * time.Millisecond)
	if n := hellos.Load(); n != 2 {
		t.Fatalf("hello POSTs = %d, want 2 (the first, and the one the 409 POST caused)", n)
	}
}

// A 409 session_closed with no hello since the poll began means the server
// closed the session: send one hello.
func TestPollRehellosOnceOnUnexplained409(t *testing.T) {
	var polled atomic.Bool
	var hellos atomic.Int32
	startFake(t, &hellos,
		func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("[]")) },
		func(w http.ResponseWriter, r *http.Request) {
			if polled.CompareAndSwap(false, true) {
				answer(w, http.StatusConflict, `{"code":"session_closed","message":"timed out","details":{}}`)
				return
			}
			pauseThenEmpty(w, r)
		})
	deadline := time.Now().Add(3 * time.Second)
	for hellos.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(1500 * time.Millisecond)
	if n := hellos.Load(); n != 2 {
		t.Fatalf("hello POSTs = %d, want exactly 2", n)
	}
}

// A server whose max_wait is below 30 s rejects wait=30; the poller halves
// the wait until the server accepts it, and keeps the reduced value.
func TestPollHalvesWaitOnInvalidWait(t *testing.T) {
	gets := make(chan string, 16)
	startFake(t, new(atomic.Int32),
		func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("[]")) },
		func(w http.ResponseWriter, r *http.Request) {
			wait := r.URL.Query().Get("wait")
			select {
			case gets <- wait:
			default:
			}
			if wait != "7" {
				answer(w, http.StatusBadRequest, `{"code":"invalid_wait","message":"wait must be whole seconds from 0 to 10","details":{}}`)
				return
			}
			pauseThenEmpty(w, r)
		})
	for _, want := range []string{"30", "15", "7"} {
		select {
		case got := <-gets:
			if got != want {
				t.Fatalf("poll wait = %s, want %s", got, want)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("no poll with wait=%s", want)
		}
	}
	select {
	case got := <-gets:
		if got != "7" {
			t.Fatalf("after accepted wait=7 the poll used wait=%s, want the reduced 7", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no second poll after the accepted wait")
	}
}
