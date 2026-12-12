package httppoll

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/machiot/machiot/server/internal/devices"
	"github.com/machiot/machiot/server/internal/httpserver"
	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/transport"
)

const testSecret = "s3cret"

var authCalls atomic.Int32

func fakeAuth(_ context.Context, id, secret string) (devices.Device, error) {
	authCalls.Add(1)
	switch {
	case id == "down":
		return devices.Device{}, errors.New("database is down")
	case id == "dev-1" && secret == testSecret:
		return devices.Device{ID: "dev-1", OrgID: "org-1", Status: "active"}, nil
	}
	return devices.Device{}, devices.ErrUnauthorized
}

type fakeGW struct {
	sessions chan transport.Session
	got      chan msg.Envelope
	gone     chan string
	offline  chan string

	mu     sync.Mutex
	refuse error
	cur    map[string]transport.Session
}

func newFakeGW() *fakeGW {
	return &fakeGW{sessions: make(chan transport.Session, 8), got: make(chan msg.Envelope, 32), gone: make(chan string, 8),
		offline: make(chan string, 8), cur: map[string]transport.Session{}}
}
func (g *fakeGW) setRefuse(err error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.refuse = err
}
func (g *fakeGW) Connect(_ context.Context, s transport.Session) error {
	g.mu.Lock()
	g.cur[s.Device().ID] = s
	g.mu.Unlock()
	g.sessions <- s
	return nil
}
func (g *fakeGW) Receive(ctx context.Context, s transport.Session, e msg.Envelope) error {
	g.got <- e
	if e.T == msg.TypeHello {
		return s.Send(ctx, envelope(e.T, 1))
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.refuse
}

func (g *fakeGW) Disconnect(s transport.Session, reason string) {
	g.mu.Lock()
	id := s.Device().ID
	if g.cur[id] == s {
		delete(g.cur, id)
		g.offline <- id
	}
	g.mu.Unlock()
	g.gone <- reason
}

func start(t *testing.T, o Options) (*Server, *httptest.Server, *fakeGW) {
	t.Helper()
	gw := newFakeGW()
	o.Auth, o.Gateway = fakeAuth, gw
	o.Codec, o.MaxBytes = msg.JSONCodec{MaxBytes: 4096}, 4096
	if o.MaxBatch == 0 {
		o.MaxBatch = 16
	}
	if o.MaxWait == 0 {
		o.MaxWait = 60 * time.Second
	}
	if o.OfflineAfter == 0 {
		o.OfflineAfter = time.Minute
	}
	s := New(o)
	t.Cleanup(s.Close)
	mux := http.NewServeMux()
	for _, rt := range s.Routes() {
		mux.Handle(rt.Method+" "+rt.Pattern, rt.Handler)
	}
	srv := httptest.NewServer(httpserver.WithClientIP(mux))
	t.Cleanup(srv.Close)
	return s, srv, gw
}

func envelope(ty msg.Type, seq uint64) msg.Envelope {
	e, _ := msg.WithBody(msg.Envelope{V: msg.Version, ID: fmt.Sprintf("01JC%022d", seq), T: ty, TS: time.Now().Unix(), Seq: seq}, map[string]any{})
	return e
}

func body(t *testing.T, es ...msg.Envelope) string {
	t.Helper()
	parts := make([]json.RawMessage, len(es))
	for i, e := range es {
		b, err := msg.JSONCodec{MaxBytes: 4096}.Encode(e)
		if err != nil {
			t.Fatal(err)
		}
		parts[i] = b
	}
	b, _ := json.Marshal(parts)
	return string(b)
}

func do(t *testing.T, srv *httptest.Server, method, path, payload string, auth ...string) (int, []msg.Envelope, string) {
	t.Helper()
	req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(payload))
	req.Header.Set("Authorization", "Device dev-1:"+testSecret)
	if len(auth) > 0 {
		req.Header.Set("Authorization", auth[0])
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusOK {
		return res.StatusCode, nil, string(b)
	}
	var raw []json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		t.Fatalf("reply %s: %v", b, err)
	}
	out := make([]msg.Envelope, len(raw))
	for i, r := range raw {
		if out[i], err = (msg.JSONCodec{MaxBytes: 4096}).Decode(r); err != nil {
			t.Fatalf("downlink %s: %v", r, err)
		}
	}
	return res.StatusCode, out, string(b)
}

func post(t *testing.T, srv *httptest.Server, es ...msg.Envelope) (int, []msg.Envelope, string) {
	t.Helper()
	return do(t, srv, "POST", "/v1/device/messages", body(t, es...))
}

func take[T any](t *testing.T, ch chan T, what string) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(5 * time.Second):
		t.Fatalf("no %s within 5 s", what)
		var zero T
		return zero
	}
}

