package users

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/machiot/machiot/server/internal/audit"
	"github.com/machiot/machiot/server/internal/config"
	"github.com/machiot/machiot/server/internal/httpserver"
)

// ChangePassword sets a new password for sess's user. It needs the current
// password and, when 2FA is on, a current code. The checks and the update run
// under the user's row lock, so concurrent changes are serialised. On success
// it signs out the user's other sessions and replaces sess's cookie token: it
// returns the new token, which keeps the same CSRF token and expiry, so the
// open page keeps working. API tokens stay: they are separate credentials,
// revoked on the Tokens page.
func (s *Service) ChangePassword(ctx context.Context, sess Session, current, code, next string) (string, error) {
	if len(next) < MinPasswordLen || len(next) > MaxPasswordLen {
		return "", ErrWeakPassword
	}
	u := sess.User
	hash, err := HashPassword(next)
	if err != nil {
		return "", fmt.Errorf("users: change password %s: %w", u.ID, err)
	}
	if s.totpLimited(u.ID) {
		return "", ErrTOTPLimited
	}
	token := newToken()
	failed := "" // "password" or "totp" when this attempt was refused
	err = s.withTOTP(ctx, u, func(tx pgx.Tx, st totpState) error {
		var stored string
		if err := tx.QueryRow(ctx, `SELECT password_hash FROM users WHERE org_id = $1 AND id = $2`,
			u.OrgID, u.ID).Scan(&stored); err != nil {
			return fmt.Errorf("users: change password %s: %w", u.ID, err)
		}
		// Over-long passwords fail without argon2, as in checkPassword.
		ok := len(current) <= MaxPasswordLen
		if ok {
			match, verr := VerifyPassword(stored, current)
			if verr != nil {
				return fmt.Errorf("users: change password %s: %w", u.ID, verr)
			}
			ok = match
		}
		if !ok {
			failed = "password"
			s.spendTOTPFail(u.ID)
			return ErrInvalidCredentials
		}
		if st.enabled {
			if code == "" {
				return ErrTOTPRequired
			}
			step, ok := verifyTOTP(st.secret, code, s.now(), st.last)
			if !ok {
				failed = "totp"
				s.spendTOTPFail(u.ID)
				return ErrInvalidCredentials
			}
			if err := useStep(ctx, tx, u, step); err != nil {
				return fmt.Errorf("users: change password %s: %w", u.ID, err)
			}
		}
		tag, err := tx.Exec(ctx, `UPDATE users SET password_hash = $3 WHERE org_id = $1 AND id = $2`,
			u.OrgID, u.ID, hash)
		if err != nil {
			return fmt.Errorf("users: change password %s: %w", u.ID, err)
		}
		if tag.RowsAffected() != 1 {
			return fmt.Errorf("users: change password %s: no such user", u.ID)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM sessions WHERE org_id = $1 AND user_id = $2`, u.OrgID, u.ID); err != nil {
			return fmt.Errorf("users: change password %s: %w", u.ID, err)
		}
		_, err = tx.Exec(ctx, `INSERT INTO sessions (token_hash, user_id, org_id, csrf_token, expires_at)
			VALUES ($1, $2, $3, $4, $5)`, tokenHash(token), u.ID, u.OrgID, sess.CSRF, sess.ExpiresAt)
		if err != nil {
			return fmt.Errorf("users: change password %s: %w", u.ID, err)
		}
		return nil
	})
	if failed != "" {
		s.record(ctx, u, audit.PasswordChangeFailed, "", failed)
	}
	if err != nil {
		return "", err
	}
	return token, nil
}

// ChangePasswordHandler serves POST /api/v1/auth/password {current, code, new}:
// 204 with a new session cookie. secure is false only in dev_mode.
func ChangePasswordHandler(s *Service, secure bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Current string `json:"current"`
			Code    string `json:"code"` // required while 2FA is on
			New     string `json:"new"`
		}
		if !httpserver.ReadJSON(w, r, &req, 4096) {
			return
		}
		sess, _ := FromContext(r.Context())
		token, err := s.ChangePassword(r.Context(), sess, req.Current, req.Code, req.New)
		switch {
		case errors.Is(err, ErrWeakPassword):
			httpserver.WriteError(w, http.StatusBadRequest, "weak_password", ErrWeakPassword.Error())
		case errors.Is(err, ErrTOTPRequired):
			httpserver.WriteError(w, http.StatusUnauthorized, "totp_required", ErrTOTPRequired.Error())
		case err != nil:
			s.writeTOTPError(w, err) // 401 invalid_credentials, 429, or 500
		default:
			s.record(r.Context(), sess.User, audit.PasswordChanged, "", "")
			http.SetCookie(w, sessionCookie(token, int(s.ttl.Seconds()), secure))
			w.WriteHeader(http.StatusNoContent)
		}
	})
}

// passwordRoute limits attempts per IP, with its own limiter of the same size
// as sign-in's: a stolen session must not be able to guess the password
// quickly. Cookie-only, like the 2FA routes; Ready keeps sessions that still
// have to set up 2FA out, as on the other gated routes.
func passwordRoute(s *Service, cfg config.Config) httpserver.Route {
	n := cfg.Limits.LoginAttemptsPerMin
	return httpserver.Route{Method: http.MethodPost, Pattern: "/api/v1/auth/password",
		Handler: s.Require(Viewer, Ready(httpserver.Limit(httpserver.NewLimiter(n, n), ChangePasswordHandler(s, !cfg.Server.DevMode))))}
}
