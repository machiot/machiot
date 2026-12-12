package mqtt

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"sync"
	"time"

	mochi "github.com/mochi-mqtt/server/v2"
	"github.com/mochi-mqtt/server/v2/listeners"
	"github.com/mochi-mqtt/server/v2/packets"

	"github.com/machiot/machiot/server/internal/config"
	"github.com/machiot/machiot/server/internal/devices"
	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/transport"
)

type Authenticator func(ctx context.Context, deviceID, secret string) (devices.Device, error)

type Options struct {
	Config  config.Config
	Auth    Authenticator
	Gateway transport.Gateway
	Codec   msg.Codec
	Log     *slog.Logger
}

type Broker struct {
	o                  Options
	srv                *mochi.Server
	tlsAddr, plainAddr string
	ctx                context.Context
	cancel             context.CancelFunc
	closeOnce          sync.Once
	closeErr           error

	authSlots chan struct{}

	mu       sync.Mutex
	known    map[string]devices.Device
	sessions map[*mochi.Client]*session
}

const (
	authTimeout    = 5 * time.Second
	packetOverhead = 512
)

var connectTimeout = 10 * time.Second

type deadlineListener struct{ net.Listener }

func (l deadlineListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err == nil {
		c.SetDeadline(time.Now().Add(connectTimeout))
	}
	return c, err
}

func New(o Options) (*Broker, error) {
	if o.Log == nil {
		o.Log = slog.Default()
	}
	type named struct {
		id string
		ln net.Listener
	}
	var lns []named
	fail := func(err error) (*Broker, error) {
		for _, l := range lns {
			l.ln.Close()
		}
		return nil, fmt.Errorf("mqtt: %w", err)
	}
	b := &Broker{o: o, known: map[string]devices.Device{}, sessions: map[*mochi.Client]*session{},
		authSlots: make(chan struct{}, max(1, o.Config.DB.MaxConns/2))}
	m, tlsFiles := o.Config.Transport.MQTT, o.Config.Server.TLS
	if tlsFiles.CertFile != "" {
		cert, err := tls.LoadX509KeyPair(tlsFiles.CertFile, tlsFiles.KeyFile)
		if err != nil {
			return fail(fmt.Errorf("tls: %w", err))
		}
		ln, err := net.Listen("tcp", m.Addr)
		if err != nil {
			return fail(err)
		}
		b.tlsAddr = ln.Addr().String()
		lns = append(lns, named{"tls", tls.NewListener(deadlineListener{ln}, &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12})})
	}
	if m.PlainAddr != "" {
		ln, err := net.Listen("tcp", m.PlainAddr)
		if err != nil {
			return fail(err)
		}
		b.plainAddr = ln.Addr().String()
		lns = append(lns, named{"plain", deadlineListener{ln}})
	}
	if len(lns) == 0 {
		return fail(errors.New("no listener: set server.tls, or transport.mqtt.plain_addr in dev_mode"))
	}

	caps := mochi.NewDefaultServerCapabilities()
	caps.MaximumQos = 1
	caps.RetainAvailable = 0
	caps.MaximumPacketSize = uint32(o.Config.Limits.MaxEnvelopeBytes + packetOverhead)
	b.srv = mochi.New(&mochi.Options{InlineClient: true, Capabilities: caps, Logger: o.Log.With("component", "mqtt")})
	b.ctx, b.cancel = context.WithCancel(context.Background())
	if err := b.srv.AddHook(&hook{b: b}, nil); err != nil {
		return fail(err)
	}
	for _, l := range lns {
		if err := b.srv.AddListener(listeners.NewNet(l.id, l.ln)); err != nil {
			return fail(err)
		}
	}
	if err := b.srv.Serve(); err != nil {
		b.Close()
		return nil, fmt.Errorf("mqtt: serve: %w", err)
	}
	return b, nil
}

func (b *Broker) TLSAddr() string { return b.tlsAddr }

func (b *Broker) PlainAddr() string { return b.plainAddr }

func (b *Broker) Close() error {
	b.closeOnce.Do(func() {
		b.cancel()
		b.closeErr = b.srv.Close()
	})
	return b.closeErr
}

type hook struct {
	mochi.HookBase
	b *Broker
}

