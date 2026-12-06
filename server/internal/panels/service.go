package panels

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/oklog/ulid/v2"

	"github.com/machiot/machiot/server/internal/audit"
	"github.com/machiot/machiot/server/internal/live"
	"github.com/machiot/machiot/server/internal/store"
)

var (
	ErrNotFound = errors.New("no such panel")
	ErrInvalid  = errors.New("name must be 1 to 64 characters and icon a lowercase icon name")
	ErrBadOrder = errors.New("order must list every panel exactly once")
)

// ConflictError is a save against a version that is no longer current.
type ConflictError struct{ Current int }

func (e *ConflictError) Error() string {
	return fmt.Sprintf("panel changed since you loaded it (now version %d)", e.Current)
}

var iconRe = regexp.MustCompile(`^[a-z0-9-]{0,32}$`)

type Panel struct {
	ID             string    `json:"id"`
	Name           string    `json:"name"`
	Icon           string    `json:"icon"`
	Position       int       `json:"position"`
	Doc            Doc       `json:"doc"`
	Version        int       `json:"version"`
	UpdatedBy      string    `json:"updated_by"`
	UpdatedAt      time.Time `json:"updated_at"`
	Public         bool      `json:"public"`
	PublicControls bool      `json:"public_controls"`
}

type Summary struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Icon           string `json:"icon"`
	Position       int    `json:"position"`
	Public         bool   `json:"public"`
	PublicControls bool   `json:"public_controls"`
}

// Input is a save: the version the editor loaded, or Force to overwrite whatever is there.
type Input struct {
	Name    string
	Icon    string
	Doc     Doc
	Version int
	Force   bool
}

// Event is the live `panel` event's data.
type Event struct {
	ID string `json:"id"`
	Op string `json:"op"` // upsert, delete or order
}

type Service struct {
	pool  *pgxpool.Pool
	Audit *audit.Log // set by the app; nil in tests
	Live  *live.Hub  // set by the app; nil in tests
	// PublicSharing is panels.public_sharing: off, view or full. "" counts as off.
	PublicSharing string
}

func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

const cols = `id, name, icon, position, doc::text, version, updated_by, updated_at,
	share_token IS NOT NULL, share_token IS NOT NULL AND share_controls = 'everyone'`

func scan(row pgx.Row) (Panel, error) {
	var p Panel
	var doc string
	if err := row.Scan(&p.ID, &p.Name, &p.Icon, &p.Position, &doc, &p.Version, &p.UpdatedBy, &p.UpdatedAt, &p.Public, &p.PublicControls); err != nil {
		return Panel{}, err
	}
	if err := json.Unmarshal([]byte(doc), &p.Doc); err != nil {
		return Panel{}, err
	}
	if p.Doc.Widgets == nil {
		p.Doc.Widgets = []Widget{}
	}
	return p, nil
}

func clean(name, icon string) (string, error) {
	name = strings.TrimSpace(name)
	if n := utf8.RuneCountInString(name); n < 1 || n > 64 || !iconRe.MatchString(icon) {
		return "", ErrInvalid
	}
	return name, nil
}

func (s *Service) publish(orgID, id, op string) {
	if s.Live != nil {
		s.Live.Publish(orgID, live.Event{Type: live.TypePanel, Data: Event{ID: id, Op: op}})
	}
}

