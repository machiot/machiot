package ota

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/oklog/ulid/v2"

	"github.com/machiot/machiot/profiles"
	"github.com/machiot/machiot/server/internal/audit"
	"github.com/machiot/machiot/server/internal/store"
)

// MaxImage is the largest image accepted.
//
// ponytail: one limit for every board. The ESP32 DevKit's OTA slot is
// about 1.9 MiB and the NodeMCU's under 1 MiB; take the limit from the
// board profile if oversize uploads become a support problem (the device
// refuses them anyway, size is in ota.start).
const MaxImage = 4 << 20

var (
	ErrDisabled     = errors.New("ota: no ota.public_key_file is configured")
	ErrNoBuildKey   = errors.New("ota: no ota.build_key_file is configured")
	ErrBadSignature = errors.New("ota: the signature does not verify")
	ErrTooLarge     = fmt.Errorf("ota: images are at most %d bytes", MaxImage)
	ErrEmpty        = errors.New("ota: the image is empty")
	ErrUnknownBoard = errors.New("ota: unknown board or the board has no ota capability")
	ErrBadVersion   = errors.New("ota: version must look like 1.2.0, 1.2.0-rc.1 or 1.2.0+0a1b2c3d")
	ErrExists       = errors.New("ota: this board already has that version")
	ErrNotFound     = errors.New("ota: not found")
)

