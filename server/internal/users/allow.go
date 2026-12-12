package users

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/machiot/machiot/server/internal/audit"
	"github.com/machiot/machiot/server/internal/httpserver"
)

func (s *Service) Allow(min Role, scope Scope, next http.Handler) http.Handler {
	next = s.limitAPI(next)
	cookie := s.Require(min, Ready(next))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			cookie.ServeHTTP(w, r)
			return
		}
		if r, ok := s.bearer(w, r, min, scope); ok {
			Ready(next).ServeHTTP(w, r)
		}
	})
}

func (s *Service) TokenOnly(min Role, scope Scope, next http.Handler) http.Handler {
	next = Ready(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r, ok := s.bearer(w, r, min, scope); ok {
			next.ServeHTTP(w, r)
		}
	})
}

func (s *Service) bearer(w http.ResponseWriter, r *http.Request, min Role, scope Scope) (*http.Request, bool) {
	raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		httpserver.WriteError(w, http.StatusUnauthorized, "unauthenticated", "use Authorization: Bearer <token>")
		return nil, false
	}
	ip := httpserver.ClientIP(r.Context())
	// ponytail: Empty, the lookup and Take are not atomic, so a burst can
	if s.TokenFails != nil && s.TokenFails.Empty(ip, time.Now()) {
		s.TokenFails.Refuse(w)
		return nil, false
	}
	sess, err := s.LookupToken(r.Context(), raw)
	if errors.Is(err, ErrNoSession) {
		if s.TokenFails != nil {
			s.TokenFails.Take(ip, time.Now())
		}
		httpserver.WriteError(w, http.StatusUnauthorized, "unauthenticated", "token expired, revoked or unknown")
		return nil, false
	}
	if err != nil {
		httpserver.WriteError(w, http.StatusInternalServerError, "internal", "internal error")
		return nil, false
	}
	if !sess.HasScope(scope) {
		httpserver.WriteError(w, http.StatusForbidden, "insufficient_scope", "token lacks scope "+string(scope))
		return nil, false
	}
	if !sess.User.Role.AtLeast(min) {
		httpserver.WriteError(w, http.StatusForbidden, "forbidden", "needs role "+string(min)+" or higher")
		return nil, false
	}
	ctx := audit.WithActor(context.WithValue(r.Context(), ctxKey{}, sess), sess.User.ID)
	return r.WithContext(ctx), true
}

func (s *Service) limitAPI(next http.Handler) http.Handler {
	if s.APILimit == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sess, _ := FromContext(r.Context())
		key := "user:" + sess.User.ID
		if sess.TokenID != "" {
			key = "token:" + sess.TokenID
		}
		if !s.APILimit.Take(key, time.Now()) {
			s.APILimit.Refuse(w)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func Ready(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if sess, _ := FromContext(r.Context()); sess.SetupRequired {
			httpserver.WriteError(w, http.StatusForbidden, "totp_setup_required", "set up two-factor sign-in first")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func TokensHandler(s *Service) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sess, _ := FromContext(r.Context())
		list, err := s.Tokens(r.Context(), sess)
		if err != nil {
			httpserver.WriteError(w, http.StatusInternalServerError, "internal", "internal error")
			return
		}
		httpserver.WriteJSON(w, http.StatusOK, map[string]any{"tokens": list})
	})
}

type createTokenRequest struct {
	Name          string   `json:"name"`
	Scopes        []string `json:"scopes"`
	ExpiresInDays *int64   `json:"expires_in_days"`
	Password      string   `json:"password"`
}

func CreateTokenHandler(s *Service) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req createTokenRequest
		if !httpserver.ReadJSON(w, r, &req, 4096) {
			return
		}
		scopes, err := ParseScopes(req.Scopes)
		if err != nil {
			httpserver.WriteError(w, http.StatusBadRequest, "invalid_request", err.Error())
			return
		}
		days := int64(90)
		if req.ExpiresInDays != nil {
			days = *req.ExpiresInDays
		}
		if days < 1 || days > 365 {
			httpserver.WriteError(w, http.StatusBadRequest, "invalid_request", ErrInvalidTokenTTL.Error())
			return
		}
		sess, _ := FromContext(r.Context())
		if err := s.checkPassword(r.Context(), sess.User, req.Password); err != nil {
			s.writeTOTPError(w, err)
			return
		}
		tok, secret, err := s.CreateToken(r.Context(), sess, req.Name, scopes, time.Duration(days)*24*time.Hour)
		switch {
		case errors.Is(err, ErrInvalidTokenName), errors.Is(err, ErrInvalidTokenTTL), errors.Is(err, ErrInvalidScope):
			httpserver.WriteError(w, http.StatusBadRequest, "invalid_request", err.Error())
			return
		case err != nil:
			httpserver.WriteError(w, http.StatusInternalServerError, "internal", "internal error")
			return
		}
		s.record(r.Context(), sess.User, audit.TokenCreated, tok.ID, tok.Name)
		w.Header().Set("Cache-Control", "no-store")
		httpserver.WriteJSON(w, http.StatusCreated, map[string]any{"token": tok, "secret": secret})
	})
}

func RevokeTokenHandler(s *Service) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sess, _ := FromContext(r.Context())
		err := s.RevokeToken(r.Context(), sess, chi.URLParam(r, "id"))
		switch {
		case errors.Is(err, ErrNoToken):
			httpserver.WriteError(w, http.StatusNotFound, "not_found", "no such token")
		case err != nil:
			httpserver.WriteError(w, http.StatusInternalServerError, "internal", "internal error")
		default:
			s.record(r.Context(), sess.User, audit.TokenRevoked, chi.URLParam(r, "id"), "")
			w.WriteHeader(http.StatusNoContent)
		}
	})
}