func TestAuthentication(t *testing.T) {
	_, srv, _ := start(t, Options{Fails: httpserver.NewLimiter(1, 2)})
	hello := body(t, envelope(msg.TypeHello, 1))
	for _, tc := range []struct {
		auth string
		want int
	}{
		{"Device down:x", 503},
		{"Bearer dev-1:" + testSecret, 401},
		{"Device dev-1:nope", 401},
		{"Device dev-1:" + testSecret, 429},
	} {
		if st, _, b := do(t, srv, "POST", "/v1/device/messages", hello, tc.auth); st != tc.want {
			t.Errorf("%q: %d %s, want %d", tc.auth, st, b, tc.want)
		}
	}
}

func TestHelloOpensSession(t *testing.T) {
	_, srv, gw := start(t, Options{})
	st, down, b := post(t, srv, envelope(msg.TypeHello, 1), envelope(msg.TypeState, 2))
	if st != 200 || len(down) != 1 || down[0].T != msg.TypeHello {
		t.Fatalf("POST hello: %d %s, want the hello reply", st, b)
	}
	s := take(t, gw.sessions, "Connect")
	if s.Device().ID != "dev-1" || s.Device().OrgID != "org-1" {
		t.Fatalf("session device = %+v", s.Device())
	}
	if take(t, gw.got, "hello").T != msg.TypeHello || take(t, gw.got, "state").T != msg.TypeState {
		t.Fatal("envelopes out of order")
	}
	if st, down, b := post(t, srv); st != 200 || len(down) != 0 || b != "[]\n" {
		t.Fatalf("empty POST: %d %q", st, b)
	}
}

func TestNoSessionNeedsHello(t *testing.T) {
	_, srv, _ := start(t, Options{})
	for _, payload := range []string{body(t, envelope(msg.TypeState, 1)), "[]", `[{"not":"an envelope"}]`} {
		if st, _, b := do(t, srv, "POST", "/v1/device/messages", payload); st != 409 || !strings.Contains(b, "hello_required") {
			t.Errorf("%s: %d %s, want 409 hello_required", payload, st, b)
		}
	}
}

func TestBatchLimits(t *testing.T) {
	_, srv, gw := start(t, Options{MaxBatch: 2})
	post(t, srv, envelope(msg.TypeHello, 1))
	take(t, gw.got, "hello")
	for payload, want := range map[string]string{
		body(t, envelope(msg.TypeState, 2), envelope(msg.TypeState, 3), envelope(msg.TypeState, 4)): "too_many_envelopes",
		`{"t":"state"}`:                       "invalid_request",
		"[" + strings.Repeat(" ", 9000) + "]": "body_too_large",
	} {
		if st, _, b := do(t, srv, "POST", "/v1/device/messages", payload); st == 200 || !strings.Contains(b, want) {
			t.Errorf("%.40q: %d %s, want %s", payload, st, b, want)
		}
	}
	good := body(t, envelope(msg.TypeState, 5))
	if st, _, b := do(t, srv, "POST", "/v1/device/messages", `[{"v":1},`+good[1:]); st != 200 {
		t.Fatalf("%d %s", st, b)
	}
	if e := take(t, gw.got, "state"); e.Seq != 5 {
		t.Fatalf("got %+v", e)
	}
}

func TestNewHelloReplacesSession(t *testing.T) {
	_, srv, gw := start(t, Options{})
	post(t, srv, envelope(msg.TypeHello, 1))
	first := take(t, gw.sessions, "first Connect")
	post(t, srv, envelope(msg.TypeHello, 1))
	if take(t, gw.sessions, "second Connect") == first {
		t.Fatal("the second hello reused the session")
	}
	if r := take(t, gw.gone, "Disconnect"); r != "replaced by a new hello" {
		t.Fatalf("reason = %q", r)
	}
	if err := first.Send(context.Background(), envelope(msg.TypeCmd, 9)); !errors.Is(err, transport.ErrClosed) {
		t.Fatalf("Send on the replaced session = %v, want ErrClosed", err)
	}
}

func TestRehelloDoesNotMarkOffline(t *testing.T) {
	_, srv, gw := start(t, Options{})
	post(t, srv, envelope(msg.TypeHello, 1))
	take(t, gw.sessions, "first Connect")
	post(t, srv, envelope(msg.TypeHello, 1))
	take(t, gw.sessions, "second Connect")
	if r := take(t, gw.gone, "Disconnect"); r != "replaced by a new hello" {
		t.Fatalf("reason = %q", r)
	}
	select {
	case id := <-gw.offline:
		t.Fatalf("device %s marked offline by its own re-hello", id)
	default:
	}
}

