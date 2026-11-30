package ota

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/machiot/machiot/server/internal/httpserver"
	"github.com/machiot/machiot/server/internal/transport"
)

// Download serves an image to a device of the same organisation and board.
// http.ServeContent handles Range, so a device can resume a download.
//
// ponytail: no concurrency cap on downloads. ota.max_concurrent is enforced
// in rollouts, add a semaphore here if idle devices flood the route.
func (s *Service) Download(auth transport.Authenticator, fails *httpserver.Limiter, log *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		d, ok := transport.AuthenticateHTTP(w, r, auth, fails, log)
		if !ok {
			return
		}
		file, fw, err := s.Open(r.Context(), d.OrgID, chi.URLParam(r, "id"))
		if err == nil && fw.Board != d.Board {
			file.Close()
			err = ErrNotFound
		}
		if errors.Is(err, ErrNotFound) {
			httpserver.WriteError(w, http.StatusNotFound, "not_found", "no such firmware for this device")
			return
		}
		if err != nil {
			log.Error("ota download", "firmware", chi.URLParam(r, "id"), "err", err)
			httpserver.WriteError(w, http.StatusInternalServerError, "internal", "internal error")
			return
		}
		defer file.Close()
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("ETag", `"`+fw.SHA256+`"`)
		http.ServeContent(w, r, "", fw.CreatedAt, file)
	})
}
