package mqtt

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	paho "github.com/eclipse/paho.mqtt.golang"

	"github.com/machiot/machiot/server/internal/config"
	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/transport"
)

func TestAuthentication(t *testing.T) {
	b := start(t, testConfig(), nil)
	url := "tcp://" + b.PlainAddr()
	mustDial(t, url, devA, secretA)
	for _, tc := range []struct {
		name, id, secret string
		opt              func(*paho.ClientOptions)
	}{
		{"wrong secret", devA, "nope", nil},
		{"unknown device", "dev-x", secretA, nil},
		{"client ID is not the device ID", devA, secretA, func(o *paho.ClientOptions) { o.SetClientID(devB) }},
		{"no keep-alive", devA, secretA, func(o *paho.ClientOptions) { o.SetKeepAlive(0) }},
		{"keep-alive above the limit", devA, secretA, func(o *paho.ClientOptions) { o.SetKeepAlive(121 * time.Second) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var opts []func(*paho.ClientOptions)
			if tc.opt != nil {
				opts = append(opts, tc.opt)
			}
			if _, err := dial(t, url, tc.id, tc.secret, opts...); err == nil {
				t.Fatal("connected, want refused")
			}
		})
	}
}

func TestSubscribeScope(t *testing.T) {
	b := start(t, testConfig(), nil)
	c := mustDial(t, "tcp://"+b.PlainAddr(), devA, secretA)
	for topic, want := range map[string]bool{
		"d/dev-a/down":     true,
		"d/dev-b/down":     false,
		"d/dev-a/#":        false,
		"d/+/down":         false,
		"d/dev-a/up/state": false,
		"#":                false,
	} {
		tok := c.Subscribe(topic, 1, nil)
		if !tok.WaitTimeout(5*time.Second) || tok.Error() != nil {
			t.Fatalf("subscribe %q: %v", topic, tok.Error())
		}
		code := tok.(*paho.SubscribeToken).Result()[topic]
		if got := code < 0x80; got != want {
			t.Errorf("subscribe %q: granted = %v (code %#x), want %v", topic, got, code, want)
		}
	}
}

func TestTLSListener(t *testing.T) {
	certFile, keyFile, pool := testCert(t)
	cfg := testConfig()
	cfg.Server = config.Server{TLS: config.TLS{CertFile: certFile, KeyFile: keyFile}}
	cfg.Transport.MQTT.PlainAddr = ""
	b := start(t, cfg, nil)
	if b.PlainAddr() != "" {
		t.Fatalf("PlainAddr = %q, want no plaintext listener", b.PlainAddr())
	}
	mustDial(t, "ssl://"+b.TLSAddr(), devA, secretA, func(o *paho.ClientOptions) {
		o.SetTLSConfig(&tls.Config{RootCAs: pool})
	})
	if _, err := dial(t, "tcp://"+b.TLSAddr(), devA, secretA); err == nil {
		t.Fatal("plaintext connect to the TLS listener succeeded")
	}
}

func TestNewNeedsAListener(t *testing.T) {
	cfg := testConfig()
	cfg.Transport.MQTT.PlainAddr = ""
	_, err := New(Options{Config: cfg, Auth: fakeAuth})
	if err == nil || !strings.Contains(err.Error(), "no listener") {
		t.Fatalf("New = %v, want a no listener error", err)
	}
}

func TestSessionLifecycle(t *testing.T) {
	gw := newFakeGW()
	b := start(t, testConfig(), gw)
	c := mustDial(t, "tcp://"+b.PlainAddr(), devA, secretA, func(o *paho.ClientOptions) {
		o.SetWill(UpTopic(devA, "lwt"), "gone", 1, false) // mochi rejects an empty will payload
	})
	if got := gw.next(t); got != "connect dev-a" {
		t.Fatalf("got %q, want connect", got)
	}
	s := <-gw.sessions
	if d := s.Device(); d.OrgID != "org-1" || d.Board != "esp32-devkit" {
		t.Fatalf("Device() = %+v", d)
	}
	pub(c, UpTopic(devA, msg.TypeState), envelope(t, msg.TypeState))
	if got := gw.next(t); got != "recv dev-a state" {
		t.Fatalf("got %q, want recv", got)
	}
	c.Disconnect(100)
	if got := gw.next(t); got != "disconnect dev-a" {
		t.Fatalf("got %q, want disconnect", got)
	}
	gw.none(t)
	if err := s.Send(context.Background(), msg.Envelope{}); !errors.Is(err, transport.ErrClosed) {
		t.Fatalf("Send after disconnect = %v, want ErrClosed", err)
	}
}

func TestUplinkIsDroppedUnlessValid(t *testing.T) {
	gw := newFakeGW()
	b := start(t, testConfig(), gw)
	url := "tcp://" + b.PlainAddr()
	c := mustDial(t, url, devA, secretA)
	gw.next(t)                                                       // connect
	pub(c, UpTopic(devA, msg.TypeState), []byte(`{"v":1}`))          // malformed
	pub(c, UpTopic(devA, msg.TypeState), envelope(t, msg.TypeTelem)) // type differs from topic
	pub(c, UpTopic(devA, "lwt"), nil)                                // a will sent as a publish
	pub(c, UpTopic(devA, msg.TypeEvent), envelope(t, msg.TypeEvent)) // valid
	if got := gw.next(t); got != "recv dev-a event" {                // Receive is serial: nothing before it
		t.Fatalf("got %q, want only the valid envelope", got)
	}
	pub(c, UpTopic(devB, msg.TypeState), envelope(t, msg.TypeState)) // outside its scope: disconnected
	if got := gw.next(t); got != "disconnect dev-a" {
		t.Fatalf("got %q, want disconnect after a cross-device publish", got)
	}

	c = mustDial(t, url, devA, secretA)
	gw.next(t)                                                              // connect
	pub(c, UpTopic(devA, msg.TypeState), make([]byte, 4096+packetOverhead)) // packet too large
	if got := gw.next(t); got != "disconnect dev-a" {
		t.Fatalf("got %q, want disconnect after an oversized packet", got)
	}
}