func TestLiveSessionSkipsTheLookup(t *testing.T) {
	_, srv, _ := start(t, Options{})
	post(t, srv, envelope(msg.TypeHello, 1))
	before := authCalls.Load()
	for range 3 {
		post(t, srv, envelope(msg.TypeState, 2))
	}
	if n := authCalls.Load() - before; n != 0 {
		t.Fatalf("Authenticate called %d times during the session, want 0", n)
	}
	if st, _, _ := do(t, srv, "POST", "/v1/device/messages", "[]", "Device dev-1:nope"); st != 401 {
		t.Fatalf("wrong secret during a session: %d, want 401", st)
	}
}

func TestReceiveErrorEndsSession(t *testing.T) {
	_, srv, gw := start(t, Options{})
	gw.setRefuse(errors.New("unsupported version"))
	st, _, b := post(t, srv, envelope(msg.TypeHello, 1), envelope(msg.TypeState, 2), envelope(msg.TypeState, 3))
	if st != 409 || !strings.Contains(b, `"code":"session_closed"`) || !strings.Contains(b, `"message":"refused"`) {
		t.Fatalf("%d %s: want 409 session_closed with message refused", st, b)
	}
	if r := take(t, gw.gone, "Disconnect"); !strings.HasPrefix(r, "refused: ") {
		t.Fatalf("reason = %q", r)
	}
	take(t, gw.got, "hello")
	take(t, gw.got, "state 2")
	select {
	case e := <-gw.got:
		t.Fatalf("handled %+v after the session ended", e)
	default:
	}
	if st, _, _ := post(t, srv, envelope(msg.TypeState, 4)); st != 409 {
		t.Fatalf("after the error: %d, want 409", st)
	}
}

