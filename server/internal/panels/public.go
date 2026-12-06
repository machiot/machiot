package panels

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/machiot/machiot/server/internal/store"
)

// Shared is a panel as its public link serves it. Display and Controls are the levels
// actually served: Hidden where the cap forbids the stored level or a password level has no password.
type Shared struct {
	ID, OrgID, Name   string
	Display, Controls string
	PwHash            string
	Epoch             int
	Doc               Doc
}

// ByToken finds the panel behind a public link. It returns ErrNotFound when there is none
// or nothing on it is served. The org lookup is the one query on panels outside an org context.
func (s *Service) ByToken(ctx context.Context, token string) (Shared, error) {
	var sh Shared
	if token == "" {
		return sh, ErrNotFound
	}
	err := store.System(ctx, s.pool, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT org_id FROM panels WHERE share_token = $1`, token).Scan(&sh.OrgID)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Shared{}, ErrNotFound
	}
	if err != nil {
		return Shared{}, fmt.Errorf("panels: by token: %w", err)
	}
	var doc string
	err = store.InOrg(ctx, s.pool, sh.OrgID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT id, name, share_display, share_controls, share_pw_hash, share_epoch, doc::text
			FROM panels WHERE share_token = $1 AND org_id = $2`, token, sh.OrgID).
			Scan(&sh.ID, &sh.Name, &sh.Display, &sh.Controls, &sh.PwHash, &sh.Epoch, &doc)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Shared{}, ErrNotFound // regenerated between the two queries
	}
	if err != nil {
		return Shared{}, fmt.Errorf("panels: by token: %w", err)
	}
	if err := json.Unmarshal([]byte(doc), &sh.Doc); err != nil {
		return Shared{}, fmt.Errorf("panels: by token: %w", err)
	}
	sh.Display = effective(s.cap(), sh.Display, sh.PwHash != "", false)
	sh.Controls = effective(s.cap(), sh.Controls, sh.PwHash != "", true)
	if sh.Display == Hidden && sh.Controls == Hidden {
		return Shared{}, ErrNotFound
	}
	return sh, nil
}

// effective is the level served: Hidden when the cap forbids it, or when it needs a password that is not set.
func effective(cap, level string, hasPw, controls bool) string {
	if !allowed(cap, level, controls) || (level == Password && !hasPw) {
		return Hidden
	}
	return level
}

// level is w's sharing level: Controls for control widgets, Display for the rest (text included).
// A type this server does not know stays hidden.
func (sh Shared) level(w Widget) string {
	spec, ok := Registry[w.Type]
	switch {
	case !ok:
		return Hidden
	case spec.Kind == "control":
		return sh.Controls
	}
	return sh.Display
}

func visible(level string, unlocked bool) bool {
	return level == Everyone || (level == Password && unlocked)
}

// Locked reports whether a visitor who has not unlocked is missing widgets behind the password.
func (sh Shared) Locked(unlocked bool) bool {
	if unlocked {
		return false
	}
	return slices.ContainsFunc(sh.Doc.Widgets, func(w Widget) bool { return sh.level(w) == Password })
}

// Widgets is what the visitor may see, packed up with no holes.
func (sh Shared) Widgets(unlocked bool) []Widget {
	out := []Widget{}
	for _, w := range sh.Doc.Widgets {
		if visible(sh.level(w), unlocked) {
			out = append(out, w)
		}
	}
	return Pack(out)
}

// Widget is one widget the visitor may see, by id.
func (sh Shared) Widget(unlocked bool, id string) (Widget, bool) {
	ws := sh.Widgets(unlocked)
	i := slices.IndexFunc(ws, func(w Widget) bool { return w.ID == id })
	if i < 0 {
		return Widget{}, false
	}
	return ws[i], true
}

// Pack moves each widget up, in row order, until it would overlap one placed before it.
func Pack(ws []Widget) []Widget {
	ws = slices.Clone(ws)
	slices.SortStableFunc(ws, func(a, b Widget) int {
		return cmp.Or(cmp.Compare(a.Layout.Y, b.Layout.Y), cmp.Compare(a.Layout.X, b.Layout.X))
	})
	for i := range ws {
		for ws[i].Layout.Y > 0 {
			up := ws[i].Layout
			up.Y--
			if slices.ContainsFunc(ws[:i], func(o Widget) bool { return collides(up, o.Layout) }) {
				break
			}
			ws[i].Layout = up
		}
	}
	return ws
}

func collides(a, b Layout) bool {
	return a.X < b.X+b.W && b.X < a.X+a.W && a.Y < b.Y+b.H && b.Y < a.Y+a.H
}

// Ref is the opaque name of w's i-th target on the public page and its live socket.
func Ref(w Widget, i int) string { return fmt.Sprintf("%s.%d", w.ID, i) }

// PublicTarget is a target as a visitor sees it: no device.
type PublicTarget struct {
	Ref   string `json:"ref"`
	Label string `json:"label"`
	Kind  string `json:"kind"` // pin, telemetry, presence, loop or param
}

// PublicWidget is a widget as a visitor sees it. Min and Max are a slider's or number input's range.
type PublicWidget struct {
	ID      string          `json:"id"`
	Type    string          `json:"type"`
	Title   string          `json:"title"`
	Layout  Layout          `json:"layout"`
	Options json.RawMessage `json:"options,omitempty"`
	Targets []PublicTarget  `json:"targets"`
	Min     *int64          `json:"min,omitempty"`
	Max     *int64          `json:"max,omitempty"`
}

// Public is ws with targets replaced by refs and labels. A widget over several devices
// names them Device 1, Device 2 in order of first use, so labels stay apart without names.
func Public(ws []Widget) []PublicWidget {
	out := make([]PublicWidget, 0, len(ws))
	for _, w := range ws {
		var devs []string
		for _, t := range w.Targets {
			if !slices.Contains(devs, t.Device) {
				devs = append(devs, t.Device)
			}
		}
		pw := PublicWidget{ID: w.ID, Type: w.Type, Title: w.Title, Layout: w.Layout, Options: w.Options, Targets: []PublicTarget{}}
		for i, t := range w.Targets {
			l := label(t)
			if len(devs) > 1 {
				l = fmt.Sprintf("Device %d · %s", slices.Index(devs, t.Device)+1, l)
			}
			pw.Targets = append(pw.Targets, PublicTarget{Ref: Ref(w, i), Label: l, Kind: kind(t)})
		}
		out = append(out, pw)
	}
	return out
}

func kind(t Target) string {
	if s := t.Sources(); len(s) > 0 {
		return s[0]
	}
	return ""
}

func label(t Target) string {
	switch kind(t) {
	case "pin":
		if t.PWM {
			return fmt.Sprintf("PWM %d", *t.Pin)
		}
		return fmt.Sprintf("pin %d", *t.Pin)
	case "telemetry":
		return t.Telemetry
	case "param":
		return t.Param
	case "presence":
		return "online"
	}
	return "loop"
}
