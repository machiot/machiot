package api

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/machiot/machiot/server/internal/httpserver"
	"github.com/machiot/machiot/server/internal/panels"
)

const maxPanelBody = 256 << 10

func listPanels(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		list, err := d.Panels.List(r.Context(), session(r).User.OrgID)
		if err != nil {
			internal(w, d.Log, "list panels", err)
			return
		}
		httpserver.WriteJSON(w, http.StatusOK, map[string]any{"panels": list})
	})
}

func getPanel(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, err := d.Panels.Get(r.Context(), session(r).User.OrgID, chi.URLParam(r, "id"))
		if err != nil {
			panelError(w, d, "get panel", err)
			return
		}
		httpserver.WriteJSON(w, http.StatusOK, p)
	})
}

func createPanel(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Name string `json:"name"`
			Icon string `json:"icon"`
		}
		if !httpserver.ReadJSON(w, r, &in, 4<<10) {
			return
		}
		s := session(r)
		p, err := d.Panels.Create(r.Context(), s.User.OrgID, actor(s), in.Name, in.Icon)
		if err != nil {
			panelError(w, d, "create panel", err)
			return
		}
		httpserver.WriteJSON(w, http.StatusCreated, p)
	})
}

func savePanel(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Name    string     `json:"name"`
			Icon    string     `json:"icon"`
			Doc     panels.Doc `json:"doc"`
			Version int        `json:"version"`
			Force   bool       `json:"force"`
		}
		if !httpserver.ReadJSON(w, r, &in, maxPanelBody) {
			return
		}
		s := session(r)
		p, err := d.Panels.Save(r.Context(), s.User.OrgID, actor(s), chi.URLParam(r, "id"),
			panels.Input{Name: in.Name, Icon: in.Icon, Doc: in.Doc, Version: in.Version, Force: in.Force})
		if err != nil {
			panelError(w, d, "save panel", err)
			return
		}
		httpserver.WriteJSON(w, http.StatusOK, p)
	})
}

func deletePanel(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := d.Panels.Delete(r.Context(), session(r).User.OrgID, chi.URLParam(r, "id")); err != nil {
			panelError(w, d, "delete panel", err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

func orderPanels(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			IDs []string `json:"ids"`
		}
		if !httpserver.ReadJSON(w, r, &in, 64<<10) {
			return
		}
		if err := d.Panels.Order(r.Context(), session(r).User.OrgID, in.IDs); err != nil {
			panelError(w, d, "order panels", err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

func panelError(w http.ResponseWriter, d Deps, what string, err error) {
	var errs panels.Errors
	var c *panels.ConflictError
	var se *panels.SharingError
	switch {
	case errors.As(err, &errs):
		httpserver.WriteJSON(w, http.StatusUnprocessableEntity, map[string]any{
			"code": "invalid_panel", "message": errs.Error(), "details": map[string]any{"errors": errs}})
	case errors.As(err, &c):
		httpserver.WriteJSON(w, http.StatusConflict, map[string]any{
			"code": "version_conflict", "message": c.Error(), "details": map[string]any{"version": c.Current}})
	case errors.As(err, &se):
		httpserver.WriteError(w, http.StatusUnprocessableEntity, "invalid_sharing", se.Message)
	case errors.Is(err, panels.ErrInvalid), errors.Is(err, panels.ErrBadOrder):
		httpserver.WriteJSON(w, http.StatusUnprocessableEntity, map[string]any{
			"code": "invalid_panel", "message": err.Error(), "details": map[string]any{"errors": []panels.Error{{Message: err.Error()}}}})
	case errors.Is(err, panels.ErrNotFound):
		httpserver.WriteError(w, http.StatusNotFound, "not_found", "no such panel")
	default:
		internal(w, d.Log, what, err)
	}
}

func getSharing(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sh, err := d.Panels.Sharing(r.Context(), session(r).User.OrgID, chi.URLParam(r, "id"))
		if err != nil {
			panelError(w, d, "get sharing", err)
			return
		}
		httpserver.WriteJSON(w, http.StatusOK, sh)
	})
}

func putSharing(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Link     bool    `json:"link"`
			Password *string `json:"password"`
			Display  string  `json:"display"`
			Controls string  `json:"controls"`
		}
		if !httpserver.ReadJSON(w, r, &in, 4<<10) {
			return
		}
		sh, err := d.Panels.SetSharing(r.Context(), session(r).User.OrgID, chi.URLParam(r, "id"),
			panels.SharingInput{Link: in.Link, Password: in.Password, Display: in.Display, Controls: in.Controls})
		if err != nil {
			panelError(w, d, "set sharing", err)
			return
		}
		httpserver.WriteJSON(w, http.StatusOK, sh)
	})
}

func regenerateLink(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sh, err := d.Panels.Regenerate(r.Context(), session(r).User.OrgID, chi.URLParam(r, "id"))
		if err != nil {
			panelError(w, d, "regenerate link", err)
			return
		}
		httpserver.WriteJSON(w, http.StatusOK, sh)
	})
}
