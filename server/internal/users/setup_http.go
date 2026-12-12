package users

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/machiot/machiot/server/internal/config"
	"github.com/machiot/machiot/server/internal/httpserver"
	"github.com/machiot/machiot/server/internal/orgs"
	"github.com/machiot/machiot/server/internal/store"
)

func (s *Service) NeedsOwner(ctx context.Context) (bool, error) {
	var any bool
	err := store.System(ctx, s.pool, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM users)").Scan(&any)
	})
	return !any, err
}

func OwnerSetupHandler(s *Service, cfg config.Config, org orgs.Default, log *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !httpserver.Local(r, cfg.Server.LocalAddr) {
			http.NotFound(w, r)
			return
		}
		needed, err := s.NeedsOwner(r.Context())
		if err != nil {
			log.Error("owner setup", "err", err)
			httpserver.WriteError(w, http.StatusInternalServerError, "internal", "internal error")
			return
		}
		if r.Method == http.MethodGet {
			httpserver.WriteJSON(w, http.StatusOK, map[string]bool{"needed": needed})
			return
		}
		if !needed {
			httpserver.WriteError(w, http.StatusConflict, "owner_exists", ErrOwnerExists.Error())
			return
		}
		var req loginRequest
		if !httpserver.ReadJSON(w, r, &req, 4096) {
			return
		}
		if _, err := s.Add(r.Context(), org.ID, req.Email, req.Password, Owner); err != nil {
			userError(w, r, err)
			return
		}
		token, sess, err := s.Login(r.Context(), req.Email, req.Password, "")
		if errors.Is(err, ErrTOTPRequired) {
			httpserver.WriteError(w, http.StatusUnauthorized, "totp_required", ErrTOTPRequired.Error())
			return
		}
		if err != nil {
			log.Error("owner setup: sign in", "err", err)
			httpserver.WriteError(w, http.StatusInternalServerError, "internal", "internal error")
			return
		}
		log.Info("owner created", "user_id", sess.User.ID)
		http.SetCookie(w, sessionCookie(token, int(s.ttl.Seconds()), !cfg.Server.DevMode))
		httpserver.WriteJSON(w, http.StatusOK, sess)
	})
}

func ownerSetupGetRoute(s *Service, cfg config.Config, org orgs.Default, log *slog.Logger) httpserver.Route {
	return httpserver.Route{Method: http.MethodGet, Pattern: "/api/v1/setup/owner", Handler: OwnerSetupHandler(s, cfg, org, log)}
}

func ownerSetupPostRoute(s *Service, cfg config.Config, org orgs.Default, log *slog.Logger) httpserver.Route {
	n := cfg.Limits.LoginAttemptsPerMin
	return httpserver.Route{Method: http.MethodPost, Pattern: "/api/v1/setup/owner",
		Handler: httpserver.Limit(httpserver.NewLimiter(n, n), OwnerSetupHandler(s, cfg, org, log))}
}
