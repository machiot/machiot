package panels

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// MaxWidgets caps a panel; the 256 KiB body limit is the other bound.
const MaxWidgets = 100

// MaxFollow caps the distinct devices one panel streams telemetry from; the live socket refuses more.
const MaxFollow = 32

var idRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)

// Error is one problem in a doc, naming the widget it is on.
type Error struct {
	Widget  string `json:"widget,omitempty"`
	Message string `json:"message"`
}

// Errors are every problem Validate found.
type Errors []Error

func (e Errors) Error() string {
	s := make([]string, len(e))
	for i, x := range e {
		s[i] = x.Widget + ": " + x.Message
	}
	return "invalid panel: " + strings.Join(s, "; ")
}

// Validate checks d against the widget registry. Device ownership is the service's job.
func Validate(d Doc) Errors {
	var errs Errors
	if len(d.Widgets) > MaxWidgets {
		return Errors{{Message: fmt.Sprintf("a panel holds at most %d widgets", MaxWidgets)}}
	}
	seen := map[string]bool{}
	follow := map[string]bool{} // devices with a telemetry target
	for _, w := range d.Widgets {
		bad := func(format string, a ...any) {
			errs = append(errs, Error{Widget: w.ID, Message: fmt.Sprintf(format, a...)})
		}
		if !idRe.MatchString(w.ID) {
			bad("id must be 1 to 32 letters, digits, - or _")
		} else if seen[w.ID] {
			bad("duplicate id")
		}
		seen[w.ID] = true
		spec, ok := Registry[w.Type]
		if !ok {
			bad("unknown widget type %q", w.Type)
			continue
		}
		if utf8.RuneCountInString(w.Title) > 64 {
			bad("title is longer than 64 characters")
		}
		l := w.Layout
		// Compare without adding: x+w overflows for huge ints.
		if l.X < 0 || l.Y < 0 || l.W > Cols || l.X > Cols-l.W {
			bad("layout must stay within %d columns", Cols)
		}
		if l.H > MaxRows || l.Y > MaxRows-l.H {
			bad("layout must stay within %d rows", MaxRows)
		}
		if l.W < spec.MinSize[0] || l.H < spec.MinSize[1] {
			bad("%s must be at least %d×%d", w.Type, spec.MinSize[0], spec.MinSize[1])
		}
		if spec.Max == 0 && len(w.Targets) > 0 {
			bad("%s takes no targets", w.Type)
			continue
		}
		if len(w.Targets) < spec.Min || len(w.Targets) > spec.Max {
			bad("%s takes %d to %d targets", w.Type, spec.Min, spec.Max)
		}
		for i, t := range w.Targets {
			src := t.Sources()
			switch {
			case t.Device == "":
				bad("target %d has no device", i+1)
			case len(src) != 1:
				bad("target %d must have exactly one source", i+1)
			case !slices.Contains(spec.Sources, src[0]):
				bad("%s takes %s, not %s", w.Type, strings.Join(spec.Sources, ", "), src[0])
			case t.Pin != nil && *t.Pin < 0:
				bad("target %d: pin must not be negative", i+1)
			case w.Type != "button" && (t.Value != nil || t.PWM):
				bad("target %d: only a button sends a fixed value", i+1)
			case t.PWM && src[0] != "pin":
				bad("target %d: pwm needs a pin source", i+1)
			case w.Type == "button" && t.Value == nil:
				bad("target %d needs a value to send", i+1)
			// pin.write takes 0 or 1 and pwm.set a duty of 0..1000; a param keeps its own range.
			case w.Type == "button" && src[0] == "pin" && !t.PWM && *t.Value != 0 && *t.Value != 1:
				bad("target %d: a pin button sends 0 or 1", i+1)
			case w.Type == "button" && src[0] == "pin" && t.PWM && (*t.Value < 0 || *t.Value > 1000):
				bad("target %d: a pwm button sends 0 to 1000", i+1)
			}
			if t.Telemetry != "" && t.Device != "" && !follow[t.Device] {
				follow[t.Device] = true
				if len(follow) == MaxFollow+1 {
					bad("telemetry from at most %d devices per panel", MaxFollow)
				}
			}
		}
	}
	return errs
}
