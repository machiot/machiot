package loops

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/machiot/machiot/loopfmt"
	"github.com/machiot/machiot/profiles"
	"github.com/machiot/machiot/server/internal/alerts"
	"github.com/machiot/machiot/server/internal/audit"
	"github.com/machiot/machiot/server/internal/commands"
	"github.com/machiot/machiot/server/internal/live"
	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/pins"
	"github.com/machiot/machiot/server/internal/store"
)

var (
	ErrNotFound     = errors.New("device or loop not found")
	ErrUnknownParam = errors.New("no such loop parameter")
	ErrUnknownInput = errors.New("the loop reads no such input pin")
	ErrOutOfRange   = errors.New("value is outside the parameter's range")
)

// StateLegacy is the reported state of a device that runs VM firmware: redeploy needed.
const StateLegacy = "legacy" // hello came from VM firmware: redeploy needed

// Value is one PARAM node's bounds and current value. A loop's Values are in
// PARAM order, so a Value's index is its loop.param index.
type Value struct {
	Name    string `json:"name"`
	Value   int32  `json:"value"`
	Default int32  `json:"default"`
	Min     int32  `json:"min"`
	Max     int32  `json:"max"`
}

// Loop is a device's saved loop. Run is the desired state; Reported* is what
// the device said in its last hello or ack.
type Loop struct {
	DeviceID      string
	Graph         json.RawMessage
	Run           bool // desired: run or stop
	Params        []Value
	Slots         map[string]int // graph id → slot: event n; an unnamed emit's telemetry key loop.<slot>
	SourceID      string         // %08x of the generated source with its tunable params blank, as hello.loop.id
	Tune          []loopfmt.Tune // the tunable params: loop.tune changes them on a device running SourceID
	FirmwareID    *string        // the image last deployed from this graph; nil: edited since
	ReportedID    string
	ReportedState string // run, stop, fault, legacy; "" before the first hello
	ReportedR     string // the fault reason
	UpdatedBy     string
	UpdatedAt     time.Time
	Warnings      Errors // from the save that returned it; not stored
}

const loopCols = `device_id, graph::text, desired_run, params::text, slots::text, source_id, firmware_id,
	reported_id, reported_state, reported_r, updated_by, updated_at, tune::text`

func scanLoop(row pgx.Row) (Loop, error) {
	var l Loop
	var graph, params, slots, tune string
	if err := row.Scan(&l.DeviceID, &graph, &l.Run, &params, &slots, &l.SourceID, &l.FirmwareID,
		&l.ReportedID, &l.ReportedState, &l.ReportedR, &l.UpdatedBy, &l.UpdatedAt, &tune); err != nil {
		return Loop{}, err
	}
	if err := json.Unmarshal([]byte(tune), &l.Tune); err != nil {
		return Loop{}, err
	}
	var b bytes.Buffer
	if json.Compact(&b, []byte(graph)) == nil { // jsonb text output has spaces
		graph = b.String()
	}
	l.Graph = json.RawMessage(graph)
	l.Params = []Value{}
	l.Slots = map[string]int{}
	if err := json.Unmarshal([]byte(params), &l.Params); err != nil {
		return Loop{}, err
	}
	return l, json.Unmarshal([]byte(slots), &l.Slots)
}

// Service stores each device's loop and queues the loop.* commands that carry
// it to the device.
type Service struct {
	pool *pgxpool.Pool
	cmds *commands.Service
	// Audit receives every write; nil records nothing.
	Audit *audit.Log
	Live  *live.Hub // set by the app; nil publishes nothing
	// Alerts receives loop faults; nil raises nothing.
	Alerts *alerts.Service // set by the app; nil raises nothing
}

func NewService(pool *pgxpool.Pool, cmds *commands.Service) *Service {
	s := &Service{pool: pool, cmds: cmds}
	cmds.OnAck = s.onAck
	return s
}

// Get returns the device's loop, ErrNotFound when it has none.
func (s *Service) Get(ctx context.Context, orgID, deviceID string) (Loop, error) {
	var l Loop
	err := store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		var err error
		l, err = scanLoop(tx.QueryRow(ctx, `SELECT `+loopCols+` FROM loops WHERE device_id = $1 AND org_id = $2`, deviceID, orgID))
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return err
	})
	if err != nil {
		return Loop{}, fmt.Errorf("loops: get: %w", err)
	}
	return l, nil
}

