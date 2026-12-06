package gateway

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/oklog/ulid/v2"

	"github.com/machiot/machiot/loopfmt"
	"github.com/machiot/machiot/server/internal/commands"
	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/telemetry"
)

var errUnsupportedVersion = errors.New("gateway: unsupported protocol version")

// errTooBig: a downlink longer than the max the device declared in hello.
var errTooBig = errors.New("gateway: envelope over the device's max")

// supported reports whether the server speaks protocol version v: N and N−1
// (protocol §6.5).
func supported(v int) bool { return v >= 1 && v >= msg.Version-1 && v <= msg.Version }

// newEnvelope is a downlink envelope with a fresh ID; sendLocked sets TS and Seq.
func newEnvelope(v int, t msg.Type, body any) (msg.Envelope, error) {
	return msg.WithBody(msg.Envelope{V: v, ID: ulid.Make().String(), T: t}, body)
}

// sendLocked stamps e with the time and the connection's next seq and sends
// it. c.mu must be held, so downlink order and seq always agree. The seq is
// consumed only if Send succeeds, so the numbers stay gap-free.
func (g *Gateway) sendLocked(ctx context.Context, c *conn, e msg.Envelope) error {
	e.Seq, e.TS = c.seq+1, g.o.Now().Unix()
	if c.max > 0 {
		// ponytail: encodes twice (here and in the transport); pass the bytes
		// down if profiling ever shows it.
		b, err := msg.JSONCodec{}.Encode(e)
		if err == nil && len(b) > c.max {
			err = fmt.Errorf("%w: %d > %d bytes", errTooBig, len(b), c.max)
		}
		if err != nil {
			return err
		}
	}
	if err := c.s.Send(ctx, e); err != nil {
		return err
	}
	c.seq++
	return nil
}

var modes = map[msg.Mode]bool{msg.ModeInput: true, msg.ModeInputPullup: true, msg.ModeInputPulldown: true,
	msg.ModeOutput: true, msg.ModeADC: true, msg.ModePWM: true}

// errBadState marks a state report the gateway refuses to store.
var errBadState = fmt.Errorf("%w: unknown pin mode", msg.ErrMalformed)

func (g *Gateway) handle(ctx context.Context, c *conn, e msg.Envelope) error {
	d := c.s.Device()
	// hello is always answered, and acks are idempotent per command (a key is
	// recorded before handling); everything else is deduplicated (protocol §6.2). Envelope
	// IDs are device-chosen, so the key carries the device ID.
	if e.T == msg.TypeHello {
		return g.hello(ctx, c, e)
	}
	c.mu.Lock()
	ready := c.ready
	c.mu.Unlock()
	if !ready {
		return errNoHello
	}
	if !supported(e.V) {
		return fmt.Errorf("%w: %s sent v %d", errUnsupportedVersion, d.ID, e.V)
	}
	// After the checks above, so an envelope that closed the session is not
	// recorded and its resend after reconnecting is handled.
	if e.T != msg.TypeAck && g.seen.Seen(d.ID+"/"+e.ID) {
		g.stats.dropped.WithLabelValues("duplicate").Inc()
		return nil
	}
	var err error
	switch e.T {
	case msg.TypeState:
		var st msg.State
		if st, err = msg.Body[msg.State](e); err == nil {
			for _, p := range st.Pins {
				if !modes[p.M] {
					err = errBadState
				}
			}
			if err == nil {
				err = g.o.Pins.Report(ctx, d.OrgID, d.ID, st)
			}
			if err == nil { // a reconnecting source refreshes its subscribers
				if lerr := g.o.Loops.RefreshPins(ctx, d.OrgID, d.ID); lerr != nil {
					g.o.Log.Error("loops: refresh pins", "device_id", d.ID, "err", lerr)
				}
			}
		}
	case msg.TypeEvent:
		var ev msg.Event
		if ev, err = msg.Body[msg.Event](e); err == nil {
			err = g.event(ctx, d.OrgID, d.ID, time.Unix(e.TS, 0), ev)
		}
	case msg.TypeAck:
		var a msg.Ack
		if a, err = msg.Body[msg.Ack](e); err == nil {
			_, err = g.o.Commands.Ack(ctx, d.OrgID, d.ID, a)
		}
	case msg.TypeTelem:
		var tm msg.Telem
		if tm, err = msg.Body[msg.Telem](e); err == nil {
			err = g.o.Telemetry.Ingest(ctx, d.OrgID, d.ID, time.Unix(e.TS, 0), tm)
		}
		for _, r := range tm.R { // the pins page shows the latest ADC reading
			if p, ok := adcPin(r.K); ok && err == nil && isInt32(r.V) {
				err = g.o.Pins.ReportValue(ctx, d.OrgID, d.ID, p, int(r.V))
			}
		}
	case msg.TypeStats:
		var st msg.Stats
		if st, err = msg.Body[msg.Stats](e); err == nil {
			// Check first: the counter alerts compare with the last stored report.
			if err = g.o.Alerts.Check(ctx, d, st); err == nil {
				err = g.o.Telemetry.IngestStats(ctx, d.OrgID, d.ID, time.Unix(e.TS, 0), st)
			}
		}
	case msg.TypeI2C:
		var b msg.I2CSamples
		if b, err = msg.Body[msg.I2CSamples](e); err == nil {
			err = g.i2cSamples(ctx, d, time.Unix(e.TS, 0), b)
		}
	default: // unknown types are ignored (protocol §6.5)
		return nil
	}
	switch {
	case err == nil, errors.Is(err, commands.ErrDuplicate):
		return nil
	case errors.Is(err, msg.ErrMalformed), errors.Is(err, commands.ErrInvalid), errors.Is(err, commands.ErrNotFound), errors.Is(err, telemetry.ErrInvalid):
		g.o.Log.Warn("dropping message", "device", d.ID, "type", e.T, "id", e.ID, "err", err)
		return nil
	}
	return fmt.Errorf("gateway: %s from %s: %w", e.T, d.ID, err)
}

