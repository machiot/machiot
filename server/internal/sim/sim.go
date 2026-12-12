package sim

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	paho "github.com/eclipse/paho.mqtt.golang"
	"github.com/oklog/ulid/v2"

	"github.com/machiot/machiot/loopfmt"
	"github.com/machiot/machiot/profiles"
	"github.com/machiot/machiot/server/internal/devicemodel"
	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/transport/mqtt"
)

type Options struct {
	URL            string
	DeviceID       string
	Secret         string
	Profile        profiles.Profile
	FW             string
	Log            *slog.Logger
	Chaos          Chaos
	TelemetryEvery time.Duration
	StatsEvery     time.Duration
	OTARollback    bool
	Drive          map[int]time.Duration
	Loop           []loopfmt.Node
}

type Sim struct {
	o     Options
	log   *slog.Logger
	codec msg.JSONCodec
	c     paho.Client
	pub   func(t msg.Type, b []byte)
	stop  func()

	link      sync.Mutex
	up        bool
	stopLoops func()

	mu     sync.Mutex
	dev    *devicemodel.Device
	seq    uint64
	sent   []sentUplink
	nsent  int
	ready  bool
	booted time.Time
	fw     string
	reset  string
	otaReq chan otaJob
}

const (
	chipSSD1306 = 0x3C
	chipBME280  = 0x76
)

func newDevice(o Options) *devicemodel.Device {
	d := devicemodel.New(o.Profile)
	if o.Profile.HasCap("i2c") {
		d.SetChip(chipSSD1306, nil)
		d.SetChip(chipBME280, []byte{0x60})
	}
	if o.Loop != nil {
		if err := d.SetLoop(o.Loop); err != nil {
			panic("sim: Start checked the loop: " + err.Error())
		}
	}
	return d
}

func (s *Sim) caps() []string {
	drop := map[string]bool{"loop": true}
	if s.o.Loop != nil {
		drop = map[string]bool{"gpio": true, "adc": true, "pwm": true}
	}
	caps := []string{}
	for _, c := range s.o.Profile.Caps {
		if !drop[c] {
			caps = append(caps, c)
		}
	}
	return caps
}

func newSim(o Options) *Sim {
	log := o.Log
	if log == nil {
		log = slog.Default()
	}
	return &Sim{
		o:      o,
		log:    log.With("device_id", o.DeviceID),
		codec:  msg.JSONCodec{MaxBytes: msg.DefaultMaxBytes},
		dev:    newDevice(o),
		booted: time.Now(),
		fw:     o.FW,
		reset:  "power_on",
		otaReq: make(chan otaJob, 1),
	}
}

func (s *Sim) hello() msg.Envelope {
	// ponytail: the firmware unlinks when the link drops; the sim does it at reconnect, which only differs while the sim is offline.
	s.dev.Unlink()
	reset := s.reset
	s.reset = "power_on"
	return uplink(msg.TypeHello, msg.Hello{
		FW: s.fw, Proto: msg.Version, Board: s.o.Profile.ID, Caps: s.caps(),
		Metrics: []string{}, Max: msg.DefaultMaxBytes, Reset: reset,
		Up:   uint32(time.Since(s.booted).Seconds()),
		Loop: s.dev.Loop(),
	})
}

func (s *Sim) handle(e msg.Envelope) []msg.Envelope {
	switch e.T {
	case msg.TypeHello:
		r, err := msg.Body[msg.HelloReply](e)
		if err != nil {
			s.log.Warn("bad hello reply", "err", err)
			return nil
		}
		before := uplink(msg.TypeState, s.dev.Snapshot())
		s.dev.Apply(r.Desired)
		s.ready = true
		s.log.Info("hello reply", "desired_pins", len(r.Desired.Pins))
		return []msg.Envelope{before, uplink(msg.TypeState, s.dev.Snapshot())}
	case msg.TypeCmd:
		ack := s.dev.Handle(e, time.Now().Unix())
		s.log.Info("command", "id", e.ID, "cmd", string(e.B), "ack", ack.S, "reason", ack.R)
		s.queueOTA(e, ack)
		return []msg.Envelope{uplink(msg.TypeAck, ack)}
	case msg.TypeAck:
		a, _ := msg.Body[msg.Ack](e)
		s.log.Error("server refused the connection", "status", a.S, "reason", a.R)
	default:
		s.log.Warn("ignored downlink", "type", e.T)
	}
	return nil
}