// Check compiles g for the device without storing anything (?dry_run=1).
func (s *Service) Check(ctx context.Context, orgID, deviceID string, g Graph) (Compiled, error) {
	var c Compiled
	err := store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		var err error
		c, err = compileFor(ctx, tx, orgID, deviceID, g)
		return err
	})
	if err != nil {
		return Compiled{}, fmt.Errorf("loops: check: %w", err)
	}
	return c, nil
}

// Save compiles g for the device's board and stores it with its links. A change of shape reaches the
// device in firmware; a change of tunable params alone (docs/loop.md, Tuning) keeps the source id, and
// a device running that build gets loop.tune now. A bad graph returns Errors and stores
// nothing. firmware_id is kept only when the source id is unchanged.
func (s *Service) Save(ctx context.Context, orgID, deviceID string, g Graph, by string) (Loop, error) {
	graph, err := json.Marshal(g)
	if err != nil {
		return Loop{}, fmt.Errorf("loops: save: %w", err)
	}
	var l Loop
	err = store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		// The device row serialises Save with turning the bus off (pins changeBus): one sees the other's result.
		if _, err := tx.Exec(ctx, `SELECT 1 FROM devices WHERE id = $1 FOR UPDATE`, deviceID); err != nil {
			return err
		}
		c, err := compileFor(ctx, tx, orgID, deviceID, g)
		if err != nil {
			return err
		}
		old, err := storedParams(ctx, tx, deviceID)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
		vals := keep(c.Params, old)
		var oldTune string
		if err := tx.QueryRow(ctx, `SELECT tune::text FROM loops WHERE device_id = $1`, deviceID).Scan(&oldTune); err != nil &&
			!errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		tune, err := json.Marshal(c.Tune)
		if err != nil {
			return err
		}
		params, err := json.Marshal(vals)
		if err != nil {
			return err
		}
		slots, err := json.Marshal(c.Slots)
		if err != nil {
			return err
		}
		l, err = scanLoop(tx.QueryRow(ctx, `INSERT INTO loops (device_id, org_id, graph, params, slots, source_id, pins, updated_by, i2c, tune)
			VALUES ($1, $2, $3::jsonb, $4::jsonb, $5::jsonb, $6, $7, $8, $9, $10::jsonb)
			ON CONFLICT (device_id) DO UPDATE SET graph = excluded.graph, params = excluded.params, slots = excluded.slots,
				firmware_id = CASE WHEN loops.source_id = excluded.source_id THEN loops.firmware_id END,
				emitted = CASE WHEN loops.source_id = excluded.source_id THEN loops.emitted ELSE '{}' END,
				source_id = excluded.source_id, pins = excluded.pins, updated_by = excluded.updated_by, i2c = excluded.i2c,
				tune = excluded.tune, updated_at = now()
			RETURNING `+loopCols, deviceID, orgID, string(graph), string(params), string(slots),
			fmt.Sprintf("%08x", c.SourceID), PinsOf(c.Nodes), by, loopfmt.UsesI2C(c.Nodes), string(tune)))
		if err != nil {
			return err
		}
		l.Warnings = c.Warnings
		var was bytes.Buffer
		if l.ReportedID == l.SourceID && l.ReportedState != StateLegacy &&
			(json.Compact(&was, []byte(oldTune)) != nil || was.String() != string(tune)) {
			// The device runs this build: retune it now. Hello resends it on every connection.
			if err := s.queue(ctx, tx, orgID, deviceID, "loop.tune", tuneOf(l), by); err != nil &&
				!errors.Is(err, commands.ErrFeatureAbsent) {
				return err
			}
		}
		return link(ctx, tx, orgID, deviceID, c.Remotes)
	})
	if err != nil {
		return Loop{}, fmt.Errorf("loops: save: %w", err)
	}
	s.Audit.Record(ctx, audit.Event{OrgID: orgID, Kind: audit.LoopSaved, SubjectID: deviceID, Detail: l.SourceID})
	return l, nil
}

// PinsOf lists the pins the loop's pin nodes use, ascending.
func PinsOf(nodes []loopfmt.Node) []int32 {
	var out []int32
	for _, nd := range nodes {
		if loopfmt.PinMode(nd) != "" && !slices.Contains(out, int32(nd.P[0])) {
			out = append(out, int32(nd.P[0]))
		}
	}
	slices.Sort(out)
	if out == nil {
		out = []int32{}
	}
	return out
}

