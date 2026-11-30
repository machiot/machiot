package users

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/machiot/machiot/server/internal/audit"
	"github.com/machiot/machiot/server/internal/httpserver"
	"github.com/machiot/machiot/server/internal/store"
)

var (
	ErrTOTPRequired = errors.New("users: a 2FA code is required")
	ErrInvalidTOTP  = errors.New("users: wrong or expired 2FA code")
	ErrTOTPConflict = errors.New("users: 2FA is in the wrong state for this step")
	ErrTOTPLimited  = errors.New("users: too many wrong 2FA codes; try again later")
)

type totpState struct {
	enabled bool
	secret  []byte
	last    int64
}

// withTOTP runs fn with the user's 2FA state, the row locked FOR UPDATE, so
// concurrent requests with the same code are serialised.
func (s *Service) withTOTP(ctx context.Context, u User, fn func(pgx.Tx, totpState) error) error {
	return store.InOrg(ctx, s.pool, u.OrgID, func(tx pgx.Tx) error {
		var st totpState
		if err := tx.QueryRow(ctx, `SELECT totp_enabled, totp_secret, totp_last_step
			FROM users WHERE org_id = $1 AND id = $2 FOR UPDATE`, u.OrgID, u.ID).
			Scan(&st.enabled, &st.secret, &st.last); err != nil {
			return fmt.Errorf("users: load 2fa state %s: %w", u.ID, err)
		}
		return fn(tx, st)
	})
}

// totpLimited reports whether the account has used up its wrong-code budget.
// It is false when TOTPFails is nil.
func (s *Service) totpLimited(userID string) bool {
	return s.TOTPFails != nil && s.TOTPFails.Empty(totpFailKey(userID), time.Now())
}

// spendTOTPFail takes one token of the account's wrong-code budget.
func (s *Service) spendTOTPFail(userID string) {
	if s.TOTPFails != nil {
		s.TOTPFails.Take(totpFailKey(userID), time.Now())
	}
}

func totpFailKey(userID string) string { return "totp:" + userID }

// checkPassword re-checks the user's password before a sensitive step: 2FA
// setup, 2FA disable and token creation. It runs before any row lock, since
// argon2 is slow. A wrong password spends the account's wrong-code budget.
func (s *Service) checkPassword(ctx context.Context, u User, password string) error {
	if s.totpLimited(u.ID) {
		return ErrTOTPLimited
	}
	var hash string
	err := store.InOrg(ctx, s.pool, u.OrgID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT password_hash FROM users WHERE org_id = $1 AND id = $2`,
			u.OrgID, u.ID).Scan(&hash)
	})
	if err != nil {
		return fmt.Errorf("users: check password %s: %w", u.ID, err)
	}
	// Over-long passwords fail without argon2, as in Authenticate.
	ok := len(password) <= MaxPasswordLen
	if ok {
		if ok, err = VerifyPassword(hash, password); err != nil {
			return fmt.Errorf("users: check password %s: %w", u.ID, err)
		}
	}
	if !ok {
		s.spendTOTPFail(u.ID)
		return ErrInvalidCredentials
	}
	return nil
}

func useStep(ctx context.Context, tx pgx.Tx, u User, step int64) error {
	_, err := tx.Exec(ctx, `UPDATE users SET totp_enabled = true, totp_last_step = $3
		WHERE org_id = $1 AND id = $2`, u.OrgID, u.ID, step)
	return err
}

// checkTOTP is the second factor of Login. It sets u.TOTPEnabled.
func (s *Service) checkTOTP(ctx context.Context, u *User, code string) error {
	return s.withTOTP(ctx, *u, func(tx pgx.Tx, st totpState) error {
		u.TOTPEnabled = st.enabled
		if !st.enabled {
			return nil
		}
		if code == "" {
			return ErrTOTPRequired
		}
		step, ok := verifyTOTP(st.secret, code, s.now(), st.last)
		if !ok {
			return ErrInvalidCredentials
		}
		return useStep(ctx, tx, *u, step)
	})
}

// SetupTOTP stores a new pending secret and returns it, base32-encoded, with
// the otpauth:// URL for a QR code. 2FA is not on until EnableTOTP.
func (s *Service) SetupTOTP(ctx context.Context, sess Session) (string, string, error) {
	u := sess.User
	raw := newTOTPSecret()
	err := store.InOrg(ctx, s.pool, u.OrgID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE users SET totp_secret = $3
			WHERE org_id = $1 AND id = $2 AND NOT totp_enabled`, u.OrgID, u.ID, raw)
		if err != nil {
			return fmt.Errorf("users: setup 2fa %s: %w", u.ID, err)
		}
		if tag.RowsAffected() == 0 {
			return ErrTOTPConflict
		}
		return nil
	})
	if err != nil {
		return "", "", err
	}
	return totpB32.EncodeToString(raw), otpauthURL(u.Email, raw), nil
}

