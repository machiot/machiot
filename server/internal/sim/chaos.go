package sim

import (
	"context"
	"fmt"
	"math/rand/v2"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/machiot/machiot/server/internal/msg"
)

// Chaos makes a simulated device misbehave (docs/testing.md, chaos modes).
// The zero value is a well-behaved device.
type Chaos struct {
	DropLink  time.Duration // drop the link and reconnect every DropLink (±50 %)
	ClockSkew time.Duration // added to every uplink's ts (may be negative)
	Replay    bool          // every 10th uplink also resends an earlier non-hello uplink, byte for byte
	Duplicate bool          // every uplink is sent twice
	SlowLink  time.Duration // delay before every uplink
	Flood     int           // extra state uplinks per second
}

const (
	replayEvery  = 10
	replayWindow = 32    // earlier uplinks a replay can pick from
	maxFlood     = 10000 // state uplinks per second
)

// ParseChaos reads --chaos: comma-separated modes, each optionally =value.
func ParseChaos(spec string) (Chaos, error) {
	var c Chaos
	if strings.TrimSpace(spec) == "" {
		return c, nil
	}
	for _, part := range strings.Split(spec, ",") {
		name, val, has := strings.Cut(strings.TrimSpace(part), "=")
		dur := func(def time.Duration, signed bool) (time.Duration, error) {
			if !has {
				return def, nil
			}
			d, err := time.ParseDuration(val)
			if err != nil || d == 0 || (!signed && d < 0) {
				return 0, fmt.Errorf("sim: chaos %s=%q: want a non-zero duration", name, val)
			}
			return d, nil
		}
		var err error
		switch name {
		case "drop-link":
			c.DropLink, err = dur(30*time.Second, false)
		case "clock-skew":
			c.ClockSkew, err = dur(10*time.Minute, true)
		case "slow-link":
			c.SlowLink, err = dur(2*time.Second, false)
		case "flood":
			c.Flood = 100
			if has {
				c.Flood, err = strconv.Atoi(val)
				if err == nil && (c.Flood < 1 || c.Flood > maxFlood) {
					err = fmt.Errorf("sim: chaos flood=%s: want messages per second from 1 to %d", val, maxFlood)
				}
			}
		case "replay":
			c.Replay = true
		case "duplicate":
			c.Duplicate = true
		default:
			return Chaos{}, fmt.Errorf("sim: unknown chaos mode %q (drop-link, clock-skew, replay, duplicate, slow-link, flood)", name)
		}
		if err != nil {
			return Chaos{}, err
		}
	}
	return c, nil
}

type sentUplink struct {
	t msg.Type
	b []byte
}

// emit sends one encoded uplink through the chaos modes. The caller holds
// mu, so slow-link stalls the whole device, as a slow serial link would.
func (s *Sim) emit(t msg.Type, b []byte) {
	c := s.o.Chaos
	if c.SlowLink > 0 {
		time.Sleep(c.SlowLink)
	}
	s.pub(t, b)
	if c.Duplicate {
		s.pub(t, b)
	}
	if c.Replay && t != msg.TypeHello {
		s.nsent++
		s.sent = append(s.sent, sentUplink{t, b})
		if len(s.sent) > replayWindow {
			s.sent = s.sent[1:]
		}
		if s.nsent%replayEvery == 0 {
			old := s.sent[rand.N(len(s.sent))]
			s.pub(old.t, old.b)
		}
	}
}

// startLoops runs drop-link, flood, telemetry, stats and OTA until stopLoops.
func (s *Sim) startLoops() {
	c := s.o.Chaos
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	s.stopLoops = func() { cancel(); wg.Wait() }
	if c.DropLink > 0 {
		wg.Go(func() { s.dropLinks(ctx) })
	}
	if c.Flood > 0 {
		wg.Go(func() { s.flood(ctx) })
	}
	if s.o.TelemetryEvery > 0 {
		wg.Go(func() { s.telemetry(ctx) })
	}
	if s.o.StatsEvery > 0 {
		wg.Go(func() { s.stats(ctx) })
	}
	if s.o.Profile.HasCap("loop") {
		wg.Go(func() { s.scan(ctx) })
	}
	for p, every := range s.o.Drive {
		wg.Go(func() { s.drive(ctx, p, every) })
	}
	wg.Go(func() { s.ota(ctx) })
}

