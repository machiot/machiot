package users

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/machiot/machiot/server/internal/httpserver"
)

// manageRoutes are cookie-only: no API token scope covers user management.
func manageRoutes(s *Service) []httpserver.Route {
	admin := func(h http.Handler) http.Handler { return s.Require(Admin, Ready(h)) }
	return []httpserver.Route{
		{Method: http.MethodGet, Pattern: "/api/v1/users", Handler: admin(UsersHandler(s))},
		{Method: http.MethodPost, Pattern: "/api/v1/users", Handler: admin(AddUserHandler(s))},
		{Method: http.MethodPatch, Pattern: "/api/v1/users/{id}", Handler: admin(SetRoleHandler(s))},
		{Method: http.MethodDelete, Pattern: "/api/v1/users/{id}", Handler: admin(DeleteUserHandler(s))},
	}
}

// userError answers an error from Add, SetRole or Delete.
func userError(w http.ResponseWriter, r *http.Request, err error) {
	for _, e := range []struct {
		err    error
		status int
		code   string
	}{
		{ErrNoUser, http.StatusNotFound, "not_found"},
		{ErrNotAllowed, http.StatusForbidden, "forbidden"},
		{ErrInvalidEmail, http.StatusBadRequest, "invalid_email"},
		{ErrInvalidRole, http.StatusBadRequest, "invalid_role"},
		{ErrWeakPassword, http.StatusBadRequest, "weak_password"},
		{ErrEmailTaken, http.StatusConflict, "email_taken"},
		{ErrOwnerExists, http.StatusConflict, "owner_exists"},
	} {
		if errors.Is(err, e.err) {
			httpserver.WriteError(w, e.status, e.code, err.Error())
			return
		}
	}
	slog.ErrorContext(r.Context(), "user management", "err", err)
	httpserver.WriteError(w, http.StatusInternalServerError, "internal", "internal error")
}

func UsersHandler(s *Service) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sess, _ := FromContext(r.Context())
		list, err := s.List(r.Context(), sess.User.OrgID)
		if err != nil {
			userError(w, r, err)
			return
		}
		httpserver.WriteJSON(w, http.StatusOK, map[string]any{"users": list})
	})
}

func AddUserHandler(s *Service) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Email    string `json:"email"`
			Password string `json:"password"`
			Role     Role   `json:"role"`
		}
		if !httpserver.ReadJSON(w, r, &req, 4096) {
			return
		}
		sess, _ := FromContext(r.Context())
		u, err := s.Add(r.Context(), sess.User.OrgID, req.Email, req.Password, req.Role)
		if err != nil {
			userError(w, r, err)
			return
		}
		httpserver.WriteJSON(w, http.StatusCreated, u)
	})
}

func SetRoleHandler(s *Service) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Role Role `json:"role"`
		}
		if !httpserver.ReadJSON(w, r, &req, 4096) {
			return
		}
		sess, _ := FromContext(r.Context())
		u, err := s.SetRole(r.Context(), sess, chi.URLParam(r, "id"), req.Role)
		if err != nil {
			userError(w, r, err)
			return
		}
		httpserver.WriteJSON(w, http.StatusOK, u)
	})
}

func DeleteUserHandler(s *Service) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sess, _ := FromContext(r.Context())
		if err := s.Delete(r.Context(), sess, chi.URLParam(r, "id")); err != nil {
			userError(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}