// EnableTOTP turns 2FA on once code matches the pending secret.
func (s *Service) EnableTOTP(ctx context.Context, sess Session, code string) error {
	return s.withTOTP(ctx, sess.User, func(tx pgx.Tx, st totpState) error {
		if st.enabled || st.secret == nil {
			return ErrTOTPConflict
		}
		step, ok := verifyTOTP(st.secret, code, s.now(), st.last)
		if !ok {
			return ErrInvalidTOTP
		}
		return useStep(ctx, tx, sess.User, step)
	})
}

// DisableTOTP turns 2FA off. It needs the password and a current code. The
// password is checked before the row lock (see checkPassword); the lock
// covers only the code check and the update. A wrong password or code spends
// the account's wrong-code budget.
func (s *Service) DisableTOTP(ctx context.Context, sess Session, password, code string) error {
	u := sess.User
	if err := s.checkPassword(ctx, u, password); err != nil {
		return err
	}
	return s.withTOTP(ctx, u, func(tx pgx.Tx, st totpState) error {
		if !st.enabled {
			return ErrTOTPConflict
		}
		if _, okCode := verifyTOTP(st.secret, code, s.now(), st.last); !okCode {
			s.spendTOTPFail(u.ID)
			return ErrInvalidCredentials
		}
		_, err := tx.Exec(ctx, `UPDATE users SET totp_enabled = false, totp_secret = NULL, totp_last_step = 0
			WHERE org_id = $1 AND id = $2`, u.OrgID, u.ID)
		return err
	})
}

func (s *Service) writeTOTPError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrTOTPConflict):
		httpserver.WriteError(w, http.StatusConflict, "totp_conflict", "2FA is already on, or setup has not started")
	case errors.Is(err, ErrInvalidTOTP):
		httpserver.WriteError(w, http.StatusBadRequest, "invalid_totp", ErrInvalidTOTP.Error())
	case errors.Is(err, ErrInvalidCredentials):
		httpserver.WriteError(w, http.StatusUnauthorized, "invalid_credentials", ErrInvalidCredentials.Error())
	case errors.Is(err, ErrTOTPLimited):
		s.TOTPFails.Refuse(w)
	default:
		httpserver.WriteError(w, http.StatusInternalServerError, "internal", "internal error")
	}
}

// SetupTOTPHandler serves POST /api/v1/auth/2fa/setup with {password}:
// {secret, otpauth_url}.
func SetupTOTPHandler(s *Service) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Password string `json:"password"`
		}
		if !httpserver.ReadJSON(w, r, &req, 4096) {
			return
		}
		sess, _ := FromContext(r.Context())
		if err := s.checkPassword(r.Context(), sess.User, req.Password); err != nil {
			s.writeTOTPError(w, err)
			return
		}
		secret, uri, err := s.SetupTOTP(r.Context(), sess)
		if err != nil {
			s.writeTOTPError(w, err)
			return
		}
		httpserver.WriteJSON(w, http.StatusOK, map[string]string{"secret": secret, "otpauth_url": uri})
	})
}

// EnableTOTPHandler serves POST /api/v1/auth/2fa/enable with {code}.
func EnableTOTPHandler(s *Service) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Code string `json:"code"`
		}
		if !httpserver.ReadJSON(w, r, &req, 4096) {
			return
		}
		sess, _ := FromContext(r.Context())
		if err := s.EnableTOTP(r.Context(), sess, req.Code); err != nil {
			s.writeTOTPError(w, err)
			return
		}
		s.record(r.Context(), sess.User, audit.TOTPEnabled, "", "")
		w.WriteHeader(http.StatusNoContent)
	})
}

// DisableTOTPHandler serves POST /api/v1/auth/2fa/disable with {password, code}.
func DisableTOTPHandler(s *Service) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Password string `json:"password"`
			Code     string `json:"code"`
		}
		if !httpserver.ReadJSON(w, r, &req, 4096) {
			return
		}
		sess, _ := FromContext(r.Context())
		if err := s.DisableTOTP(r.Context(), sess, req.Password, req.Code); err != nil {
			s.writeTOTPError(w, err)
			return
		}
		s.record(r.Context(), sess.User, audit.TOTPDisabled, "", "")
		w.WriteHeader(http.StatusNoContent)
	})
}
