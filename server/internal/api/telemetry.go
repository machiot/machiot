package api

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/machiot/machiot/server/internal/devices"
	"github.com/machiot/machiot/server/internal/httpserver"
	"github.com/machiot/machiot/server/internal/telemetry"
)

const (
	maxQueryKeys  = 10
	maxQueryRange = 31 * 24 * time.Hour
)

// deviceOr404 answers 404 for a device the caller's organisation does not
// have; telemetry queries alone would return an empty result instead.
func deviceOr404(w http.ResponseWriter, r *http.Request, d Deps) (org, id string, ok bool) {
	org, id = session(r).User.OrgID, chi.URLParam(r, "id")
	if _, err := d.Devices.Get(r.Context(), org, id); errors.Is(err, devices.ErrNotFound) {
		httpserver.WriteError(w, http.StatusNotFound, "not_found", "no such device")
		return "", "", false
	} else if err != nil {
		internal(w, d.Log, "get device", err)
		return "", "", false
	}
	return org, id, true
}

func queryTelemetry(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bad := func(msg string) { httpserver.WriteError(w, http.StatusBadRequest, "invalid_request", msg) }
		q := r.URL.Query()
		keys := slices.Compact(slices.Sorted(slices.Values(q["key"])))
		if len(keys) == 0 || len(keys) > maxQueryKeys {
			bad("give 1 to 10 key parameters")
			return
		}
		for _, k := range keys {
			if !telemetry.ValidKey(k) {
				bad("invalid key " + strconv.Quote(k))
				return
			}
		}
		now := time.Now()
		from, to := now.Add(-time.Hour), now
		for name, dst := range map[string]*time.Time{"from": &from, "to": &to} {
			if v := q.Get(name); v != "" {
				t, err := time.Parse(time.RFC3339, v)
				if err != nil {
					bad(name + " must be an RFC 3339 time such as 2026-11-13T10:00:00Z")
					return
				}
				*dst = t
			}
		}
		if !from.Before(to) {
			bad("from must be before to")
			return
		}
		if to.Sub(from) > maxQueryRange {
			bad("the range may be at most 31 days")
			return
		}
		var step time.Duration
		if v := q.Get("step"); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 || n > int(maxQueryRange/time.Second) {
				bad("step must be a whole number of seconds, from 1 to the 31-day range cap")
				return
			}
			step = time.Duration(n) * time.Second
			if int64(to.Sub(from)/step) > telemetry.MaxPoints {
				bad("the range and step give more than 10000 points; widen the step or narrow the range")
				return
			}
		}
		org, id, ok := deviceOr404(w, r, d)
		if !ok {
			return
		}
		series, truncated, err := d.Telemetry.Query(r.Context(), org, id, keys, from, to, step)
		if err != nil {
			internal(w, d.Log, "query telemetry", err)
			return
		}
		httpserver.WriteJSON(w, http.StatusOK, map[string]any{"series": series, "truncated": truncated})
	})
}

func listTelemetryKeys(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		org, id, ok := deviceOr404(w, r, d)
		if !ok {
			return
		}
		ks, err := d.Telemetry.Keys(r.Context(), org, id)
		if err != nil {
			internal(w, d.Log, "list telemetry keys", err)
			return
		}
		httpserver.WriteJSON(w, http.StatusOK, map[string]any{"keys": ks})
	})
}