// compileFor compiles g for an active device of orgID, then checks every
// REMOTE source is a device of orgID. Under RLS a device of another
// organisation is invisible, so it reads as missing.
func compileFor(ctx context.Context, tx pgx.Tx, orgID, deviceID string, g Graph) (Compiled, error) {
	var board string
	err := tx.QueryRow(ctx, `SELECT board_profile FROM devices WHERE id = $1 AND org_id = $2 AND status = 'active'`,
		deviceID, orgID).Scan(&board)
	if errors.Is(err, pgx.ErrNoRows) {
		return Compiled{}, ErrNotFound
	}
	if err != nil {
		return Compiled{}, err
	}
	prof, err := profiles.Load(board)
	if err != nil {
		return Compiled{}, err
	}
	c, err := Compile(g, prof)
	if err != nil {
		return Compiled{}, err
	}
	var errs Errors
	for _, r := range c.Remotes {
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM devices WHERE id = $1 AND org_id = $2)`,
			r.Source.Device, orgID).Scan(&ok); err != nil {
			return Compiled{}, err
		}
		if !ok {
			errs = append(errs, Error{Node: r.Node, Reason: "invalid", Msg: fmt.Sprintf("source device %q not found", r.Source.Device)})
		}
	}
	bus, err := pins.GetBus(ctx, tx, orgID, deviceID)
	if err != nil {
		return Compiled{}, err
	}
	ids := make(map[int]string, len(c.Slots))
	for id, i := range c.Slots {
		ids[i] = id
	}
	if b := bus.Desired; b != nil { // the bus owns its pins (protocol §3.2)
		on := pins.OnBus(c.Nodes, *b)
		for _, i := range slices.Sorted(maps.Keys(on)) { // node order, so the errors are stable
			errs = append(errs, Error{Node: ids[i], Reason: string(msg.ReasonReservedPin),
				Msg: fmt.Sprintf("pin %d is on the I2C bus; turn the bus off or pick another pin", on[i])})
		}
	} else if loopfmt.UsesI2C(c.Nodes) { // the server never turns the bus on itself
		for i, nd := range c.Nodes {
			if nd.Op == loopfmt.OpI2cRd || nd.Op == loopfmt.OpI2cWr || nd.Op == loopfmt.OpI2cDisp {
				errs = append(errs, Error{Node: ids[i], Reason: "bus_off", Msg: "turn the device's I2C bus on first (I2C tab)"})
			}
		}
	}
	if len(c.Remotes) > 0 {
		// Devices that already read deviceID, directly or through others. Its
		// own links are about to be rebuilt, so they do not count.
		rows, err := tx.Query(ctx, `WITH RECURSIVE reach(dev) AS (
				SELECT dst_device FROM loop_links WHERE src_device = $1 AND dst_device <> $1
				UNION
				SELECT l.dst_device FROM loop_links l JOIN reach r ON l.src_device = r.dev WHERE l.dst_device <> $1
			) SELECT dev FROM reach`, deviceID)
		if err != nil {
			return Compiled{}, err
		}
		devs, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return Compiled{}, err
		}
		reach := map[string]bool{deviceID: true}
		for _, d := range devs {
			reach[d] = true
		}
		for _, r := range c.Remotes {
			if reach[r.Source.Device] {
				c.Warnings = append(c.Warnings, Error{Node: r.Node, Reason: "cycle",
					Msg: fmt.Sprintf("device %s already reads this device's loop: a cycle, each hop limited by events.max_rate", r.Source.Device)})
			}
		}
	}
	if len(errs) > 0 {
		return Compiled{}, errs
	}
	return c, nil
}

// StoredSource compiles the device's stored graph inside tx for a loop deploy. ErrNotFound when the
// device has no stored loop. (Named StoredSource: Source is the REMOTE link type.)
func StoredSource(ctx context.Context, tx pgx.Tx, orgID, deviceID string) (Compiled, error) {
	var raw []byte
	err := tx.QueryRow(ctx, `SELECT graph::text FROM loops WHERE device_id = $1 AND org_id = $2`, deviceID, orgID).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return Compiled{}, ErrNotFound
	}
	if err != nil {
		return Compiled{}, err
	}
	g, err := ParseGraph(raw)
	if err != nil {
		return Compiled{}, err
	}
	c, err := compileFor(ctx, tx, orgID, deviceID, g)
	if err != nil {
		return Compiled{}, err
	}
	// A newer server can generate different code from the same graph: store its id, or MarkDeployed
	// never matches and the loop stays "pending deploy" until it is saved again.
	tune, err := json.Marshal(c.Tune)
	if err != nil {
		return Compiled{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE loops SET source_id = $2, tune = $3::jsonb WHERE device_id = $1`,
		deviceID, fmt.Sprintf("%08x", c.SourceID), string(tune)); err != nil {
		return Compiled{}, err
	}
	return c, nil
}

