package api

import (
	"encoding/base64"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/machiot/machiot/server/internal/httpserver"
	"github.com/machiot/machiot/server/internal/ota"
)

func uploadFirmware(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !d.Firmware.Enabled() {
			httpserver.WriteError(w, http.StatusConflict, "ota_disabled", "OTA is off: the server has no ota.public_key_file")
			return
		}
		sig, err := base64.StdEncoding.DecodeString(r.Header.Get("X-Signature"))
		if err != nil || len(sig) == 0 {
			httpserver.WriteError(w, http.StatusUnprocessableEntity, "bad_signature", "X-Signature must be the base64 DER signature")
			return
		}
		q := r.URL.Query()
		fw, err := d.Firmware.Upload(r.Context(), session(r).User.OrgID, q.Get("board"), q.Get("version"), sig, r.Body)
		switch {
		case err == nil:
			httpserver.WriteJSON(w, http.StatusCreated, fw)
		case errors.Is(err, ota.ErrBadSignature):
			httpserver.WriteError(w, http.StatusUnprocessableEntity, "bad_signature", err.Error())
		case errors.Is(err, ota.ErrTooLarge):
			httpserver.WriteError(w, http.StatusRequestEntityTooLarge, "body_too_large", err.Error())
		case errors.Is(err, ota.ErrEmpty), errors.Is(err, ota.ErrUnknownBoard), errors.Is(err, ota.ErrBadVersion):
			httpserver.WriteError(w, http.StatusBadRequest, "invalid_request", err.Error())
		case errors.Is(err, ota.ErrExists):
			httpserver.WriteError(w, http.StatusConflict, "already_exists", err.Error())
		default:
			internal(w, d.Log, "upload firmware", err)
		}
	})
}

func listFirmware(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		list, err := d.Firmware.List(r.Context(), session(r).User.OrgID, r.URL.Query().Get("board"))
		if err != nil {
			internal(w, d.Log, "list firmware", err)
			return
		}
		httpserver.WriteJSON(w, http.StatusOK, map[string]any{"firmware": list})
	})
}

func getFirmware(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fw, err := d.Firmware.Get(r.Context(), session(r).User.OrgID, chi.URLParam(r, "id"))
		if errors.Is(err, ota.ErrNotFound) {
			httpserver.WriteError(w, http.StatusNotFound, "not_found", "no such firmware")
			return
		}
		if err != nil {
			internal(w, d.Log, "get firmware", err)
			return
		}
		httpserver.WriteJSON(w, http.StatusOK, fw)
	})
}