func (s *Service) List(ctx context.Context, orgID string) ([]Summary, error) {
	out := []Summary{}
	err := store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, name, icon, position, share_token IS NOT NULL,
			share_token IS NOT NULL AND share_controls = 'everyone'
			FROM panels WHERE org_id = $1 ORDER BY position, id`, orgID)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Summary, error) {
			var p Summary
			err := r.Scan(&p.ID, &p.Name, &p.Icon, &p.Position, &p.Public, &p.PublicControls)
			return p, err
		})
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("panels: list: %w", err)
	}
	for i := range out {
		out[i].Public, out[i].PublicControls = s.effective(out[i].Public, out[i].PublicControls)
	}
	return out, nil
}

func (s *Service) Get(ctx context.Context, orgID, id string) (Panel, error) {
	var p Panel
	err := store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		var err error
		p, err = scan(tx.QueryRow(ctx, `SELECT `+cols+` FROM panels WHERE id = $1 AND org_id = $2`, id, orgID))
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return err
	})
	if err != nil {
		return Panel{}, fmt.Errorf("panels: get: %w", err)
	}
	p.Public, p.PublicControls = s.effective(p.Public, p.PublicControls)
	return p, nil
}

// effective is what the badges show: a link the cap switches off, or controls it cuts to
// view only, are not public.
func (s *Service) effective(public, controls bool) (bool, bool) {
	return public && s.cap() != CapOff, controls && s.cap() == CapFull
}

func (s *Service) Create(ctx context.Context, orgID, actor, name, icon string) (Panel, error) {
	name, err := clean(name, icon)
	if err != nil {
		return Panel{}, err
	}
	var p Panel
	err = store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		var err error
		p, err = scan(tx.QueryRow(ctx, `INSERT INTO panels (id, org_id, name, icon, doc, updated_by, position)
			VALUES ($1, $2, $3, $4, '{"widgets":[]}', $5,
				(SELECT coalesce(max(position) + 1, 0) FROM panels WHERE org_id = $2))
			RETURNING `+cols, ulid.Make().String(), orgID, name, icon, actor))
		return err
	})
	if err != nil {
		return Panel{}, fmt.Errorf("panels: create: %w", err)
	}
	s.Audit.Record(ctx, audit.Event{OrgID: orgID, Kind: audit.PanelCreated, SubjectID: p.ID, Detail: p.Name})
	s.publish(orgID, p.ID, "upsert")
	return p, nil
}

// Save replaces the panel's name, icon and doc. Targets must be devices of the
// organisation, or devices the stored doc already names (since deleted ones stay, unusable).
func (s *Service) Save(ctx context.Context, orgID, actor, id string, in Input) (Panel, error) {
	name, err := clean(in.Name, in.Icon)
	if err != nil {
		return Panel{}, err
	}
	if errs := Validate(in.Doc); len(errs) > 0 {
		return Panel{}, errs
	}
	if in.Doc.Widgets == nil {
		in.Doc.Widgets = []Widget{}
	}
	body, err := json.Marshal(in.Doc)
	if err != nil {
		return Panel{}, err
	}
	var p Panel
	hid := false
	err = store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		cur, err := scan(tx.QueryRow(ctx, `SELECT `+cols+` FROM panels WHERE id = $1 AND org_id = $2 FOR UPDATE`, id, orgID))
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if !in.Force && in.Version != cur.Version {
			return &ConflictError{Current: cur.Version}
		}
		errs, err := s.checkDevices(ctx, tx, in.Doc, Devices(cur.Doc))
		if err != nil {
			return err
		}
		if len(errs) > 0 {
			return errs
		}
		// Public controls were confirmed by an admin for the targets they listed. Any operator may save the doc,
		// so a save that changes what the controls do hides them again until an admin re-confirms.
		if controlsOf(cur.Doc) != controlsOf(in.Doc) {
			tag, err := tx.Exec(ctx, `UPDATE panels SET share_controls = 'hidden' WHERE id = $1 AND org_id = $2 AND share_controls <> 'hidden'`, id, orgID)
			if err != nil {
				return err
			}
			hid = tag.RowsAffected() > 0
		}
		p, err = scan(tx.QueryRow(ctx, `UPDATE panels SET name = $3, icon = $4, doc = $5::jsonb,
			version = version + 1, updated_by = $6, updated_at = now()
			WHERE id = $1 AND org_id = $2 RETURNING `+cols, id, orgID, name, in.Icon, string(body), actor))
		return err
	})
	if err != nil {
		var errs Errors
		var c *ConflictError
		if errors.As(err, &errs) || errors.As(err, &c) || errors.Is(err, ErrNotFound) {
			return Panel{}, err
		}
		return Panel{}, fmt.Errorf("panels: save: %w", err)
	}
	s.Audit.Record(ctx, audit.Event{OrgID: orgID, Kind: audit.PanelSaved, SubjectID: id, Detail: fmt.Sprintf("v%d", p.Version)})
	if hid {
		s.Audit.Record(ctx, audit.Event{OrgID: orgID, Kind: audit.PanelSharingSet, SubjectID: id, Detail: "controls hidden: control widgets changed"})
	}
	s.publish(orgID, id, "upsert")
	return p, nil
}

// controlsOf is what d's control widgets do: type, targets and options by widget id, but not title or place.
// Options go through any so jsonb's key order does not count as a change.
func controlsOf(d Doc) string {
	type control struct {
		ID, Type string
		Targets  []Target
		Options  any
	}
	var cs []control
	for _, w := range d.Widgets {
		if Registry[w.Type].Kind != "control" {
			continue
		}
		c := control{ID: w.ID, Type: w.Type, Targets: w.Targets}
		if len(w.Options) > 0 {
			_ = json.Unmarshal(w.Options, &c.Options)
		}
		cs = append(cs, c)
	}
	slices.SortFunc(cs, func(a, b control) int { return strings.Compare(a.ID, b.ID) })
	b, _ := json.Marshal(cs)
	return string(b)
}

// checkDevices names every widget whose target is neither an org device nor already on the panel.
func (s *Service) checkDevices(ctx context.Context, tx pgx.Tx, d Doc, kept []string) (Errors, error) {
	want := Devices(d)
	if len(want) == 0 {
		return nil, nil
	}
	rows, err := tx.Query(ctx, `SELECT id FROM devices WHERE id = ANY($1)`, want)
	if err != nil {
		return nil, fmt.Errorf("check devices: %w", err)
	}
	known, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("check devices: %w", err)
	}
	known = append(known, kept...)
	var errs Errors
	for _, w := range d.Widgets {
		for _, t := range w.Targets {
			if !slices.Contains(known, t.Device) {
				errs = append(errs, Error{Widget: w.ID, Message: fmt.Sprintf("no device %q in this organisation", t.Device)})
				break
			}
		}
	}
	return errs, nil
}

func (s *Service) Delete(ctx context.Context, orgID, id string) error {
	err := store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM panels WHERE id = $1 AND org_id = $2`, id, orgID)
		if err == nil && tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return err
	})
	if errors.Is(err, ErrNotFound) {
		return err
	}
	if err != nil {
		return fmt.Errorf("panels: delete: %w", err)
	}
	s.Audit.Record(ctx, audit.Event{OrgID: orgID, Kind: audit.PanelDeleted, SubjectID: id})
	s.publish(orgID, id, "delete")
	return nil
}

// Order sets sidebar positions; ids must be every panel of the organisation once.
func (s *Service) Order(ctx context.Context, orgID string, ids []string) error {
	err := store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id FROM panels WHERE org_id = $1 FOR UPDATE`, orgID)
		if err != nil {
			return err
		}
		have, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		got := slices.Clone(ids)
		slices.Sort(have)
		slices.Sort(got)
		if got = slices.Compact(got); len(got) != len(ids) || !slices.Equal(have, got) {
			return ErrBadOrder
		}
		_, err = tx.Exec(ctx, `UPDATE panels SET position = o.n - 1
			FROM unnest($1::text[]) WITH ORDINALITY AS o(id, n) WHERE panels.id = o.id AND panels.org_id = $2`, ids, orgID)
		return err
	})
	if errors.Is(err, ErrBadOrder) {
		return err
	}
	if err != nil {
		return fmt.Errorf("panels: order: %w", err)
	}
	s.Audit.Record(ctx, audit.Event{OrgID: orgID, Kind: audit.PanelsOrdered})
	s.publish(orgID, "", "order")
	return nil
}
