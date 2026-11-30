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
	sweepEvery  = 5 * time.Second  // retries after the back-off, and lost notifications
	expireEvery = 10 * time.Second // commands.RunSweeper
)

// push sends c's due commands. Due has already counted the attempt, so a
// failed send is retried after the back-off.
func (g *Gateway) push(ctx context.Context, c *conn, reconnect bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.ready {
		return // the hello pushes everything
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

// notify pushes one device's due commands, if it has a session here.
func (g *Gateway) notify(ctx context.Context, deviceID string) {
	if c := g.byID(deviceID); c != nil {
		g.push(ctx, c, false)
	}
}

// sweep closes sessions of devices revoked meanwhile (their notification may
// have been lost, store.Listen) and pushes due commands to the rest.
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
	for _, id := range ids {
		g.notify(ctx, id)
	}
}

// revoke closes a revoked device's session; Disconnect follows from the adapter.
func (g *Gateway) revoke(deviceID string) { g.drop(deviceID, "revoked") }

// resync closes a device's session after a desired change no command carries
// (the I²C bus), so the hello reply of its next connection carries it.
// ponytail: outputs drop to fail-safe while the device reconnects; a
// desired-push message when a bus change must not blink the outputs.
func (g *Gateway) resync(deviceID string) { g.drop(deviceID, "resync") }

func (g *Gateway) drop(deviceID, reason string) {
	if c := g.byID(deviceID); c != nil {
		if err := c.s.Close(reason); err != nil {
			g.o.Log.Warn("close session", "device", deviceID, "reason", reason, "err", err)
		}
	}
}

// run marks every device offline (no session survives a restart), then
// listens for new commands, revocations and resyncs, sweeps and expires
// commands until ctx ends. wait blocks until all of it has stopped. On error
// the caller cancels ctx.
// ponytail: MarkAllOffline assumes one server process per database;
// per-instance presence when several replicas run.
func (g *Gateway) run(ctx context.Context, pool *pgxpool.Pool) (wait func(), err error) {
	if err := g.o.Devices.MarkAllOffline(ctx); err != nil {
		return nil, fmt.Errorf("gateway: %w", err)
	}
	ctx, cancel := context.WithCancel(ctx) // lets the error path stop the first listener
	waitNew, err := store.Listen(ctx, pool, commands.NewChannel, func(id string) { g.notify(ctx, id) })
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
	return func() { waitNew(); waitRevoked(); waitResync(); wg.Wait(); cancel() }, nil
}
