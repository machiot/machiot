package users

import (
	"context"
	"crypto/subtle"
	"errors"
	"log/slog"
	"net/http"

	"github.com/machiot/machiot/server/internal/audit"
	"github.com/machiot/machiot/server/internal/httpserver"
)

const (
	// CookieName is the session cookie.
	CookieName = "machiotd_session"
	// CSRFHeader carries the session's CSRF token on state-changing requests.
	CSRFHeader = "X-CSRF-Token"
)

type ctxKey struct{}

// FromContext returns the session Require stored in ctx.
func FromContext(ctx context.Context) (Session, bool) {
	s, ok := ctx.Value(ctxKey{}).(Session)
	return s, ok
}

// Require serves next only for a valid session whose user has at least role
// min. Methods other than GET, HEAD and OPTIONS also need the session's CSRF
// token in the X-CSRF-Token header.
func (s *Service) Require(min Role, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(CookieName)
		if err != nil {
			httpserver.WriteError(w, http.StatusUnauthorized, "unauthenticated", "sign in first")
			return
		}
		sess, err := s.Lookup(r.Context(), c.Value)
		if errors.Is(err, ErrNoSession) {
			httpserver.WriteError(w, http.StatusUnauthorized, "unauthenticated", "session expired or unknown")
			return
		}
		if err != nil {
			httpserver.WriteError(w, http.StatusInternalServerError, "internal", "internal error")
			return
		}
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
		default:
			if subtle.ConstantTimeCompare([]byte(r.Header.Get(CSRFHeader)), []byte(sess.CSRF)) != 1 {
				httpserver.WriteError(w, http.StatusForbidden, "csrf_failed", "missing or wrong "+CSRFHeader+" header")
				return
			}
		}
		if !sess.User.Role.AtLeast(min) {
			httpserver.WriteError(w, http.StatusForbidden, "forbidden", "needs role "+string(min)+" or higher")
			return
		}
		ctx := audit.WithActor(context.WithValue(r.Context(), ctxKey{}, sess), sess.User.ID)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	TOTP     string `json:"totp"` // required once 2FA is on
}

func sessionCookie(value string, maxAge int, secure bool) *http.Cookie {
	return &http.Cookie{Name: CookieName, Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode}
}

// LoginHandler serves POST /api/v1/auth/login: {email, password} in, the
// session cookie and {user, csrf_token, expires_at} out. secure is false
// only in dev_mode.
func LoginHandler(s *Service, secure bool, log *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req loginRequest
		if !httpserver.ReadJSON(w, r, &req, 4096) {
			return
		}
		token, sess, err := s.Login(r.Context(), req.Email, req.Password, req.TOTP)
		if errors.Is(err, ErrTOTPRequired) {
			httpserver.WriteError(w, http.StatusUnauthorized, "totp_required", ErrTOTPRequired.Error())
			return
		}
		if errors.Is(err, ErrTOTPLimited) {
			s.TOTPFails.Refuse(w)
			return
		}
		if errors.Is(err, ErrInvalidCredentials) {
			httpserver.WriteError(w, http.StatusUnauthorized, "invalid_credentials", ErrInvalidCredentials.Error())
			return
		}
		if err != nil {
			log.Error("login failed", "err", err)
			httpserver.WriteError(w, http.StatusInternalServerError, "internal", "internal error")
			return
		}
		log.Info("user signed in", "user_id", sess.User.ID, "org_id", sess.User.OrgID)
		http.SetCookie(w, sessionCookie(token, int(s.ttl.Seconds()), secure))
		httpserver.WriteJSON(w, http.StatusOK, sess)
	})
}

// LogoutHandler serves POST /api/v1/auth/logout behind Require: it ends the
// session and clears the cookie.
func LogoutHandler(s *Service, secure bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sess, _ := FromContext(r.Context())
		if err := s.Logout(r.Context(), sess); err != nil {
			httpserver.WriteError(w, http.StatusInternalServerError, "internal", "internal error")
			return
		}
		http.SetCookie(w, sessionCookie("", -1, secure))
		w.WriteHeader(http.StatusNoContent)
	})
}

// MeHandler serves GET /api/v1/auth/me behind Require: the same body as login,
// so a reloaded dashboard gets its CSRF token back.
func MeHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sess, _ := FromContext(r.Context())
		httpserver.WriteJSON(w, http.StatusOK, sess)
	})
}
