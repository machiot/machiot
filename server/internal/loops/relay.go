package loops

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"

	"github.com/jackc/pgx/v5"

	"github.com/machiot/machiot/server/internal/alerts"
	"github.com/machiot/machiot/server/internal/commands"
	"github.com/machiot/machiot/server/internal/live"
	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/store"
)

// helloBy is created_by for commands queued at hello.
const helloBy = "gateway:hello"

func values(ps []Value) []int32 {
	out := make([]int32, len(ps))
	for i, p := range ps {
		out[i] = p.Value
	}
	return out
}

// queueIn queues one loop.in for REMOTE idx of deviceID.
func (s *Service) queueIn(ctx context.Context, tx pgx.Tx, orgID, deviceID string, idx int, v int32, ok int, by string) error {
	raw, err := json.Marshal(map[string]any{"i": idx, "v": v, "ok": ok})
	if err != nil {
		return err
	}
	_, err = s.cmds.CreateLoopIn(ctx, tx, orgID, deviceID, raw, by)
	if errors.Is(err, commands.ErrFeatureAbsent) {
		// The subscriber's build has no loop feature, so it cannot read a REMOTE. Skip it: the
		// hello's transaction and the other subscribers still go through.
		slog.DebugContext(ctx, "loops: skip loop.in, the device has no loop feature", "device", deviceID, "remote", idx)
		return nil
	}
	return err
}

// Hello records the loop a device reported at hello and returns desired.loop: nil when the
// server holds no loop or the device runs VM firmware. It then sends each REMOTE its source's value.
func (s *Service) Hello(ctx context.Context, orgID, deviceID string, h *msg.LoopHello) (*msg.LoopDesired, error) {
	if s == nil || h == nil {
		return nil, nil
	}
	state, r := h.State, h.R
	if h.Mode != "" || h.St != "" {
		state, r = StateLegacy, ""
	}
	var des *msg.LoopDesired
	err := store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		l, err := scanLoop(tx.QueryRow(ctx, `UPDATE loops SET reported_id = $3, reported_state = $4, reported_r = $5
			WHERE device_id = $1 AND org_id = $2 RETURNING `+loopCols, deviceID, orgID, h.ID, state, r))
		if errors.Is(err, pgx.ErrNoRows) {
			if state == msg.LoopRun { // the server's copy was deleted
				des = &msg.LoopDesired{Run: false}
			}
			return nil
		}
		if err != nil {
			return err
		}
		if state != StateLegacy {
			des = &msg.LoopDesired{Run: l.Run, Params: values(l.Params)}
		}
		return s.sendSources(ctx, tx, orgID, deviceID)
	})
	if err != nil {
		return nil, fmt.Errorf("loops: hello: %w", err)
	}
	s.Live.Publish(orgID, live.Event{Type: live.TypeLoop, DeviceID: deviceID, Data: live.LoopStatus{ID: h.ID, State: state, R: r}})
	return des, nil
}

// Relay handles one event of deviceID after the gateway stored it (docs/loop.md): it sends a source value to every subscriber, or records a fault.
func (s *Service) Relay(ctx context.Context, orgID, deviceID string, ev msg.Event) error {
	if s == nil {
		return nil
	}
	switch ev.K {
	case "loop_fault":
		return s.fault(ctx, orgID, deviceID, ev)
	case "loop":
		if ev.N == nil {
			return nil
		}
		n := strconv.Itoa(*ev.N)
		return s.fanOut(ctx, orgID, deviceID, int32(ev.V), 1, func(tx pgx.Tx) (pgx.Rows, error) {
			if _, err := tx.Exec(ctx, `UPDATE loops SET emitted = emitted || jsonb_build_object($2::text, $3::int)
				WHERE device_id = $1`, deviceID, n, ev.V); err != nil {
				return nil, err
			}
			return tx.Query(ctx, `SELECT l.dst_device, l.remote_idx FROM loop_links l JOIN loops e ON e.device_id = l.src_device
				WHERE l.src_device = $1 AND l.src_kind = 'emit' AND e.slots ->> l.src_ref = $2`, deviceID, n)
		})
	default: // a pin event
		return s.fanOut(ctx, orgID, deviceID, int32(ev.V), 1, func(tx pgx.Tx) (pgx.Rows, error) {
			return tx.Query(ctx, `SELECT dst_device, remote_idx FROM loop_links
				WHERE src_device = $1 AND src_kind = 'pin' AND src_ref = $2`, deviceID, strconv.Itoa(ev.P))
		})
	}
}

// Unlink tells every subscriber of deviceID that its values are no longer
// fresh: the device dropped.
func (s *Service) Unlink(ctx context.Context, orgID, deviceID string) error {
	if s == nil {
		return nil
	}
	return s.fanOut(ctx, orgID, deviceID, 0, 0, func(tx pgx.Tx) (pgx.Rows, error) {
		return tx.Query(ctx, `SELECT dst_device, remote_idx FROM loop_links WHERE src_device = $1`, deviceID)
	})
}

// fanOut queues loop.in {v, ok} to each (dst_device, remote_idx) that subs
// selects. The server adds no limit: each hop is bounded by the source
// device's events.max_rate and the gateway's per-device message rate.
func (s *Service) fanOut(ctx context.Context, orgID, src string, v int32, ok int, subs func(pgx.Tx) (pgx.Rows, error)) error {
	err := store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		rows, err := subs(tx)
		if err != nil {
			return err
		}
		type sub struct {
			dev string
			idx int
		}
		list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (sub, error) {
			var x sub
			return x, r.Scan(&x.dev, &x.idx)
		})
		if err != nil {
			return err
		}
		for _, x := range list {
			if err := s.queueIn(ctx, tx, orgID, x.dev, x.idx, v, ok, "loop:"+src); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("loops: relay from %s: %w", src, err)
	}
	return nil
}

