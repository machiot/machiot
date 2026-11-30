package ws

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/machiot/machiot/server/internal/devices"
	"github.com/machiot/machiot/server/internal/httpserver"
	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/transport"
)

const testSecret = "s3cret"

func fakeAuth(_ context.Context, id, secret string) (devices.Device, error) {
	switch {
	case id == "down":
		return devices.Device{}, errors.New("database is down")
	case id == "dev-1" && secret == testSecret:
		return devices.Device{ID: "dev-1", OrgID: "org-1", Status: "active"}, nil
	}
	return devices.Device{}, devices.ErrUnauthorized
}

// fakeGW records what the adapter hands the gateway. refuse is set before the
// server starts and never changes after.
type fakeGW struct {
	sessions chan transport.Session
	got      chan msg.Envelope
	gone     chan string
	refuse   error // returned by Receive
}

func newFakeGW(refuse error) *fakeGW {
	return &fakeGW{sessions: make(chan transport.Session, 8), got: make(chan msg.Envelope, 8), gone: make(chan string, 8), refuse: refuse}
}
func (g *fakeGW) Connect(_ context.Context, s transport.Session) error { g.sessions <- s; return nil }
func (g *fakeGW) Receive(_ context.Context, _ transport.Session, e msg.Envelope) error {
	g.got <- e
	return g.refuse
}
func (g *fakeGW) Disconnect(_ transport.Session, reason string) { g.gone <- reason }

func start(t *testing.T, o Options, refuse error) (*Server, *httptest.Server, *fakeGW) {
	t.Helper()
	gw := newFakeGW(refuse)
	o.Auth, o.Gateway = fakeAuth, gw
	if o.Codec == nil {
		o.Codec, o.MaxBytes = msg.JSONCodec{MaxBytes: 4096}, 4096
	}
	s := New(o)
	srv := httptest.NewServer(httpserver.WithClientIP(s))
	t.Cleanup(srv.Close)
	return s, srv, gw
}