func (h *hook) ID() string { return "machiotd" }

func (h *hook) Provides(b byte) bool {
	return bytes.Contains([]byte{
		mochi.OnConnectAuthenticate, mochi.OnACLCheck,
		mochi.OnSessionEstablished, mochi.OnPublish, mochi.OnDisconnect,
	}, []byte{b})
}

func (h *hook) OnConnectAuthenticate(cl *mochi.Client, pk packets.Packet) bool {
	b := h.b
	id := string(pk.Connect.Username)
	log := b.o.Log.With("device", id, "remote", cl.Net.Remote)
	if id == "" || pk.Connect.ClientIdentifier != id {
		log.Info("mqtt: refused: client ID must equal the device ID", "client_id", pk.Connect.ClientIdentifier)
		return false
	}
	ka, limit := time.Duration(pk.Connect.Keepalive)*time.Second, b.o.Config.Transport.MQTT.KeepaliveMax
	if ka == 0 || ka > limit {
		log.Info("mqtt: refused: keep-alive out of range", "keepalive", ka, "max", limit)
		return false
	}
	ctx, cancel := context.WithTimeout(b.ctx, authTimeout)
	defer cancel()
	select {
	case b.authSlots <- struct{}{}:
		defer func() { <-b.authSlots }()
	case <-ctx.Done():
		log.Info("mqtt: refused: busy")
		return false
	}
	d, err := b.o.Auth(ctx, id, string(pk.Connect.Password))
	if errors.Is(err, devices.ErrUnauthorized) {
		log.Info("mqtt: refused: bad credentials")
		return false
	}
	if err != nil {
		log.Error("mqtt: authenticate", "err", err)
		return false
	}
	b.mu.Lock()
	b.known[id] = d
	b.mu.Unlock()
	return true
}

func (h *hook) OnACLCheck(cl *mochi.Client, topic string, write bool) bool {
	return cl.Net.Inline || allowed(cl.ID, topic, write)
}

func (h *hook) OnSessionEstablished(cl *mochi.Client, _ packets.Packet) {
	b := h.b
	b.mu.Lock()
	d := b.known[cl.ID]
	b.mu.Unlock()
	ctx, cancel := context.WithCancel(b.ctx)
	s := &session{b: b, cl: cl, dev: d, ctx: ctx, cancel: cancel}
	if err := b.o.Gateway.Connect(ctx, s); err != nil {
		cancel()
		b.o.Log.Info("mqtt: gateway refused the session", "device", d.ID, "err", err)
		cl.Stop(err)
		return
	}
	b.mu.Lock()
	b.sessions[cl] = s
	b.mu.Unlock()
}

func (h *hook) OnPublish(cl *mochi.Client, pk packets.Packet) (packets.Packet, error) {
	b := h.b
	b.mu.Lock()
	s := b.sessions[cl]
	b.mu.Unlock()
	if s == nil {
		return pk, nil
	}
	_, t, _ := parseUp(pk.TopicName)
	if t == lwt {
		return pk, nil
	}
	e, err := b.o.Codec.Decode(pk.Payload)
	if err == nil && string(e.T) != t {
		err = fmt.Errorf("%w: type %q on topic %q", msg.ErrMalformed, e.T, pk.TopicName)
	}
	if err != nil {
		b.o.Log.Info("mqtt: dropped uplink", "device", s.dev.ID, "topic", pk.TopicName, "err", err)
		return pk, nil
	}
	if err := b.o.Gateway.Receive(s.ctx, s, e); err != nil {
		b.o.Log.Info("mqtt: closing session", "device", s.dev.ID, "err", err)
		cl.Stop(err)
	}
	return pk, nil
}

func (h *hook) OnDisconnect(cl *mochi.Client, err error, _ bool) {
	b := h.b
	b.mu.Lock()
	s := b.sessions[cl]
	delete(b.sessions, cl)
	b.mu.Unlock()
	if s == nil {
		return
	}
	s.cancel()
	reason := "disconnected"
	if cause := cl.StopCause(); cause != nil {
		reason = cause.Error()
	} else if err != nil {
		reason = err.Error()
	}
	b.o.Gateway.Disconnect(s, reason)
}
