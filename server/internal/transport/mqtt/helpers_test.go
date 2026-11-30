package mqtt

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"log/slog"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	paho "github.com/eclipse/paho.mqtt.golang"
	"github.com/oklog/ulid/v2"

	"github.com/machiot/machiot/server/internal/config"
	"github.com/machiot/machiot/server/internal/devices"
	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/transport"
)

const (
	devA, secretA = "dev-a", "secret-a"
	devB, secretB = "dev-b", "secret-b"
)

func fakeAuth(_ context.Context, id, secret string) (devices.Device, error) {
	if s, ok := map[string]string{devA: secretA, devB: secretB}[id]; ok && s == secret {
		return devices.Device{ID: id, OrgID: "org-1", Board: "esp32-devkit", Status: "active"}, nil
	}
	return devices.Device{}, devices.ErrUnauthorized
}

// testConfig is a dev-mode broker with only the plaintext listener on a free port.
func testConfig() config.Config {
	return config.Config{
		Server: config.Server{DevMode: true},
		Transport: config.Transport{MQTT: config.MQTT{
			Enabled: true, Addr: "127.0.0.1:0", PlainAddr: "127.0.0.1:0", KeepaliveMax: 120 * time.Second,
		}},
		Limits: config.Limits{MaxEnvelopeBytes: 4096},
	}
}

// start runs a broker with fakeAuth and gw, and closes it when the test ends.
func start(t *testing.T, cfg config.Config, gw transport.Gateway) *Broker {
	t.Helper()
	if gw == nil {
		gw = newFakeGW()
	}
	b, err := New(Options{
		Config: cfg, Auth: fakeAuth, Gateway: gw,
		Codec: msg.JSONCodec{MaxBytes: cfg.Limits.MaxEnvelopeBytes},
		Log:   slog.New(slog.DiscardHandler),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { b.Close() })
	return b
}

// dial connects an MQTT 3.1.1 client as id/secret to url (tcp://… or ssl://…).
func dial(t *testing.T, url, id, secret string, opts ...func(*paho.ClientOptions)) (paho.Client, error) {
	t.Helper()
	o := paho.NewClientOptions().AddBroker(url).SetClientID(id).SetUsername(id).SetPassword(secret).
		SetKeepAlive(30 * time.Second).SetAutoReconnect(false).SetConnectTimeout(5 * time.Second).
		SetProtocolVersion(4)
	for _, f := range opts {
		f(o)
	}
	c := paho.NewClient(o)
	tok := c.Connect()
	if !tok.WaitTimeout(5 * time.Second) {
		return nil, errors.New("connect timed out")
	}
	if err := tok.Error(); err != nil {
		return nil, err
	}
	t.Cleanup(func() { c.Disconnect(100) })
	return c, nil
}

func mustDial(t *testing.T, url, id, secret string, opts ...func(*paho.ClientOptions)) paho.Client {
	t.Helper()
	c, err := dial(t, url, id, secret, opts...)
	if err != nil {
		t.Fatalf("dial %s as %s: %v", url, id, err)
	}
	return c
}

// testCert writes a self-signed certificate for 127.0.0.1 and returns its
// files and a pool that trusts it.
func testCert(t *testing.T) (certFile, keyFile string, pool *x509.CertPool) {
	t.Helper()
	check := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	check(err)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "machiotd test"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)},
		KeyUsage:    x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IsCA:        true, BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	check(err)
	keyDER, err := x509.MarshalECPrivateKey(key)
	check(err)
	dir := t.TempDir()
	certFile, keyFile = filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	check(os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600))
	check(os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0o600))
	cert, err := x509.ParseCertificate(der)
	check(err)
	pool = x509.NewCertPool()
	pool.AddCert(cert)
	return certFile, keyFile, pool
}

// fakeGW records gateway calls as "connect dev-a", "recv dev-a state" and
// "disconnect dev-a".
type fakeGW struct {
	calls               chan string
	sessions            chan transport.Session
	connectErr, recvErr error
	blockRecv           bool // Receive waits for its context to end
}

func newFakeGW() *fakeGW {
	return &fakeGW{calls: make(chan string, 64), sessions: make(chan transport.Session, 8)}
}

func (g *fakeGW) Connect(_ context.Context, s transport.Session) error {
	g.sessions <- s
	g.calls <- "connect " + s.Device().ID
	return g.connectErr
}

func (g *fakeGW) Receive(ctx context.Context, s transport.Session, e msg.Envelope) error {
	g.calls <- "recv " + s.Device().ID + " " + string(e.T)
	if g.blockRecv {
		<-ctx.Done()
	}
	return g.recvErr
}

func (g *fakeGW) Disconnect(s transport.Session, _ string) { g.calls <- "disconnect " + s.Device().ID }

func (g *fakeGW) next(t *testing.T) string {
	t.Helper()
	select {
	case c := <-g.calls:
		return c
	case <-time.After(5 * time.Second):
		t.Fatal("no gateway call within 5s")
		return ""
	}
}

func (g *fakeGW) none(t *testing.T) {
	t.Helper()
	select {
	case c := <-g.calls:
		t.Fatalf("unexpected gateway call %q", c)
	case <-time.After(300 * time.Millisecond):
	}
}

// envelope is a valid encoded envelope of type typ.
func envelope(t *testing.T, typ msg.Type) []byte {
	t.Helper()
	data, err := msg.JSONCodec{}.Encode(msg.Envelope{V: 1, ID: ulid.Make().String(), T: typ, TS: 1, Seq: 1, B: json.RawMessage(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// pub publishes at QoS 1 and waits up to 2s for the PUBACK. A publish the
// broker answers by disconnecting may time out; callers check the gateway.
func pub(c paho.Client, topic string, payload []byte) {
	c.Publish(topic, 1, false, payload).WaitTimeout(2 * time.Second)
}