func dial(t *testing.T, srv *httptest.Server, auth string) (*websocket.Conn, *http.Response, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	h := http.Header{}
	if auth != "" {
		h.Set("Authorization", auth)
	}
	return websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http"), &websocket.DialOptions{HTTPHeader: h})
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

func envelope(t *testing.T, ty msg.Type) []byte {
	t.Helper()
	e, err := msg.WithBody(msg.Envelope{V: msg.Version, ID: "01JC0000000000000000000000", T: ty, TS: time.Now().Unix(), Seq: 1}, msg.State{})
	if err != nil {
		t.Fatal(err)
	}
	b, err := msg.JSONCodec{MaxBytes: 4096}.Encode(e)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestAuthentication(t *testing.T) {
	_, srv, _ := start(t, Options{}, nil)
	for name, tc := range map[string]struct {
		auth string
		want int
	}{
		"no header":     {"", http.StatusUnauthorized},
		"wrong scheme":  {"Bearer dev-1:" + testSecret, http.StatusUnauthorized},
		"no colon":      {"Device dev-1", http.StatusUnauthorized},
		"wrong secret":  {"Device dev-1:nope", http.StatusUnauthorized},
		"database down": {"Device down:x", http.StatusServiceUnavailable},
	} {
		c, res, err := dial(t, srv, tc.auth)
		if err == nil {
			c.CloseNow()
			t.Errorf("%s: upgraded", name)
			continue
		}
		if res == nil || res.StatusCode != tc.want {
			t.Errorf("%s: %v, want %d", name, res, tc.want)
		}
	}
}

func TestFailedAttemptsAreLimited(t *testing.T) {
	_, srv, _ := start(t, Options{Fails: httpserver.NewLimiter(1, 2)}, nil)
	for i, want := range []int{401, 401, 429} {
		if _, res, _ := dial(t, srv, "Device dev-1:nope"); res == nil || res.StatusCode != want {
			t.Fatalf("attempt %d: %v, want %d", i+1, res, want)
		}
	}
	// Right credentials from the same IP are refused too while it is limited.
	if _, res, _ := dial(t, srv, "Device dev-1:"+testSecret); res == nil || res.StatusCode != 429 {
		t.Fatalf("good credentials while limited: %v, want 429", res)
	}
}

func TestEnvelopesBothWays(t *testing.T) {
	_, srv, gw := start(t, Options{}, nil)
	c, _, err := dial(t, srv, "Device dev-1:"+testSecret)
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	s := take(t, gw.sessions, "Connect")
	if s.Device().ID != "dev-1" || s.Device().OrgID != "org-1" {
		t.Fatalf("session device = %+v", s.Device())
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.Write(ctx, websocket.MessageText, []byte("not json")); err != nil {
		t.Fatal(err)
	}
	if err := c.Write(ctx, websocket.MessageText, envelope(t, msg.TypeState)); err != nil {
		t.Fatal(err)
	}
	if e := take(t, gw.got, "Receive"); e.T != msg.TypeState { // the bad message was dropped
		t.Fatalf("received %+v", e)
	}

	down, _ := msg.WithBody(msg.Envelope{V: msg.Version, ID: "01JC0000000000000000000001", T: msg.TypeCmd, TS: 1, Exp: 31, Seq: 1},
		map[string]any{"n": "ping"})
	if err := s.Send(ctx, down); err != nil {
		t.Fatal(err)
	}
	typ, b, err := c.Read(ctx)
	if err != nil || typ != websocket.MessageText {
		t.Fatalf("read downlink: %v %v", typ, err)
	}
	var got map[string]any
	if err := json.Unmarshal(b, &got); err != nil || got["t"] != "cmd" {
		t.Fatalf("downlink = %s", b)
	}

	c.Close(websocket.StatusNormalClosure, "")
	take(t, gw.gone, "Disconnect")
	if err := s.Send(ctx, down); !errors.Is(err, transport.ErrClosed) {
		t.Fatalf("Send after close = %v, want ErrClosed", err)
	}
}

func TestConnectionClosedBy(t *testing.T) {
	valid := envelope(t, msg.TypeState)
	for name, tc := range map[string]struct {
		refuse error
		send   func(context.Context, *websocket.Conn) error
		want   websocket.StatusCode
	}{
		"binary message": {nil, func(ctx context.Context, c *websocket.Conn) error {
			return c.Write(ctx, websocket.MessageBinary, []byte{1})
		}, websocket.StatusUnsupportedData},
		"oversized message": {nil, func(ctx context.Context, c *websocket.Conn) error {
			return c.Write(ctx, websocket.MessageText, []byte(strings.Repeat("x", 5000)))
		}, websocket.StatusMessageTooBig},
		"gateway refusal": {errors.New("no hello"), func(ctx context.Context, c *websocket.Conn) error {
			return c.Write(ctx, websocket.MessageText, valid)
		}, websocket.StatusPolicyViolation},
	} {
		t.Run(name, func(t *testing.T) {
			_, srv, gw := start(t, Options{}, tc.refuse)
			c, _, err := dial(t, srv, "Device dev-1:"+testSecret)
			if err != nil {
				t.Fatal(err)
			}
			defer c.CloseNow()
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := tc.send(ctx, c); err != nil {
				t.Fatal(err)
			}
			_, _, err = c.Read(ctx)
			if got := websocket.CloseStatus(err); got != tc.want {
				t.Fatalf("closed with %v (%v), want %v", got, err, tc.want)
			}
			take(t, gw.gone, "Disconnect")
		})
	}
}

func TestCloseFromTheServer(t *testing.T) {
	_, srv, gw := start(t, Options{}, nil)
	c, _, err := dial(t, srv, "Device dev-1:"+testSecret)
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	sess := take(t, gw.sessions, "Connect")
	if err := sess.Close("revoked"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, _, err := c.Read(ctx); websocket.CloseStatus(err) != websocket.StatusPolicyViolation {
		t.Fatalf("device saw %v, want 1008", err)
	}
	if reason := take(t, gw.gone, "Disconnect"); reason != "revoked" {
		t.Fatalf("Disconnect reason = %q, want revoked", reason)
	}
}

func TestNewConnectionClosesThePrevious(t *testing.T) {
	_, srv, gw := start(t, Options{}, nil)
	old, _, err := dial(t, srv, "Device dev-1:"+testSecret)
	if err != nil {
		t.Fatal(err)
	}
	defer old.CloseNow()
	take(t, gw.sessions, "first Connect")
	next, _, err := dial(t, srv, "Device dev-1:"+testSecret)
	if err != nil {
		t.Fatal(err)
	}
	defer next.CloseNow()
	take(t, gw.sessions, "second Connect")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, _, err := old.Read(ctx); websocket.CloseStatus(err) != websocket.StatusPolicyViolation {
		t.Fatalf("old connection ended with %v, want 1008", err)
	}
	if reason := take(t, gw.gone, "Disconnect"); reason != "replaced by a new connection" {
		t.Fatalf("Disconnect reason = %q", reason)
	}
}

func TestMissedPongsCloseTheConnection(t *testing.T) {
	_, srv, gw := start(t, Options{Ping: 50 * time.Millisecond}, nil)
	c, _, err := dial(t, srv, "Device dev-1:"+testSecret)
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	take(t, gw.sessions, "Connect")
	// The client never reads, so it never answers a ping (coder/websocket
	// answers pings only while a Read is in progress).
	if reason := take(t, gw.gone, "Disconnect"); reason != "no pong" {
		t.Fatalf("reason = %q, want no pong", reason)
	}
}

func TestPongsKeepTheConnection(t *testing.T) {
	_, srv, gw := start(t, Options{Ping: 50 * time.Millisecond}, nil)
	c, _, err := dial(t, srv, "Device dev-1:"+testSecret)
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	ctx := c.CloseRead(context.Background()) // reads, so pings are answered
	take(t, gw.sessions, "Connect")
	select {
	case r := <-gw.gone:
		t.Fatalf("disconnected (%s) although pongs were sent", r)
	case <-ctx.Done():
		t.Fatal("server closed the connection")
	case <-time.After(400 * time.Millisecond): // eight intervals
	}
}

func TestCloseEndsEveryConnection(t *testing.T) {
	s, srv, gw := start(t, Options{}, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conns := make([]*websocket.Conn, 3)
	for i := range conns {
		c, _, err := dial(t, srv, "Device dev-1:"+testSecret)
		if err != nil {
			t.Fatal(err)
		}
		defer c.CloseNow()
		conns[i] = c
		take(t, gw.sessions, "Connect")
	}
	// Reading answers the server's close frame, so Close does not wait for
	// its handshake timeout. Each new connection replaced the one before it,
	// so only the last one is still live when Close runs.
	type result struct {
		i   int
		err error
	}
	ends := make(chan result, len(conns))
	for i, c := range conns {
		go func(i int, c *websocket.Conn) {
			_, _, err := c.Read(ctx)
			ends <- result{i, err}
		}(i, c)
	}
	s.Close()
	if n := len(gw.gone); n != 3 { // Close waited for every Disconnect
		t.Fatalf("%d Disconnects when Close returned, want 3", n)
	}
	for range conns {
		r := <-ends
		want := websocket.StatusPolicyViolation // replaced by the next connection
		if r.i == len(conns)-1 {
			want = websocket.StatusGoingAway
		}
		if got := websocket.CloseStatus(r.err); got != want {
			t.Errorf("connection %d ended with %v, want %v", r.i, r.err, want)
		}
	}
	if _, res, _ := dial(t, srv, "Device dev-1:"+testSecret); res == nil || res.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("upgrade after Close: %v, want 503", res)
	}
	s.Close() // idempotent
}