// versionRE: semver, then an optional +<8 hex> build hash.
var versionRE = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?(\+[0-9a-f]{8})?$`)

// Firmware is one signed image. The signature covers the image bytes only,
// not Board or Version: Version is advisory and is not trusted for downgrade
// checks.
type Firmware struct {
	ID        string          `json:"id"`
	Board     string          `json:"board"`
	Version   string          `json:"version"`
	SHA256    string          `json:"sha256"`    // hex
	Signature []byte          `json:"signature"` // DER; base64 in JSON
	Size      int64           `json:"size"`
	Recipe    json.RawMessage `json:"recipe,omitempty"` // built images only
	CreatedAt time.Time       `json:"created_at"`
}

type Service struct {
	Events   *audit.Log
	pool     *pgxpool.Pool
	pub      *ecdsa.PublicKey
	dir      string
	build    *ecdsa.PrivateKey
	buildPub []byte // PEM
}

func New(pool *pgxpool.Pool, pub *ecdsa.PublicKey, dir string) *Service {
	return &Service{pool: pool, pub: pub, dir: dir}
}

func (s *Service) Enabled() bool { return s.pub != nil }

// WithBuildKey sets the key StoreBuilt signs with.
func (s *Service) WithBuildKey(k *ecdsa.PrivateKey) *Service {
	der, err := x509.MarshalPKIXPublicKey(&k.PublicKey)
	if err != nil {
		panic(err) // a P-256 key always marshals
	}
	s.build, s.buildPub = k, pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})
	return s
}

func (s *Service) CanBuild() bool         { return s.build != nil }
func (s *Service) BuildPublicPEM() []byte { return s.buildPub }

func (s *Service) path(orgID, id string) string { return filepath.Join(s.dir, orgID, id+".bin") }

func (s *Service) Upload(ctx context.Context, orgID, board, version string, sig []byte, image io.Reader) (Firmware, error) {
	if s.pub == nil {
		return Firmware{}, ErrDisabled
	}
	return s.put(ctx, orgID, board, version, sig, image, s.pub, nil)
}

// StoreBuilt signs image with the build key and stores it with its recipe.
func (s *Service) StoreBuilt(ctx context.Context, orgID, board, version string, recipe json.RawMessage, image []byte) (Firmware, error) {
	if s.build == nil {
		return Firmware{}, ErrNoBuildKey
	}
	digest := sha256.Sum256(image)
	sig, err := ecdsa.SignASN1(rand.Reader, s.build, digest[:])
	if err != nil {
		return Firmware{}, fmt.Errorf("ota: sign: %w", err)
	}
	return s.put(ctx, orgID, board, version, sig, bytes.NewReader(image), &s.build.PublicKey, recipe)
}

func (s *Service) put(ctx context.Context, orgID, board, version string, sig []byte, image io.Reader, pub *ecdsa.PublicKey, recipe json.RawMessage) (Firmware, error) {
	if p, err := profiles.Load(board); err != nil || !p.HasCap("ota") {
		return Firmware{}, ErrUnknownBoard
	}
	if len(version) > 31 || !versionRE.MatchString(version) {
		return Firmware{}, ErrBadVersion
	}
	if err := os.MkdirAll(filepath.Join(s.dir, orgID), 0o750); err != nil {
		return Firmware{}, fmt.Errorf("ota: storage: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Join(s.dir, orgID), ".upload-*")
	if err != nil {
		return Firmware{}, fmt.Errorf("ota: storage: %w", err)
	}
	defer os.Remove(tmp.Name()) // no-op once renamed
	defer tmp.Close()

	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(image, MaxImage+1))
	if err != nil {
		return Firmware{}, fmt.Errorf("ota: read image: %w", err)
	}
	switch {
	case n == 0:
		return Firmware{}, ErrEmpty
	case n > MaxImage:
		return Firmware{}, ErrTooLarge
	}
	var digest [sha256.Size]byte
	h.Sum(digest[:0])
	if !Verify(pub, digest, sig) {
		return Firmware{}, ErrBadSignature
	}
	if err := tmp.Close(); err != nil {
		return Firmware{}, fmt.Errorf("ota: storage: %w", err)
	}

	var rec, hash any // NULL for an uploaded image
	if recipe != nil {
		rec, hash = string(recipe), version[strings.LastIndexByte(version, '+')+1:]
	}
	fw := Firmware{ID: ulid.Make().String(), Board: board, Version: version, SHA256: hex.EncodeToString(digest[:]), Signature: sig, Size: n, Recipe: recipe}
	err = store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `INSERT INTO firmware (id, org_id, board, version, sha256, signature, size, recipe, recipe_hash)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8::jsonb, $9) RETURNING created_at`,
			fw.ID, orgID, fw.Board, fw.Version, fw.SHA256, fw.Signature, fw.Size, rec, hash).Scan(&fw.CreatedAt); err != nil {
			return err
		}
		// Renamed inside the transaction: if it fails, the row rolls back.
		return os.Rename(tmp.Name(), s.path(orgID, fw.ID))
	})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return Firmware{}, ErrExists
	}
	if err != nil {
		// ponytail: a commit that fails after the rename leaves an
		// unreferenced file; IDs are unique, so it is only wasted disk.
		return Firmware{}, fmt.Errorf("ota: upload: %w", err)
	}
	s.Events.Record(ctx, audit.Event{OrgID: orgID, Kind: audit.FirmwareUploaded, SubjectID: fw.ID, Detail: board + " " + version})
	return fw, nil
}

// ByVersion is the image of board with version, ErrNotFound if none: the deploy cache.
func (s *Service) ByVersion(ctx context.Context, orgID, board, version string) (Firmware, error) {
	var fw Firmware
	err := store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		var err error
		fw, err = scan(tx.QueryRow(ctx, `SELECT `+cols+` FROM firmware WHERE board = $1 AND version = $2`, board, version))
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Firmware{}, ErrNotFound
	}
	return fw, err
}

const cols = `id, board, version, sha256, signature, size, created_at, recipe::text`

func scan(r pgx.Row) (Firmware, error) {
	var f Firmware
	var recipe *string
	err := r.Scan(&f.ID, &f.Board, &f.Version, &f.SHA256, &f.Signature, &f.Size, &f.CreatedAt, &recipe)
	if recipe != nil {
		f.Recipe = json.RawMessage(*recipe)
	}
	return f, err
}

func (s *Service) List(ctx context.Context, orgID, board string) ([]Firmware, error) {
	out := []Firmware{}
	err := store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+cols+` FROM firmware WHERE org_id = $1 AND ($2 = '' OR board = $2) ORDER BY id DESC`, orgID, board)
		if err != nil {
			return err
		}
		list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Firmware, error) { return scan(r) })
		out = append(out, list...)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("ota: list: %w", err)
	}
	return out, nil
}

func (s *Service) Get(ctx context.Context, orgID, id string) (Firmware, error) {
	var f Firmware
	err := store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		var err error
		f, err = scan(tx.QueryRow(ctx, `SELECT `+cols+` FROM firmware WHERE org_id = $1 AND id = $2`, orgID, id))
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Firmware{}, ErrNotFound
	}
	if err != nil {
		return Firmware{}, fmt.Errorf("ota: get: %w", err)
	}
	return f, nil
}

func (s *Service) Open(ctx context.Context, orgID, id string) (*os.File, Firmware, error) {
	f, err := s.Get(ctx, orgID, id)
	if err != nil {
		return nil, Firmware{}, err
	}
	file, err := os.Open(s.path(orgID, f.ID))
	if err != nil {
		return nil, Firmware{}, fmt.Errorf("ota: open image %s: %w", f.ID, err)
	}
	return file, f, nil
}