// MarkDeployed records that the device runs the image firmwareID built from the stored graph,
// unless the graph was saved again since (its source_id changed).
func MarkDeployed(ctx context.Context, tx pgx.Tx, deviceID, firmwareID, sourceID string) error {
	_, err := tx.Exec(ctx, `UPDATE loops SET firmware_id = $2 WHERE device_id = $1 AND source_id = $3`,
		deviceID, firmwareID, sourceID)
	return err
}

// storedParams locks the device's loop row and returns its values.
func storedParams(ctx context.Context, tx pgx.Tx, deviceID string) ([]Value, error) {
	var raw string
	err := tx.QueryRow(ctx, `SELECT params::text FROM loops WHERE device_id = $1 FOR UPDATE`, deviceID).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	var out []Value
	return out, json.Unmarshal([]byte(raw), &out)
}

// keep takes each new PARAM's value from the old loop when a PARAM of the same
// name had one inside the new range; otherwise the new default.
func keep(ps []Param, old []Value) []Value {
	out := make([]Value, len(ps))
	for i, p := range ps {
		out[i] = Value{Name: p.Name, Value: p.Default, Default: p.Default, Min: p.Min, Max: p.Max}
		for _, o := range old {
			if o.Name == p.Name && o.Value >= p.Min && o.Value <= p.Max {
				out[i].Value = o.Value
			}
		}
	}
	return out
}

