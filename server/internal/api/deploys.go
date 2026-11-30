package api

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/machiot/machiot/server/internal/deploys"
	"github.com/machiot/machiot/server/internal/httpserver"
	"github.com/machiot/machiot/server/internal/loops"
)

// deployError answers a deploys error.
func deployError(w http.ResponseWriter, d Deps, err error) {
	var ie *deploys.InvalidError
	var es loops.Errors
	switch {
	case errors.As(err, &ie):
		httpserver.WriteError(w, http.StatusBadRequest, "invalid_recipe", ie.Msg)
	case errors.As(err, &es):
		httpserver.WriteJSON(w, http.StatusUnprocessableEntity, map[string]any{
			"code": "compile_failed", "message": es.Error(), "details": map[string]any{"errors": es}})
	case errors.Is(err, deploys.ErrNotFound):
		httpserver.WriteError(w, http.StatusNotFound, "not_found", "no such device or deploy")
	case errors.Is(err, deploys.ErrBusy):
		httpserver.WriteError(w, http.StatusConflict, "deploy_running", err.Error())
	case errors.Is(err, deploys.ErrDevVersion):
		httpserver.WriteError(w, http.StatusConflict, "dev_version", err.Error())
	case errors.Is(err, deploys.ErrNoLoop):
		httpserver.WriteError(w, http.StatusConflict, "no_loop", err.Error())
	case errors.Is(err, deploys.ErrOff), errors.Is(err, deploys.ErrNoBuildKey):
		httpserver.WriteError(w, http.StatusServiceUnavailable, "deploys_off", err.Error())
	default:
		internal(w, d.Log, "deploy", err)
	}
}

// startDeploy builds the recipe (and the stored loop when loop is true) and flashes it.
func startDeploy(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Recipe deploys.Recipe `json:"recipe"`
			Loop   bool           `json:"loop"`
		}
		if !httpserver.ReadJSON(w, r, &req, 4096) {
			return
		}
		sess := session(r)
		dep, err := d.Deploys.Start(r.Context(), sess.User.OrgID, chi.URLParam(r, "id"), req.Recipe, req.Loop, actor(sess))
		if err != nil {
			deployError(w, d, err)
			return
		}
		httpserver.WriteJSON(w, http.StatusAccepted, dep)
	})
}

func getDeploy(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		dep, err := d.Deploys.Latest(r.Context(), session(r).User.OrgID, chi.URLParam(r, "id"))
		if err != nil {
			deployError(w, d, err)
			return
		}
		httpserver.WriteJSON(w, http.StatusOK, dep)
	})
}