// event stores one device event, reading k before p (protocol §3.4), then
// hands it to the loop relay.
func (g *Gateway) event(ctx context.Context, orgID, deviceID string, ts time.Time, ev msg.Event) error {
	var r []msg.Reading
	switch ev.K {
	case "loop": // stored under the node's name; firmware before names sends none, so loop.<n>
		// a name Compile would refuse (sys.*, pin.4, ...) falls back too, so the event is still relayed
		if loopfmt.ValidName(ev.Name) {
			r = []msg.Reading{{K: ev.Name, V: float64(ev.V)}}
		} else if ev.N != nil {
			r = []msg.Reading{{K: "loop." + strconv.Itoa(*ev.N), V: float64(ev.V)}}
		}
	case "loop_fault", "loop_invalid":
	default:
		if err := g.o.Pins.ReportValue(ctx, orgID, deviceID, ev.P, ev.V); err != nil {
			return err
		}
		r = []msg.Reading{{K: "pin." + strconv.Itoa(ev.P), V: float64(ev.V)}}
	}
	if r != nil {
		if err := g.o.Telemetry.Ingest(ctx, orgID, deviceID, ts, msg.Telem{R: r}); err != nil {
			return err
		}
	}
	if err := g.o.Loops.Relay(ctx, orgID, deviceID, ev); err != nil {
		g.o.Log.Error("loops: relay", "device_id", deviceID, "err", err) // never drop the device over the relay
	}
	return nil
}

// hello runs the handshake (protocol §3.2, §6.1).
func (g *Gateway) hello(ctx context.Context, c *conn, e msg.Envelope) error {
	d := c.s.Device()
	h, err := msg.Body[msg.Hello](e)
	if err != nil {
		return fmt.Errorf("gateway: hello from %s: %w", d.ID, err)
	}
	if !supported(e.V) || !supported(h.Proto) {
		rej, err := newEnvelope(msg.Version, msg.TypeAck,
			msg.Ack{Ref: e.ID, S: msg.StatusRejected, R: msg.ReasonUnsupportedVersion})
		if err == nil {
			c.mu.Lock()
			_ = g.sendLocked(ctx, c, rej) // SHOULD; closing is the MUST
			c.mu.Unlock()
		}
		return fmt.Errorf("%w: %s speaks %d", errUnsupportedVersion, d.ID, h.Proto)
	}
	if err := g.markOnline(ctx, c, h); err != nil {
		return err
	}
	// 16d ruling: any reconnect may follow a power cycle that reset the display.
	if err := g.o.Pins.ResetInited(ctx, d.OrgID, d.ID); err != nil {
		g.o.Log.Error("i2c: reset inited", "device_id", d.ID, "err", err) // never refuse a device over bookkeeping
	}
	if err := g.o.Rollouts.Hello(ctx, d, h); err != nil {
		g.o.Log.Error("ota: hello", "device_id", d.ID, "err", err) // never refuse a device over bookkeeping
	}
	des, err := g.o.Pins.Desired(ctx, d.OrgID, d.ID)
	if err != nil {
		return fmt.Errorf("gateway: desired state of %s: %w", d.ID, err)
	}
	if des.Loop, err = g.o.Loops.Hello(ctx, d.OrgID, d.ID, h.Loop); err != nil {
		g.o.Log.Error("loops: hello", "device_id", d.ID, "err", err) // never refuse a device over bookkeeping
	}
	if err := g.o.Loops.RefreshEmitted(ctx, d.OrgID, d.ID); err != nil {
		g.o.Log.Error("loops: refresh emitted", "device_id", d.ID, "err", err)
	}
	reply, err := newEnvelope(h.Proto, msg.TypeHello, msg.HelloReply{Time: g.o.Now().Unix(), Proto: h.Proto, Desired: des})
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.max = h.Max
	err = g.sendLocked(ctx, c, reply)
	c.ready = err == nil
	c.mu.Unlock()
	if err != nil {
		return fmt.Errorf("gateway: hello reply to %s: %w", d.ID, err)
	}
	g.push(ctx, c, true) // after the reply, everything pending (protocol §6.2)
	return nil
}

// markOnline records the hello unless c has been replaced meanwhile. A device
// revoked between Authenticate and hello makes MarkOnline return
// devices.ErrNotFound; that error is returned on purpose, so the adapter closes
// the session. ctx may already be cancelled when shutdown races a connect.
func (g *Gateway) markOnline(ctx context.Context, c *conn, h msg.Hello) error {
	g.presence.Lock()
	defer g.presence.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if g.current(c.s) != c {
		return errReplaced
	}
	d := c.s.Device()
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second) // presence is global: a stalled pool must not hold it
	defer cancel()
	if err := g.o.Devices.MarkOnline(ctx, d.OrgID, d.ID, h.FW, h.Proto, h.Caps); err != nil {
		return fmt.Errorf("gateway: mark %s online: %w", d.ID, err)
	}
	return nil
}

// adcPin is p for a reading key adc.<p> with 0 <= p <= 255.
func adcPin(k string) (int, bool) {
	s, ok := strings.CutPrefix(k, "adc.")
	if !ok {
		return 0, false
	}
	p, err := strconv.Atoi(s)
	return p, err == nil && p >= 0 && p <= 255 && strconv.Itoa(p) == s
}

// isInt32 is true for a whole number in the int32 range (not NaN or Inf).
func isInt32(v float64) bool {
	return v == math.Trunc(v) && v >= math.MinInt32 && v <= math.MaxInt32
}
