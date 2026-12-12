package gateway

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/machiot/machiot/server/internal/commands"
	"github.com/machiot/machiot/server/internal/devices"
	"github.com/machiot/machiot/server/internal/pins"
	"github.com/machiot/machiot/server/internal/store"
	"github.com/machiot/machiot/server/internal/transport"
)

const (
	sweepEvery  = 5 * time.Second
	expireEvery = 10 * time.Second
)

func (g *Gateway) push(ctx context.Context, c *conn, reconnect bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	g.pushLocked(ctx, c, reconnect)
}

func (g *Gateway) pushLocked(ctx context.Context, c *conn, reconnect bool) {
	if !c.ready {
		return
	}
	d := c.s.Device()
	cmds, err := g.o.Commands.Due(ctx, d.OrgID, d.ID, reconnect)
	if err != nil {
		if ctx.Err() == nil {
			g.o.Log.Error("due commands", "device", d.ID, "err", err)
		}
		return
	}
	for _, cmd := range cmds {
		e, err := cmd.Envelope()
		if err == nil {
			err = g.sendLocked(ctx, c, e)
		}
		if errors.Is(err, transport.ErrClosed) {
			return
		}
		if err != nil {
			g.o.Log.Warn("send command", "device", d.ID, "command", cmd.ID, "err", err)
		}
	}
}

func (g *Gateway) byID(deviceID string) *conn {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.conns[deviceID]
}

func (g *Gateway) notify(ctx context.Context, deviceID string) {
	if c := g.byID(deviceID); c != nil {
		g.push(ctx, c, false)
	}
}

func (g *Gateway) kick(ctx context.Context, deviceID string) <-chan struct{} {
	done := make(chan struct{})
	c := g.byID(deviceID)
	if c == nil || c.queued.Swap(true) {
		close(done)
		return done
	}
	g.bg.Add(1)
	go func() {
		defer g.bg.Done()
		defer close(done)
		c.mu.Lock()
		defer c.mu.Unlock()
		c.queued.Store(false)
		g.pushLocked(ctx, c, false)
	}()
	return done
}

func (g *Gateway) sweep(ctx context.Context) {
	g.mu.Lock()
	connected := make([]string, 0, len(g.conns))
	for id := range g.conns {
		connected = append(connected, id)
	}
	g.mu.Unlock()
	if len(connected) > 0 {
		revoked, err := g.o.Devices.Inactive(ctx, connected)
		if err != nil && ctx.Err() == nil {
			g.o.Log.Error("inactive devices", "err", err)
		}
		for _, id := range revoked {
			g.revoke(id)
		}
	}
	ids, err := g.o.Commands.DueDevices(ctx)
	if err != nil {
		if ctx.Err() == nil {
			g.o.Log.Error("due devices", "err", err)
		}
		return
	}
	dones := make([]<-chan struct{}, 0, len(ids))
	for _, id := range ids {
		dones = append(dones, g.kick(ctx, id))
	}
	for _, d := range dones {
		select {
		case <-d:
		case <-ctx.Done():
			return
		}
	}
}

func (g *Gateway) revoke(deviceID string) { g.drop(deviceID, "revoked") }

// ponytail: outputs drop to fail-safe while the device reconnects; a
func (g *Gateway) resync(deviceID string) { g.drop(deviceID, "resync") }

func (g *Gateway) drop(deviceID, reason string) {
	if c := g.byID(deviceID); c != nil {
		if err := c.s.Close(reason); err != nil {
			g.o.Log.Warn("close session", "device", deviceID, "reason", reason, "err", err)
		}
	}
}

// ponytail: per-instance presence before lifting that lock.
func (g *Gateway) run(ctx context.Context, pool *pgxpool.Pool) (wait func(), err error) {
	unlock, err := store.LockInstance(ctx, pool)
	if err != nil {
		return nil, fmt.Errorf("gateway: %w", err)
	}
	defer func() {
		if err != nil {
			unlock()
		}
	}()
	if err := g.o.Devices.MarkAllOffline(ctx); err != nil {
		return nil, fmt.Errorf("gateway: %w", err)
	}
	ctx, cancel := context.WithCancel(ctx)
	waitNew, err := store.Listen(ctx, pool, commands.NewChannel, func(id string) { g.kick(ctx, id) })
	if err != nil {
		cancel()
		return nil, fmt.Errorf("gateway: %w", err)
	}
	waitRevoked, err := store.Listen(ctx, pool, devices.RevokedChannel, g.revoke)
	if err != nil {
		cancel()
		waitNew()
		return nil, fmt.Errorf("gateway: %w", err)
	}
	waitResync, err := store.Listen(ctx, pool, pins.ResyncChannel, g.resync)
	if err != nil {
		cancel()
		waitNew()
		waitRevoked()
		return nil, fmt.Errorf("gateway: %w", err)
	}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		g.o.Commands.RunSweeper(ctx, expireEvery, g.o.Log)
	}()
	go func() {
		defer wg.Done()
		t := time.NewTicker(sweepEvery)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				g.sweep(ctx)
			}
		}
	}()
	return func() {
		waitNew()
		waitRevoked()
		waitResync()
		wg.Wait()
		g.bg.Wait()
		cancel()
		unlock()
	}, nil
}
