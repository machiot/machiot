package api

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/machiot/machiot/server/internal/alerts"
	"github.com/machiot/machiot/server/internal/httpserver"
)

func listAlerts(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		open := false
		switch q.Get("open") {
		case "", "false":
		case "true":
			open = true
		default:
			httpserver.WriteError(w, http.StatusBadRequest, "invalid_request", "open must be true or false")
			return
		}
		limit := 0
		if v := q.Get("limit"); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil {
				httpserver.WriteError(w, http.StatusBadRequest, "invalid_request", "limit must be a number")
				return
			}
			limit = n
		}
		list, err := d.Alerts.List(r.Context(), session(r).User.OrgID, q.Get("device"), open, q.Get("before"), limit)
		if err != nil {
			internal(w, d.Log, "list alerts", err)
			return
		}
		httpserver.WriteJSON(w, http.StatusOK, map[string]any{"alerts": list})
	})
}

func ackAlert(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s := session(r)
		a, err := d.Alerts.Ack(r.Context(), s.User.OrgID, chi.URLParam(r, "id"), s.User.ID)
		if errors.Is(err, alerts.ErrNotFound) {
			httpserver.WriteError(w, http.StatusNotFound, "not_found", "no such alert")
			return
		}
		if err != nil {
			internal(w, d.Log, "ack alert", err)
			return
		}
		httpserver.WriteJSON(w, http.StatusOK, a)
	})
}