// link replaces the device's loop_links with one row per REMOTE.
func link(ctx context.Context, tx pgx.Tx, orgID, deviceID string, remotes []Remote) error {
	if _, err := tx.Exec(ctx, `DELETE FROM loop_links WHERE dst_device = $1`, deviceID); err != nil {
		return err
	}
	for _, r := range remotes {
		kind, ref := "emit", r.Source.Emit
		if r.Source.Pin != nil {
			kind, ref = "pin", strconv.Itoa(*r.Source.Pin)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO loop_links (org_id, dst_device, remote_idx, src_device, src_kind, src_ref)
			VALUES ($1, $2, $3, $4, $5, $6)`, orgID, deviceID, r.Index, r.Source.Device, kind, ref); err != nil {
			return err
		}
	}
	return nil
}

// queue sends one loop.* command inside tx.
func (s *Service) queue(ctx context.Context, tx pgx.Tx, orgID, deviceID, name string, args any, by string) error {
	raw, err := json.Marshal(args)
	if err != nil {
		return err
	}
	if _, err := s.cmds.CreateLoop(ctx, tx, orgID, deviceID, name, raw, by); errors.Is(err, commands.ErrNotFound) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	return nil
}

// SetRun stores whether the loop should run and queues loop.run or loop.stop. Hello resends it in
// desired.loop.run (protocol §3.2).
func (s *Service) SetRun(ctx context.Context, orgID, deviceID string, run bool, by string) (Loop, error) {
	name, detail := "loop.stop", "stop"
	if run {
		name, detail = "loop.run", "run"
	}
	var l Loop
	err := store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		var err error
		l, err = scanLoop(tx.QueryRow(ctx, `UPDATE loops SET desired_run = $3, updated_by = $4, updated_at = now()
			WHERE device_id = $1 AND org_id = $2 RETURNING `+loopCols, deviceID, orgID, run, by))
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		return s.queue(ctx, tx, orgID, deviceID, name, map[string]any{}, by)
	})
	if err != nil {
		return Loop{}, fmt.Errorf("loops: set run: %w", err)
	}
	s.Audit.Record(ctx, audit.Event{OrgID: orgID, Kind: audit.LoopRunSet, SubjectID: deviceID, Detail: detail})
	return l, nil
}

// SetParam stores one PARAM value and queues loop.param. The value is sent
// again in hello.desired.loop.params on every connection.
func (s *Service) SetParam(ctx context.Context, orgID, deviceID, name string, v int32, by string) (Loop, error) {
	var l Loop
	err := store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		vals, err := storedParams(ctx, tx, deviceID)
		if err != nil {
			return err
		}
		i := -1
		for j, p := range vals {
			if p.Name == name {
				i = j
			}
		}
		if i < 0 {
			return ErrUnknownParam
		}
		if v < vals[i].Min || v > vals[i].Max {
			return fmt.Errorf("%w: %d is not in %d..%d", ErrOutOfRange, v, vals[i].Min, vals[i].Max)
		}
		vals[i].Value = v
		raw, err := json.Marshal(vals)
		if err != nil {
			return err
		}
		if l, err = scanLoop(tx.QueryRow(ctx, `UPDATE loops SET params = $3::jsonb, updated_by = $4, updated_at = now()
			WHERE device_id = $1 AND org_id = $2 RETURNING `+loopCols, deviceID, orgID, string(raw), by)); err != nil {
			return err
		}
		return s.queue(ctx, tx, orgID, deviceID, "loop.param", map[string]any{"i": i, "v": v}, by)
	})
	if err != nil {
		return Loop{}, fmt.Errorf("loops: set param: %w", err)
	}
	s.Audit.Record(ctx, audit.Event{OrgID: orgID, Kind: audit.LoopParamSet, SubjectID: deviceID, Detail: fmt.Sprintf("%s=%d", name, v)})
	// No reported state (the stored one may be older than a device's fault in flight): open panels just refetch the loop.
	s.Live.Publish(orgID, live.Event{Type: live.TypeLoop, DeviceID: deviceID})
	return l, nil
}

// Force queues loop.force: the device reads v on input pin p in place of the hardware, as a
// pressed button would read; v nil hands the pin back. The device forgets it on a loop restart
// or a link loss, so nothing is stored.
func (s *Service) Force(ctx context.Context, orgID, deviceID string, p int32, v *int32, by string) error {
	err := store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		var raw string
		err := tx.QueryRow(ctx, `SELECT graph::text FROM loops WHERE device_id = $1 AND org_id = $2`, deviceID, orgID).Scan(&raw)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		var g Graph
		if err := json.Unmarshal([]byte(raw), &g); err != nil {
			return err
		}
		i := slices.IndexFunc(InputsOf(g), func(in Input) bool { return in.Pin == p })
		if i < 0 {
			return ErrUnknownInput
		}
		args := map[string]any{"p": p}
		if v != nil {
			hi := int32(1)
			if InputsOf(g)[i].Analog {
				hi = 4095
			}
			if *v < 0 || *v > hi {
				return fmt.Errorf("%w: %d is not in 0..%d", ErrOutOfRange, *v, hi)
			}
			args["v"] = *v
		}
		return s.queue(ctx, tx, orgID, deviceID, "loop.force", args, by)
	})
	if err != nil {
		return fmt.Errorf("loops: force: %w", err)
	}
	detail := fmt.Sprintf("%d=released", p)
	if v != nil {
		detail = fmt.Sprintf("%d=%d", p, *v)
	}
	s.Audit.Record(ctx, audit.Event{OrgID: orgID, Kind: audit.LoopInputForced, SubjectID: deviceID, Detail: detail})
	return nil
}

// Delete drops the stored loop and stops the running one; a direct build reflash removes it.
// A revoked device gets no command, but its row still goes.
func (s *Service) Delete(ctx context.Context, orgID, deviceID, by string) error {
	err := store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM loops WHERE device_id = $1 AND org_id = $2`, deviceID, orgID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		// A build without the loop feature has no loop to stop; the row still goes.
		if err := s.queue(ctx, tx, orgID, deviceID, "loop.stop", map[string]any{}, by); err != nil &&
			!errors.Is(err, ErrNotFound) && !errors.Is(err, commands.ErrFeatureAbsent) {
			return err
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("loops: delete: %w", err)
	}
	s.Audit.Record(ctx, audit.Event{OrgID: orgID, Kind: audit.LoopDeleted, SubjectID: deviceID})
	return nil
}

// Desired is hello.desired.loop: whether to run and every PARAM value in PARAM
// order. Nil when the device has no loop or runs VM firmware, so hello leaves the key out.
func (s *Service) Desired(ctx context.Context, orgID, deviceID string) (*msg.LoopDesired, error) {
	l, err := s.Get(ctx, orgID, deviceID)
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if l.ReportedState == StateLegacy {
		return nil, nil
	}
	return desired(l), nil
}

// desired is hello.desired.loop for l: run, the tune when the device runs l's build, the PARAM values.
func desired(l Loop) *msg.LoopDesired {
	d := &msg.LoopDesired{Run: l.Run, Params: values(l.Params)}
	if l.ReportedID == l.SourceID && len(l.Tune) > 0 {
		d.Tune = tuneOf(l)
	}
	return d
}

func tuneOf(l Loop) *msg.LoopTune { return &msg.LoopTune{ID: l.SourceID, T: l.Tune} }