// onAck folds an ok loop.run or loop.stop ack into reported_state (protocol §4), in the ack's
// transaction. The returned func publishes it after the commit.
func (s *Service) onAck(ctx context.Context, tx pgx.Tx, c commands.Command) (func(), error) {
	if c.Status != msg.StatusOK || (c.Name != "loop.run" && c.Name != "loop.stop") {
		return nil, nil
	}
	state := msg.LoopStop
	if c.Name == "loop.run" {
		state = msg.LoopRun
	}
	ls := live.LoopStatus{State: state}
	err := tx.QueryRow(ctx, `UPDATE loops SET reported_state = $2, reported_r = '' WHERE device_id = $1
		AND reported_state <> 'legacy' RETURNING reported_id`, c.DeviceID, state).Scan(&ls.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil // deleted, or VM firmware
	}
	if err != nil {
		return nil, err
	}
	return func() { s.Live.Publish(c.OrgID, live.Event{Type: live.TypeLoop, DeviceID: c.DeviceID, Data: ls}) }, nil
}

// RefreshPins sends the subscribers of deviceID its pins' reported values
// with ok 1. It runs when the device's state arrives, so a source that
// reconnects without a value change still refreshes them.
func (s *Service) RefreshPins(ctx context.Context, orgID, deviceID string) error {
	return s.refresh(ctx, orgID, deviceID, `SELECT l.dst_device, l.remote_idx, p.reported_value
		FROM loop_links l JOIN pins p ON p.device_id = l.src_device AND p.pin::text = l.src_ref
		WHERE l.src_device = $1 AND l.src_kind = 'pin' AND p.reported_value IS NOT NULL`)
}

// RefreshEmitted sends the subscribers of deviceID its stored emitted values
// with ok 1. It runs at the device's hello: the last known value beats the
// fallback, and the source's loop overwrites it on its next change.
func (s *Service) RefreshEmitted(ctx context.Context, orgID, deviceID string) error {
	return s.refresh(ctx, orgID, deviceID, `SELECT l.dst_device, l.remote_idx, (e.emitted ->> (e.slots ->> l.src_ref))::int
		FROM loop_links l JOIN loops e ON e.device_id = l.src_device
		WHERE l.src_device = $1 AND l.src_kind = 'emit' AND e.emitted ->> (e.slots ->> l.src_ref) IS NOT NULL`)
}

// refresh queues one loop.in {v, ok: 1} per row of q: (dst_device, remote_idx, v).
func (s *Service) refresh(ctx context.Context, orgID, deviceID, q string) error {
	if s == nil {
		return nil
	}
	err := store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, q, deviceID)
		if err != nil {
			return err
		}
		type sub struct {
			dev string
			idx int
			v   int32
		}
		list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (sub, error) {
			var x sub
			return x, r.Scan(&x.dev, &x.idx, &x.v)
		})
		if err != nil {
			return err
		}
		for _, x := range list {
			if err := s.queueIn(ctx, tx, orgID, x.dev, x.idx, x.v, 1, "loop:"+deviceID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("loops: refresh from %s: %w", deviceID, err)
	}
	return nil
}

// fault records a loop_fault: reported_state, an alert, a live event. A device
// without a server copy still raises the alert.
func (s *Service) fault(ctx context.Context, orgID, deviceID string, ev msg.Event) error {
	r := ev.R
	if r != "budget" && r != "assert" { // device text never reaches Subject
		r = ""
	}
	ls := live.LoopStatus{State: msg.LoopFault, R: r}
	err := store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `UPDATE loops SET reported_state = 'fault', reported_r = $2 WHERE device_id = $1
			RETURNING reported_id`, deviceID, r).Scan(&ls.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	})
	if err != nil {
		return fmt.Errorf("loops: fault: %w", err)
	}
	if err := s.Alerts.Raise(ctx, orgID, alerts.Alert{DeviceID: deviceID, Kind: alerts.KindLoopFault, Subject: r, Message: "loop fault: " + r}); err != nil {
		return err
	}
	s.Live.Publish(orgID, live.Event{Type: live.TypeLoop, DeviceID: deviceID, Data: ls})
	return nil
}

// sendSources queues one loop.in per REMOTE link of deviceID with its
// source's current value. ok is 0 while the source is offline or has never
// reported the value.
func (s *Service) sendSources(ctx context.Context, tx pgx.Tx, orgID, deviceID string) error {
	rows, err := tx.Query(ctx, `SELECT l.remote_idx,
			CASE WHEN l.src_kind = 'pin' THEN p.reported_value ELSE (e.emitted ->> (e.slots ->> l.src_ref))::int END,
			d.online
		FROM loop_links l
		JOIN devices d ON d.id = l.src_device
		LEFT JOIN pins p ON l.src_kind = 'pin' AND p.device_id = l.src_device AND p.pin::text = l.src_ref
		LEFT JOIN loops e ON l.src_kind = 'emit' AND e.device_id = l.src_device
		WHERE l.dst_device = $1 ORDER BY l.remote_idx`, deviceID)
	if err != nil {
		return err
	}
	type src struct {
		idx    int
		v      *int32
		online bool
	}
	srcs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (src, error) {
		var x src
		return x, r.Scan(&x.idx, &x.v, &x.online)
	})
	if err != nil {
		return err
	}
	for _, x := range srcs {
		v, ok := int32(0), 0
		if x.v != nil && x.online {
			v, ok = *x.v, 1
		}
		if err := s.queueIn(ctx, tx, orgID, deviceID, x.idx, v, ok, helloBy); err != nil {
			return err
		}
	}
	return nil
}
