package api

import (
	"errors"
	"net/http"
	"strings"
	"unicode"

	"github.com/go-chi/chi/v5"

	"github.com/machiot/machiot/server/internal/devices"
	"github.com/machiot/machiot/server/internal/httpserver"
)

func listDevices(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		list, err := d.Devices.List(r.Context(), session(r).User.OrgID)
		if err != nil {
			internal(w, d.Log, "list devices", err)
			return
		}
		out := make([]deviceJSON, 0, len(list))
		for _, dev := range list {
			out = append(out, toDevice(dev))
		}
		httpserver.WriteJSON(w, http.StatusOK, map[string]any{"devices": out})
	})
}

func getDevice(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		dev, err := d.Devices.Get(r.Context(), session(r).User.OrgID, chi.URLParam(r, "id"))
		if errors.Is(err, devices.ErrNotFound) {
			httpserver.WriteError(w, http.StatusNotFound, "not_found", "no such device")
			return
		}
		if err != nil {
			internal(w, d.Log, "get device", err)
			return
		}
		httpserver.WriteJSON(w, http.StatusOK, toDevice(dev))
	})
}

// maxTokenName bounds a provisioning token's name in bytes.
const maxTokenName = 100

type provisioningTokenRequest struct {
	Board string `json:"board"`
	Name  string `json:"name"`
}

func createProvisioningToken(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req provisioningTokenRequest
		if !httpserver.ReadJSON(w, r, &req, 4096) {
			return
		}
		if req.Board == "" || len(req.Name) > maxTokenName {
			httpserver.WriteError(w, http.StatusBadRequest, "invalid_request", `body must be {"board": ..., "name": ...}, name at most 100 bytes`)
			return
		}
		sess := session(r)
		tok, err := d.Devices.CreateToken(r.Context(), sess.User.OrgID, req.Board, req.Name)
		if errors.Is(err, devices.ErrUnknownBoard) {
			httpserver.WriteError(w, http.StatusUnprocessableEntity, "unknown_board", devices.ErrUnknownBoard.Error())
			return
		}
		if err != nil {
			internal(w, d.Log, "create provisioning token", err)
			return
		}
		d.Log.Info("provisioning token created", "user_id", sess.User.ID, "board", req.Board)
		httpserver.WriteJSON(w, http.StatusCreated, map[string]any{"token": tok.Value, "expires_at": tok.ExpiresAt})
	})
}

// maxDeviceName bounds a device's name in bytes, as for a provisioning token's.
const maxDeviceName = maxTokenName

func renameDevice(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Name string `json:"name"`
		}
		if !httpserver.ReadJSON(w, r, &req, 4096) {
			return
		}
		name := strings.TrimSpace(req.Name)
		if name == "" || len(name) > maxDeviceName || strings.ContainsFunc(name, unicode.IsControl) {
			httpserver.WriteError(w, http.StatusBadRequest, "invalid_request", `body must be {"name": ...}, 1 to 100 bytes, no control characters`)
			return
		}
		dev, err := d.Devices.Rename(r.Context(), session(r).User.OrgID, chi.URLParam(r, "id"), name)
		if errors.Is(err, devices.ErrNotFound) {
			httpserver.WriteError(w, http.StatusNotFound, "not_found", "no such device")
			return
		}
		if err != nil {
			internal(w, d.Log, "rename device", err)
			return
		}
		httpserver.WriteJSON(w, http.StatusOK, toDevice(dev))
	})
}

func revokeDevice(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		err := d.Devices.Revoke(r.Context(), session(r).User.OrgID, chi.URLParam(r, "id"))
		if errors.Is(err, devices.ErrNotFound) {
			httpserver.WriteError(w, http.StatusNotFound, "not_found", "no such device")
			return
		}
		if err != nil {
			internal(w, d.Log, "revoke device", err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}
