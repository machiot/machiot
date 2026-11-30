package api

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/machiot/machiot/server/internal/httpserver"
	"github.com/machiot/machiot/server/internal/ota"
)

type rolloutRequest struct {
	FirmwareID string   `json:"firmware_id"`
	Devices    []string `json:"devices"` // empty: every active device of the image's board
}

func createRollout(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req rolloutRequest
		if !httpserver.ReadJSON(w, r, &req, 64<<10) {
			return
		}
		if req.FirmwareID == "" {
			httpserver.WriteError(w, http.StatusBadRequest, "invalid_request", "firmware_id is required")
			return
		}
		sess := session(r)
		ro, err := d.Rollouts.Create(r.Context(), sess.User.OrgID, req.FirmwareID, req.Devices, actor(sess))
		switch {
		case errors.Is(err, ota.ErrNotFound):
			httpserver.WriteError(w, http.StatusNotFound, "not_found", "no such firmware")
		case errors.Is(err, ota.ErrBadTarget):
			httpserver.WriteError(w, http.StatusBadRequest, "invalid_request", err.Error())
		case errors.Is(err, ota.ErrNoDevices):
			httpserver.WriteError(w, http.StatusConflict, "no_devices", err.Error())
		case err != nil:
			internal(w, d.Log, "create rollout", err)
		default:
			httpserver.WriteJSON(w, http.StatusCreated, ro)
		}
	})
}

func listRollouts(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		list, err := d.Rollouts.List(r.Context(), session(r).User.OrgID)
		if err != nil {
			internal(w, d.Log, "list rollouts", err)
			return
		}
		httpserver.WriteJSON(w, http.StatusOK, map[string]any{"rollouts": list})
	})
}

// rolloutReply answers with a rollout, 404 or 500.
func rolloutReply(w http.ResponseWriter, d Deps, what string, ro ota.Rollout, err error) {
	switch {
	case errors.Is(err, ota.ErrNotFound):
		httpserver.WriteError(w, http.StatusNotFound, "not_found", "no such rollout")
	case err != nil:
		internal(w, d.Log, what, err)
	default:
		httpserver.WriteJSON(w, http.StatusOK, ro)
	}
}

func getRollout(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ro, err := d.Rollouts.Get(r.Context(), session(r).User.OrgID, chi.URLParam(r, "id"))
		rolloutReply(w, d, "get rollout", ro, err)
	})
}

// ponytail: Jobs returns every job of a rollout in one reply. A rollout to
// 10,000 devices is a large reply; add before and limit paging like
// alerts.List when fleets get there.
func rolloutJobs(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		org, id := session(r).User.OrgID, chi.URLParam(r, "id")
		if _, err := d.Rollouts.Get(r.Context(), org, id); err != nil {
			rolloutReply(w, d, "get rollout", ota.Rollout{}, err)
			return
		}
		jobs, err := d.Rollouts.Jobs(r.Context(), org, id)
		if err != nil {
			internal(w, d.Log, "list rollout jobs", err)
			return
		}
		httpserver.WriteJSON(w, http.StatusOK, map[string]any{"jobs": jobs})
	})
}

func cancelRollout(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s := session(r)
		ro, err := d.Rollouts.Cancel(r.Context(), s.User.OrgID, chi.URLParam(r, "id"), actor(s))
		rolloutReply(w, d, "cancel rollout", ro, err)
	})
}