func poll(t *testing.T, srv *httptest.Server, wait string) chan []any {
	t.Helper()
	ch := make(chan []any, 1)
	go func() {
		st, down, b := do(t, srv, "GET", "/v1/device/commands?wait="+wait, "")
		ch <- []any{st, down, b}
	}()
	return ch
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("%s never happened", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func busyOf(s *Server, id string) int {
	ss := s.current(id)
	if ss == nil {
		return -1
	}
	ss.mu.Lock()
	defer ss.mu.Unlock()
	return ss.busy
}

func TestLongPollReturnsWhenSent(t *testing.T) {
	_, srv, gw := start(t, Options{})
	post(t, srv, envelope(msg.TypeHello, 1))
	s := take(t, gw.sessions, "Connect")
	ch := poll(t, srv, "30")
	time.Sleep(50 * time.Millisecond)
	cmd := envelope(msg.TypeCmd, 7)
	cmd.Exp = time.Now().Add(time.Hour).Unix()
	if err := s.Send(context.Background(), cmd); err != nil {
		t.Fatal(err)
	}
	r := take(t, ch, "poll reply")
	if down := r[1].([]msg.Envelope); r[0] != 200 || len(down) != 1 || down[0].Seq != 7 {
		t.Fatalf("poll = %v", r)
	}
}

func TestMaxLeavesTheRestQueued(t *testing.T) {
	_, srv, gw := start(t, Options{})
	post(t, srv, envelope(msg.TypeHello, 1))
	s := take(t, gw.sessions, "Connect")
	for seq := uint64(11); seq <= 13; seq++ {
		cmd := envelope(msg.TypeCmd, seq)
		cmd.Exp = time.Now().Add(time.Hour).Unix()
		if err := s.Send(context.Background(), cmd); err != nil {
			t.Fatal(err)
		}
	}
	seqs := func(es []msg.Envelope) []uint64 {
		out := []uint64{}
		for _, e := range es {
			out = append(out, e.Seq)
		}
		return out
	}
	if st, down, b := do(t, srv, "GET", "/v1/device/commands?wait=0&max=1", ""); st != 200 || fmt.Sprint(seqs(down)) != "[11]" {
		t.Fatalf("GET max=1 = %d %s", st, b)
	}
	if st, down, b := do(t, srv, "POST", "/v1/device/messages?max=1", body(t, envelope(msg.TypeState, 2))); st != 200 || fmt.Sprint(seqs(down)) != "[12]" {
		t.Fatalf("POST max=1 = %d %s", st, b)
	}
	if st, down, b := do(t, srv, "GET", "/v1/device/commands?wait=0&max=2", ""); st != 200 || fmt.Sprint(seqs(down)) != "[13]" {
		t.Fatalf("GET max=2 = %d %s", st, b)
	}
	for _, m := range []string{"0", "-1", "x", "65"} {
		if st, _, b := do(t, srv, "GET", "/v1/device/commands?wait=0&max="+m, ""); st != 400 || !strings.Contains(b, "invalid_max") {
			t.Errorf("GET max=%s: %d %s", m, st, b)
		}
		if st, _, b := do(t, srv, "POST", "/v1/device/messages?max="+m, body(t, envelope(msg.TypeState, 3))); st != 400 || !strings.Contains(b, "invalid_max") {
			t.Errorf("POST max=%s: %d %s", m, st, b)
		}
	}
}

func TestLongPollTimesOut(t *testing.T) {
	_, srv, _ := start(t, Options{})
	post(t, srv, envelope(msg.TypeHello, 1))
	t0 := time.Now()
	st, down, b := do(t, srv, "GET", "/v1/device/commands?wait=1", "")
	if st != 200 || len(down) != 0 || b != "[]\n" || time.Since(t0) < time.Second {
		t.Fatalf("poll = %d %q after %v, want [] after 1 s", st, b, time.Since(t0))
	}
}

func TestPollRules(t *testing.T) {
	_, srv, _ := start(t, Options{MaxWait: 10 * time.Second})
	if st, _, b := do(t, srv, "GET", "/v1/device/commands?wait=0", ""); st != 409 || !strings.Contains(b, "hello_required") {
		t.Fatalf("no session: %d %s", st, b)
	}
	post(t, srv, envelope(msg.TypeHello, 1))
	for _, w := range []string{"11", "-1", "x", "1.5"} {
		if st, _, b := do(t, srv, "GET", "/v1/device/commands?wait="+w, ""); st != 400 || !strings.Contains(b, "invalid_wait") {
			t.Errorf("wait=%s: %d %s", w, st, b)
		}
	}
	if st, _, _ := do(t, srv, "GET", "/v1/device/commands?wait=0", ""); st != 200 {
		t.Fatalf("wait=0: %d", st)
	}
}

func TestPollRateLimit(t *testing.T) {
	s, srv, gw := start(t, Options{})
	post(t, srv, envelope(msg.TypeHello, 1))
	take(t, gw.sessions, "Connect")
	ch1, ch2 := poll(t, srv, "30"), poll(t, srv, "30")
	waitFor(t, "two polls waiting", func() bool { return busyOf(s, "dev-1") == 2 })
	if st, _, b := do(t, srv, "GET", "/v1/device/commands?wait=0", ""); st != 429 || !strings.Contains(b, "rate_limited") {
		t.Fatalf("third poll: %d %s, want 429 rate_limited", st, b)
	}
	s.Close()
	take(t, ch1, "poll 1")
	take(t, ch2, "poll 2")
}

func TestIdleSessionTimesOut(t *testing.T) {
	_, srv, gw := start(t, Options{OfflineAfter: 200 * time.Millisecond})
	post(t, srv, envelope(msg.TypeHello, 1))
	if r := take(t, gw.gone, "Disconnect"); r != "timed out" {
		t.Fatalf("reason = %q", r)
	}
	if st, _, _ := post(t, srv, envelope(msg.TypeState, 2)); st != 409 {
		t.Fatalf("after the timeout: %d, want 409", st)
	}
}

func TestWaitingPollKeepsSessionAlive(t *testing.T) {
	_, srv, gw := start(t, Options{OfflineAfter: 300 * time.Millisecond})
	post(t, srv, envelope(msg.TypeHello, 1))
	if st, _, _ := do(t, srv, "GET", "/v1/device/commands?wait=1", ""); st != 200 {
		t.Fatalf("poll: %d", st)
	}
	select {
	case r := <-gw.gone:
		t.Fatalf("disconnected (%s) during a long-poll", r)
	default:
	}
}

func TestRevokedSessionEndsPoll(t *testing.T) {
	ps, srv, gw := start(t, Options{})
	post(t, srv, envelope(msg.TypeHello, 1))
	s := take(t, gw.sessions, "Connect")
	ch := poll(t, srv, "30")
	waitFor(t, "poll waiting", func() bool { return busyOf(ps, "dev-1") == 1 })
	s.Close("revoked")
	if r := take(t, ch, "poll reply"); r[0] != 409 || !strings.Contains(r[2].(string), "revoked") {
		t.Fatalf("poll = %v, want 409 session_closed revoked", r)
	}
	if r := take(t, gw.gone, "Disconnect"); r != "revoked" {
		t.Fatalf("reason = %q", r)
	}
}

func TestCloseEndsEverySession(t *testing.T) {
	s, srv, gw := start(t, Options{})
	post(t, srv, envelope(msg.TypeHello, 1))
	ch := poll(t, srv, "30")
	waitFor(t, "poll waiting", func() bool { return busyOf(s, "dev-1") == 1 })
	s.Close()
	if len(gw.gone) != 1 {
		t.Fatalf("%d Disconnects when Close returned, want 1", len(gw.gone))
	}
	if r := take(t, ch, "poll reply"); r[0] != 503 {
		t.Fatalf("waiting poll = %v, want 503", r)
	}
	if st, _, _ := post(t, srv, envelope(msg.TypeHello, 1)); st != 503 {
		t.Fatalf("POST after Close: %d, want 503", st)
	}
	s.Close()
}