func TestDownlink(t *testing.T) {
	gw := newFakeGW()
	b := start(t, testConfig(), gw)
	c := mustDial(t, "tcp://"+b.PlainAddr(), devA, secretA)
	gw.next(t)
	s := <-gw.sessions
	got := make(chan []byte, 1)
	tok := c.Subscribe(DownTopic(devA), 1, func(_ paho.Client, m paho.Message) { got <- m.Payload() })
	if !tok.WaitTimeout(5*time.Second) || tok.Error() != nil {
		t.Fatalf("subscribe: %v", tok.Error())
	}
	want, err := msg.JSONCodec{}.Decode(envelope(t, msg.TypeHello))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Send(context.Background(), want); err != nil {
		t.Fatalf("Send: %v", err)
	}
	select {
	case data := <-got:
		if e, err := (msg.JSONCodec{}).Decode(data); err != nil || e.ID != want.ID || e.T != msg.TypeHello {
			t.Fatalf("device got %s (%v), want envelope %s", data, err, want.ID)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("device received nothing")
	}
}

func TestCloseAndTakeover(t *testing.T) {
	gw := newFakeGW()
	b := start(t, testConfig(), gw)
	url := "tcp://" + b.PlainAddr()
	mustDial(t, url, devA, secretA)
	gw.next(t)
	if err := (<-gw.sessions).Close("revoked"); err != nil {
		t.Fatal(err)
	}
	if got := gw.next(t); got != "disconnect dev-a" {
		t.Fatalf("got %q, want disconnect after Close", got)
	}

	mustDial(t, url, devA, secretA)
	gw.next(t)
	c2 := mustDial(t, url, devA, secretA) // takes over the first connection
	calls := []string{gw.next(t), gw.next(t)}
	slices.Sort(calls)
	if !slices.Equal(calls, []string{"connect dev-a", "disconnect dev-a"}) {
		t.Fatalf("takeover calls = %v", calls)
	}
	pub(c2, UpTopic(devA, msg.TypeState), envelope(t, msg.TypeState))
	if got := gw.next(t); got != "recv dev-a state" {
		t.Fatalf("got %q, want the new connection to work", got)
	}
}

func TestBrokerCloseDisconnectsSessions(t *testing.T) {
	gw := newFakeGW()
	b := start(t, testConfig(), gw)
	mustDial(t, "tcp://"+b.PlainAddr(), devA, secretA)
	gw.next(t) // connect
	b.Close()
	if got := gw.next(t); got != "disconnect dev-a" {
		t.Fatalf("got %q, want disconnect on shutdown", got)
	}
}

// A socket that never sends CONNECT is dropped, so it cannot stall Close.
func TestSilentSocketDoesNotStallClose(t *testing.T) {
	old := connectTimeout
	connectTimeout = 200 * time.Millisecond
	t.Cleanup(func() { connectTimeout = old })
	b := start(t, testConfig(), nil)
	c, err := net.Dial("tcp", b.PlainAddr())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	time.Sleep(100 * time.Millisecond) // let mochi accept it
	done := make(chan struct{})
	go func() { b.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("Close stalled on a socket that never sent CONNECT")
	}
}

func TestGatewayErrorsCloseTheConnection(t *testing.T) {
	gw := newFakeGW()
	gw.connectErr = errors.New("busy")
	b := start(t, testConfig(), gw)
	dial(t, "tcp://"+b.PlainAddr(), devA, secretA) // CONNACK is sent before Connect runs, so this may succeed
	if got := gw.next(t); got != "connect dev-a" {
		t.Fatalf("got %q", got)
	}
	gw.none(t) // refused by Connect: no Disconnect

	gw = newFakeGW()
	gw.recvErr = errors.New("unsupported version")
	b = start(t, testConfig(), gw)
	c := mustDial(t, "tcp://"+b.PlainAddr(), devA, secretA)
	gw.next(t)
	pub(c, UpTopic(devA, msg.TypeHello), envelope(t, msg.TypeHello))
	gw.next(t) // recv
	if got := gw.next(t); got != "disconnect dev-a" {
		t.Fatalf("got %q, want disconnect after a Receive error", got)
	}
}

func TestBlockedReceiveDoesNotStallShutdownOrClose(t *testing.T) {
	within := func(what string, f func()) {
		t.Helper()
		done := make(chan struct{})
		go func() { f(); close(done) }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatalf("%s stalled behind a blocked Receive", what)
		}
	}
	for _, viaSession := range []bool{false, true} {
		gw := newFakeGW()
		gw.blockRecv = true
		b := start(t, testConfig(), gw)
		c := mustDial(t, "tcp://"+b.PlainAddr(), devA, secretA)
		gw.next(t) // connect
		s := <-gw.sessions
		go pub(c, UpTopic(devA, msg.TypeState), envelope(t, msg.TypeState))
		gw.next(t) // recv, now blocked
		if viaSession {
			within("session.Close", func() { s.Close("revoked") })
		} else {
			within("Broker.Close", func() { b.Close() })
		}
		if got := gw.next(t); got != "disconnect dev-a" {
			t.Fatalf("got %q, want disconnect", got)
		}
	}
}