func (s *Sim) dropLinks(ctx context.Context) {
	d := s.o.Chaos.DropLink
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(d/2 + rand.N(d)):
		}
		s.link.Lock()
		if s.up {
			s.log.Info("chaos: dropping the link")
			s.stop()
			s.up = false
		}
		s.relinkLocked(ctx)
		s.link.Unlock()
	}
}

// relinkLocked reconnects until it works or ctx ends. The caller holds s.link.
func (s *Sim) relinkLocked(ctx context.Context) {
	for !s.up && ctx.Err() == nil {
		if err := s.connect(); err != nil {
			s.log.Warn("reconnect failed, retrying", "err", err)
			select {
			case <-ctx.Done():
			case <-time.After(time.Second):
			}
			continue
		}
		s.up = true
	}
}

func (s *Sim) flood(ctx context.Context) {
	t := time.NewTicker(time.Second / time.Duration(s.o.Chaos.Flood))
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		pins := s.Pins()
		s.mu.Lock()
		if s.ready { // before the hello reply, the gateway would close the session
			s.sendLocked(uplink(msg.TypeState, msg.State{Pins: pins}))
		}
		s.mu.Unlock()
	}
}

// telemetry sends one telem every TelemetryEvery: a sim.temp reading and
// rssi and heap health values, each with a little noise.
func (s *Sim) telemetry(ctx context.Context) {
	t := time.NewTicker(s.o.TelemetryEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		tm := msg.Telem{
			R: []msg.Reading{{K: "sim.temp", V: 20 + rand.Float64()*5}},
			H: map[string]float64{"rssi": float64(-70 + rand.IntN(20)), "heap": float64(30000 + rand.IntN(2000))},
		}
		s.mu.Lock()
		for _, e := range s.dev.LoopTelem() {
			tm.R = append(tm.R, msg.Reading{K: "loop." + strconv.Itoa(e.Node), V: float64(e.V)})
		}
		if s.ready { // before the hello reply, the gateway would close the session
			s.sendLocked(uplink(msg.TypeTelem, tm))
		}
		s.mu.Unlock()
	}
}

// stats sends a task-manager report every StatsEvery. The numbers are
// plausible for an ESP32 and stay under every alert threshold.
func (s *Sim) stats(ctx context.Context) {
	t := time.NewTicker(s.o.StatsEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		st := msg.Stats{
			Tasks: []msg.TaskStats{
				{N: "sample_inputs", C: uint64(rand.IntN(100000)), Avg: 120, Max: uint32(300 + rand.IntN(200)), Jit: 35, Per: 10},
				{N: "telemetry", C: uint64(rand.IntN(1000)), Avg: 900, Max: 1500, Per: 30000},
			},
			Loop:   &msg.LoopStats{Min: 80, Avg: uint32(900 + rand.IntN(100)), Max: 4200, CPU: uint8(15 + rand.IntN(20))},
			Mem:    &msg.MemStats{Free: uint32(150000 + rand.IntN(5000)), Min: 140000, Blk: 110000, Stack: 1460},
			Net:    &msg.NetStats{RTT: uint32(20 + rand.IntN(40)), CLat: 12},
			Health: &msg.HealthStats{Up: uint32(time.Since(s.booted).Seconds()), Reset: "power_on"},
		}
		s.mu.Lock()
		if s.ready { // before the hello reply, the gateway would close the session
			s.sendLocked(uplink(msg.TypeStats, st))
		}
		s.mu.Unlock()
	}
}
