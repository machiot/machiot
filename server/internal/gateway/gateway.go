package gateway

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/machiot/machiot/server/internal/alerts"
	"github.com/machiot/machiot/server/internal/commands"
	"github.com/machiot/machiot/server/internal/config"
	"github.com/machiot/machiot/server/internal/dedupe"
	"github.com/machiot/machiot/server/internal/devices"
	"github.com/machiot/machiot/server/internal/loops"
	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/ota"
	"github.com/machiot/machiot/server/internal/pins"
	"github.com/machiot/machiot/server/internal/telemetry"
	"github.com/machiot/machiot/server/internal/transport"
)

const dedupeWindow = 10 * time.Minute

var (
	errReplaced = errors.New("gateway: session replaced by a newer connection")
	errNoHello  = errors.New("gateway: message before hello")
)

type Options struct {
	Devices   *devices.Service
	Pins      *pins.Service
	Commands  *commands.Service
	Telemetry *telemetry.Service
	Alerts    *alerts.Service
	Rollouts  *ota.Rollouts
	Loops     *loops.Service
	Limits    config.Limits
	Log       *slog.Logger
	Now       func() time.Time
}

type Gateway struct {
	o     Options
	seen  *dedupe.Window
	mu    sync.Mutex
	conns map[string]*conn
	stats stats
	bg    sync.WaitGroup
	// ponytail: one lock for all devices (one round trip each); per-device
	presence sync.Mutex
}

var _ transport.Gateway = (*Gateway)(nil)

type conn struct {
	s       transport.Session
	limit   bucket
	limited bool
	mu      sync.Mutex
	seq     uint64
	ready   bool
	max     int
	queued  atomic.Bool
}

func New(o Options) *Gateway {
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Gateway{o: o, seen: dedupe.New(dedupeWindow), conns: map[string]*conn{}, stats: newStats()}
}

func (g *Gateway) Connect(_ context.Context, s transport.Session) error {
	c := &conn{s: s, limit: newBucket(g.o.Limits.DeviceMsgsPerSec, g.o.Limits.DeviceBurst, g.o.Now())}
	g.mu.Lock()
	g.conns[s.Device().ID] = c
	g.mu.Unlock()
	return nil
}

func (g *Gateway) current(s transport.Session) *conn {
	g.mu.Lock()
	defer g.mu.Unlock()
	if c := g.conns[s.Device().ID]; c != nil && c.s == s {
		return c
	}
	return nil
}

func (g *Gateway) Receive(ctx context.Context, s transport.Session, e msg.Envelope) error {
	c := g.current(s)
	if c == nil {
		return errReplaced
	}
	if !c.limit.take(g.o.Now()) {
		g.stats.dropped.WithLabelValues("rate_limited").Inc()
		if !c.limited {
			c.limited = true
			g.o.Log.Warn("device over its message rate, dropping", "device", s.Device().ID)
		}
		return nil
	}
	c.limited = false
	g.stats.received.WithLabelValues(typeLabel(e.T)).Inc()
	return g.handle(ctx, c, e)
}

func (g *Gateway) Disconnect(s transport.Session, reason string) {
	d := s.Device()
	g.presence.Lock()
	defer g.presence.Unlock()
	g.mu.Lock()
	c := g.conns[d.ID]
	if c == nil || c.s != s {
		g.mu.Unlock()
		return
	}
	delete(g.conns, d.ID)
	g.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := g.o.Devices.MarkOffline(ctx, d.OrgID, d.ID); err != nil {
		g.o.Log.Error("mark offline", "device", d.ID, "err", err)
	}
	if err := g.o.Loops.Unlink(ctx, d.OrgID, d.ID); err != nil {
		g.o.Log.Error("loops: unlink", "device", d.ID, "err", err)
	}
	g.o.Log.Info("device disconnected", "device", d.ID, "reason", reason)
}