func uplink(t msg.Type, v any) msg.Envelope {
	e, _ := msg.WithBody(msg.Envelope{T: t}, v)
	return e
}

func Start(o Options) (*Sim, error) {
	if o.Loop != nil {
		if err := devicemodel.New(o.Profile).SetLoop(o.Loop); err != nil {
			return nil, fmt.Errorf("sim: loop: %w", err)
		}
	}
	s := newSim(o)
	if err := s.connect(); err != nil {
		return nil, err
	}
	s.up = true
	s.startLoops()
	return s, nil
}

func (s *Sim) connect() error {
	s.mu.Lock()
	s.ready = false
	s.mu.Unlock()
	switch {
	case strings.HasPrefix(s.o.URL, "ws://"), strings.HasPrefix(s.o.URL, "wss://"):
		return s.startWS()
	case strings.HasPrefix(s.o.URL, "http://"), strings.HasPrefix(s.o.URL, "https://"):
		return s.startHTTP()
	}
	return s.startMQTT()
}

func (s *Sim) startMQTT() error {
	c := paho.NewClient(paho.NewClientOptions().
		AddBroker(s.o.URL).
		SetClientID(s.o.DeviceID).SetUsername(s.o.DeviceID).SetPassword(s.o.Secret).
		SetKeepAlive(30 * time.Second).SetCleanSession(true).SetAutoReconnect(true).
		SetOnConnectHandler(s.onConnect).
		SetConnectionLostHandler(func(_ paho.Client, err error) {
			s.log.Warn("connection lost, reconnecting", "err", err)
		}))
	s.mu.Lock()
	s.c = c
	s.pub = func(t msg.Type, b []byte) { c.Publish(mqtt.UpTopic(s.o.DeviceID, t), 1, false, b) }
	s.mu.Unlock()
	s.stop = func() { c.Disconnect(250) }
	tk := c.Connect()
	if !tk.WaitTimeout(10 * time.Second) {
		c.Disconnect(0)
		return errors.New("sim: connect timed out")
	}
	if err := tk.Error(); err != nil {
		return fmt.Errorf("sim: connect to %s: %w", s.o.URL, err)
	}
	return nil
}

func (s *Sim) Pins() []msg.PinState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.dev.Pins()
}

func (s *Sim) Close() {
	if s.stopLoops != nil {
		s.stopLoops()
	}
	s.link.Lock()
	defer s.link.Unlock()
	if s.up {
		s.stop()
		s.up = false
	}
}

func (s *Sim) onConnect(c paho.Client) {
	tk := c.Subscribe(mqtt.DownTopic(s.o.DeviceID), 1, func(_ paho.Client, m paho.Message) { s.onDownlink(m.Payload()) })
	if tk.Wait(); tk.Error() != nil {
		s.log.Error("subscribe failed", "err", tk.Error())
		c.Disconnect(0)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seq = 0
	s.sendLocked(s.hello())
	s.log.Info("connected", "url", s.o.URL)
}

func (s *Sim) onDownlink(b []byte) {
	e, err := s.codec.Decode(b)
	if err != nil {
		s.log.Warn("bad downlink", "err", err)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, up := range s.handle(e) {
		s.sendLocked(up)
	}
}

func (s *Sim) sendLocked(e msg.Envelope) {
	s.seq++
	if e.T == msg.TypeHello {
		s.ready = false
	}
	e.V, e.ID, e.Seq = msg.Version, ulid.Make().String(), s.seq
	e.TS = time.Now().Add(s.o.Chaos.ClockSkew).Unix()
	b, err := s.codec.Encode(e)
	if err != nil {
		s.log.Error("encode", "type", e.T, "err", err)
		return
	}
	s.emit(e.T, b)
}
