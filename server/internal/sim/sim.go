// Package sim is a simulated device: devicemodel behind an MQTT or WebSocket
// link. It is the core of the machiotsim binary and of the end-to-end tests.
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

// Options configures one simulated device.
type Options struct {
	URL      string // ws://, wss:// (WebSocket), http://, https:// (HTTP polling, the endpoints.http base) or mqtt://, mqtts://, tcp://, ssl:// (MQTT)
	DeviceID string
	Secret   string
	Profile  profiles.Profile
	FW       string
	Log      *slog.Logger // nil = slog.Default()
	Chaos    Chaos        // zero value: a well-behaved device
	// TelemetryEvery sends a telem this often; 0: no telemetry.
	TelemetryEvery time.Duration
	// StatsEvery sends a task-manager stats report this often; 0: no stats.
	StatsEvery  time.Duration
	OTARollback bool // after each update, come back on the old version
	// Drive toggles each input pin between 0 and 1 every period (--drive).
	Drive map[int]time.Duration
	Loop  []loopfmt.Node // a loop build running these nodes (machiotsim --loop); nil = a direct build
}

// Sim is one simulated device.
type Sim struct {
	o     Options
	log   *slog.Logger
	codec msg.JSONCodec
	c     paho.Client                // MQTT link only
	pub   func(t msg.Type, b []byte) // sends one encoded uplink; caller holds mu
	stop  func()                     // ends the link

	link      sync.Mutex // serialises chaos relinks with Close
	up        bool       // a link is running; guarded by link
	stopLoops func()

	mu     sync.Mutex // guards dev, seq, pub and the fields below; links call back on their own goroutines
	dev    *devicemodel.Device
	seq    uint64       // last uplink seq on this connection
	sent   []sentUplink // replay: recent non-hello uplinks
	nsent  int          // non-hello uplinks sent, for the replay cadence
	ready  bool         // the hello reply arrived on this connection
	booted time.Time    // when the device last booted, for health.up and hello.up
	fw     string       // the running version
	reset  string       // the reset reason of the last boot
	otaReq chan otaJob  // an accepted ota.start
}

// Simulated I²C chips on a board with the i2c cap.
const (
	chipSSD1306 = 0x3C // OLED display; reads return zeros
	chipBME280  = 0x76 // reads start with 0x60, the chip-ID register 0xD0
)

// newDevice is the reference device model for o: the simulated I²C chips when the board has a bus,
// and o.Loop as the flashed loop. Every place that (re)builds s.dev uses it, so the chips and the loop
// survive OTA resets; reconnects keep s.dev and so keep them too.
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

// caps is what this build reports: a loop build has no pin commands, a direct
// build no loop.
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

// hello is the first uplink on every connection. It reports the last boot's
// reset reason once; the next connection is a plain reconnect. The caller
// holds mu.
func (s *Sim) hello() msg.Envelope {
	// Every hello follows a new link, and the REMOTEs lost freshness when the old one dropped.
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

// handle returns the uplinks answering one downlink envelope. The caller
// holds s.mu.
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

// uplink is an unstamped envelope of type t with body v. Encoding cannot fail
// for the plain msg structs used here.
func uplink(t msg.Type, v any) msg.Envelope {
	e, _ := msg.WithBody(msg.Envelope{T: t}, v)
	return e
}

// Start connects the device and returns once the server accepted it. The
// hello exchange runs in the background, and again after every reconnect.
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

// connect starts the link that the URL's scheme selects.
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
		c.Disconnect(0) // stop paho connecting in the background
		return errors.New("sim: connect timed out")
	}
	if err := tk.Error(); err != nil {
		return fmt.Errorf("sim: connect to %s: %w", s.o.URL, err)
	}
	return nil
}

// Pins returns the simulated device's configured pins.
func (s *Sim) Pins() []msg.PinState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.dev.Pins()
}

// Close disconnects; the server marks the device offline.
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

// onConnect runs on its own goroutine for every MQTT (re)connection, so it may wait.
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

// onDownlink handles one encoded downlink from either link.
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

// sendLocked stamps e and sends it on the current link. It does not wait for
// delivery: paho must not be blocked inside a message handler.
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
