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

// Allow serves next to a cookie session or an API token whose user has at
// least role min; a token also needs scope. A request with an Authorization
// header takes the token path, which has no CSRF check: browsers never add
// that header by themselves. Any other request goes through Require.
// Sessions that still have to set up 2FA get 403 totp_setup_required.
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

// TokenOnly serves next to an API token only, as Allow's token path, and
// does not count requests against APILimit: it guards /mcp, whose tool calls
// are counted when they reach the API routes. A request without a Bearer
// token gets 401.
func (s *Service) TokenOnly(min Role, scope Scope, next http.Handler) http.Handler {
	next = Ready(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r, ok := s.bearer(w, r, min, scope); ok {
			next.ServeHTTP(w, r)
		}
	})
}

// bearer authenticates the request's Bearer token. It returns the request
// with the session and audit actor in its context, or writes the error reply
// and returns false.
func (s *Service) bearer(w http.ResponseWriter, r *http.Request, min Role, scope Scope) (*http.Request, bool) {
	raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		httpserver.WriteError(w, http.StatusUnauthorized, "unauthenticated", "use Authorization: Bearer <token>")
		return nil, false
	}
	ip := httpserver.ClientIP(r.Context())
	// ponytail: Empty, the lookup and Take are not atomic, so a burst can
	// overshoot the limit by a few; harmless with 256-bit tokens.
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

// limitAPI spends one APILimit token per request, keyed by the API token
// or, for cookie sessions, the user. It runs after authentication.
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

// Ready refuses sessions that must set up 2FA first (auth.require_2fa).
// Allow applies it; cookie-only routes wrap it themselves.
func Ready(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if sess, _ := FromContext(r.Context()); sess.SetupRequired {
			httpserver.WriteError(w, http.StatusForbidden, "totp_setup_required", "set up two-factor sign-in first")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// TokensHandler serves GET /api/v1/tokens: {tokens}, the caller's own.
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
	ExpiresInDays *int64   `json:"expires_in_days"` // 1 to 365; 90 when omitted
	Password      string   `json:"password"`        // the caller's own, re-checked
}

// CreateTokenHandler serves POST /api/v1/tokens: 201 {token, secret}. The
// secret appears in this reply only.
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

// RevokeTokenHandler serves DELETE /api/v1/tokens/{id}.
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
