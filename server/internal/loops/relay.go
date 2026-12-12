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

const helloBy = "gateway:hello"

func values(ps []Value) []int32 {
	out := make([]int32, len(ps))
	for i, p := range ps {
		out[i] = p.Value
	}
	return out
}

func (s *Service) queueIn(ctx context.Context, tx pgx.Tx, orgID, deviceID string, idx int, v int32, ok int, by string) error {
	raw, err := json.Marshal(map[string]any{"i": idx, "v": v, "ok": ok})
	if err != nil {
		return err
	}
	_, err = s.cmds.CreateLoopIn(ctx, tx, orgID, deviceID, raw, by)
	if errors.Is(err, commands.ErrFeatureAbsent) {
		slog.DebugContext(ctx, "loops: skip loop.in, the device has no loop feature", "device", deviceID, "remote", idx)
		return nil
	}
	return err
}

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
			if state == msg.LoopRun {
				des = &msg.LoopDesired{Run: false}
			}
			return nil
		}
		if err != nil {
			return err
		}
		if state != StateLegacy {
			des = desired(l)
		}
		return s.sendSources(ctx, tx, orgID, deviceID)
	})
	if err != nil {
		return nil, fmt.Errorf("loops: hello: %w", err)
	}
	s.Live.Publish(orgID, live.Event{Type: live.TypeLoop, DeviceID: deviceID, Data: live.LoopStatus{ID: h.ID, State: state, R: r}})
	return des, nil
}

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
	default:
		return s.fanOut(ctx, orgID, deviceID, int32(ev.V), 1, func(tx pgx.Tx) (pgx.Rows, error) {
			return tx.Query(ctx, `SELECT dst_device, remote_idx FROM loop_links
				WHERE src_device = $1 AND src_kind = 'pin' AND src_ref = $2`, deviceID, strconv.Itoa(ev.P))
		})
	}
}

func (s *Service) Unlink(ctx context.Context, orgID, deviceID string) error {
	if s == nil {
		return nil
	}
	return s.fanOut(ctx, orgID, deviceID, 0, 0, func(tx pgx.Tx) (pgx.Rows, error) {
		return tx.Query(ctx, `SELECT dst_device, remote_idx FROM loop_links WHERE src_device = $1`, deviceID)
	})
}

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
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return func() { s.Live.Publish(c.OrgID, live.Event{Type: live.TypeLoop, DeviceID: c.DeviceID, Data: ls}) }, nil
}

func (s *Service) RefreshPins(ctx context.Context, orgID, deviceID string) error {
	return s.refresh(ctx, orgID, deviceID, `SELECT l.dst_device, l.remote_idx, p.reported_value
		FROM loop_links l JOIN pins p ON p.device_id = l.src_device AND p.pin::text = l.src_ref
		WHERE l.src_device = $1 AND l.src_kind = 'pin' AND p.reported_value IS NOT NULL`)
}

func (s *Service) RefreshEmitted(ctx context.Context, orgID, deviceID string) error {
	return s.refresh(ctx, orgID, deviceID, `SELECT l.dst_device, l.remote_idx, (e.emitted ->> (e.slots ->> l.src_ref))::int
		FROM loop_links l JOIN loops e ON e.device_id = l.src_device
		WHERE l.src_device = $1 AND l.src_kind = 'emit' AND e.emitted ->> (e.slots ->> l.src_ref) IS NOT NULL`)
}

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

func (s *Service) fault(ctx context.Context, orgID, deviceID string, ev msg.Event) error {
	r := ev.R
	if r != "budget" && r != "assert" {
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
