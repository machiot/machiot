package panels

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/machiot/machiot/server/internal/audit"
	"github.com/machiot/machiot/server/internal/store"
	"github.com/machiot/machiot/server/internal/users"
)

// Sharing levels, one for display widgets (with text) and one for control widgets.
const (
	Everyone = "everyone"
	Password = "password"
	Hidden   = "hidden"
)

// Values of panels.public_sharing.
const (
	CapOff  = "off"
	CapView = "view"
	CapFull = "full"
)

// SharingError is a sharing setting the server refuses; the message is for the admin.
type SharingError struct{ Message string }

func (e *SharingError) Error() string { return e.Message }

// Sharing is a panel's public-link settings as an admin sees them. It never holds the password.
type Sharing struct {
	Link        bool   `json:"link"`
	Token       string `json:"token"`
	HasPassword bool   `json:"has_password"`
	Display     string `json:"display"`
	Controls    string `json:"controls"`
	Cap         string `json:"cap"`
}

// SharingInput is a sharing save. Password nil keeps the current one; "" removes it.
type SharingInput struct {
	Link     bool
	Password *string
	Display  string
	Controls string
}

func (s *Service) cap() string {
	if s.PublicSharing == "" {
		return CapOff
	}
	return s.PublicSharing
}

// allowed reports whether cap permits level for display widgets, or control widgets when controls is set.
func allowed(cap, level string, controls bool) bool {
	switch {
	case level == Hidden, cap == CapFull:
		return true
	case cap == CapView:
		return !controls
	}
	return false
}

func validLevel(l string) bool { return l == Everyone || l == Password || l == Hidden }

const sharingCols = `coalesce(share_token, ''), share_pw_hash <> '', share_display, share_controls`

func (s *Service) scanSharing(row pgx.Row) (Sharing, error) {
	sh := Sharing{Cap: s.cap()}
	err := row.Scan(&sh.Token, &sh.HasPassword, &sh.Display, &sh.Controls)
	sh.Link = sh.Token != ""
	return sh, err
}

func (s *Service) Sharing(ctx context.Context, orgID, id string) (Sharing, error) {
	var sh Sharing
	err := store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		var err error
		sh, err = s.scanSharing(tx.QueryRow(ctx, `SELECT `+sharingCols+` FROM panels WHERE id = $1 AND org_id = $2`, id, orgID))
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return err
	})
	if err != nil {
		return Sharing{}, fmt.Errorf("panels: sharing: %w", err)
	}
	return sh, nil
}

// SetSharing saves the link, password and levels together. Turning the link on makes a
// new token. A new token or a password change bumps share_epoch, so old cookies stop working.
// The cap is checked only while the link is on; with it off, levels are just stored.
func (s *Service) SetSharing(ctx context.Context, orgID, id string, in SharingInput) (Sharing, error) {
	if !validLevel(in.Display) || !validLevel(in.Controls) {
		return Sharing{}, &SharingError{"display and controls must be everyone, password or hidden"}
	}
	if in.Link && s.cap() == CapOff {
		return Sharing{}, &SharingError{"public links are off on this server (panels.public_sharing)"}
	}
	if in.Link && (!allowed(s.cap(), in.Display, false) || !allowed(s.cap(), in.Controls, true)) {
		return Sharing{}, &SharingError{"this server allows view-only links: control widgets must be hidden (panels.public_sharing)"}
	}
	var hash string
	if in.Password != nil && *in.Password != "" {
		if n := len(*in.Password); n < users.MinPasswordLen || n > users.MaxPasswordLen {
			return Sharing{}, &SharingError{fmt.Sprintf("password must be %d to %d characters", users.MinPasswordLen, users.MaxPasswordLen)}
		}
		var err error
		if hash, err = users.HashPassword(*in.Password); err != nil {
			return Sharing{}, fmt.Errorf("panels: set sharing: %w", err)
		}
	}
	var sh Sharing
	err := store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		var token, pwHash string
		err := tx.QueryRow(ctx, `SELECT coalesce(share_token, ''), share_pw_hash FROM panels
			WHERE id = $1 AND org_id = $2 FOR UPDATE`, id, orgID).Scan(&token, &pwHash)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		bump := false
		if in.Password != nil && (hash != "" || pwHash != "") {
			pwHash, bump = hash, true
		}
		if (in.Display == Password || in.Controls == Password) && pwHash == "" {
			return &SharingError{"password levels need a password: set one, or choose everyone or hidden"}
		}
		switch {
		case !in.Link:
			token = ""
		case token == "":
			token, bump = rand.Text(), true
		}
		sh, err = s.scanSharing(tx.QueryRow(ctx, `UPDATE panels SET share_token = nullif($3, ''), share_pw_hash = $4,
			share_display = $5, share_controls = $6, share_epoch = share_epoch + CASE WHEN $7::bool THEN 1 ELSE 0 END
			WHERE id = $1 AND org_id = $2 RETURNING `+sharingCols, id, orgID, token, pwHash, in.Display, in.Controls, bump))
		return err
	})
	if err != nil {
		return Sharing{}, fmt.Errorf("panels: set sharing: %w", err)
	}
	link, pw := "off", "none"
	if sh.Link {
		link = "on"
	}
	if sh.HasPassword {
		pw = "set"
	}
	if in.Password != nil {
		pw += " (changed)"
	}
	s.Audit.Record(ctx, audit.Event{OrgID: orgID, Kind: audit.PanelSharingSet, SubjectID: id,
		Detail: fmt.Sprintf("link %s, display %s, controls %s, password %s", link, sh.Display, sh.Controls, pw)})
	s.publish(orgID, id, "upsert")
	return sh, nil
}

// Regenerate replaces the token and bumps share_epoch, so the old link and its cookies stop working.
func (s *Service) Regenerate(ctx context.Context, orgID, id string) (Sharing, error) {
	var sh Sharing
	err := store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		var err error
		sh, err = s.scanSharing(tx.QueryRow(ctx, `UPDATE panels SET share_token = $3, share_epoch = share_epoch + 1
			WHERE id = $1 AND org_id = $2 AND share_token IS NOT NULL RETURNING `+sharingCols, id, orgID, rand.Text()))
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM panels WHERE id = $1 AND org_id = $2)`, id, orgID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return ErrNotFound
		}
		return &SharingError{"turn the public link on first"}
	})
	if err != nil {
		return Sharing{}, fmt.Errorf("panels: regenerate: %w", err)
	}
	s.Audit.Record(ctx, audit.Event{OrgID: orgID, Kind: audit.PanelLinkRegenerated, SubjectID: id})
	s.publish(orgID, id, "upsert")
	return sh, nil
}
