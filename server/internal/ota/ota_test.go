package ota

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/machiot/machiot/server/internal/orgs"
	"github.com/machiot/machiot/server/internal/store/storetest"
)

var ctx = context.Background()

type fixture struct {
	s    *Service
	org  string
	dir  string
	sign func([]byte) []byte
}

func setup(t *testing.T) *fixture {
	t.Helper()
	pool := storetest.New(t)
	org, err := orgs.EnsureDefault(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	k, pubPEM := testKey(t)
	pub, err := ParsePublicKey(pubPEM)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	return &fixture{s: New(pool, pub, dir), org: org.ID, dir: dir, sign: func(b []byte) []byte { return sign(t, k, b) }}
}

func TestUploadAndOpen(t *testing.T) {
	f := setup(t)
	image := []byte("firmware image")
	fw, err := f.s.Upload(ctx, f.org, "esp32-devkit", "1.2.0", f.sign(image), bytes.NewReader(image))
	if err != nil {
		t.Fatal(err)
	}
	if want := fmt.Sprintf("%x", sha256.Sum256(image)); fw.Size != 14 || fw.SHA256 != want {
		t.Fatalf("firmware %+v, want sha256 %s", fw, want)
	}
	file, got, err := f.s.Open(ctx, f.org, fw.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if b, _ := io.ReadAll(file); !bytes.Equal(b, image) || got.ID != fw.ID {
		t.Fatalf("open: %q %+v", b, got)
	}
	list, err := f.s.List(ctx, f.org, "esp32-devkit")
	if err != nil || len(list) != 1 {
		t.Fatalf("list = %+v, %v", list, err)
	}
	if l, _ := f.s.List(ctx, f.org, "esp8266-nodemcu"); len(l) != 0 {
		t.Fatalf("other board lists %+v", l)
	}
	if _, err := f.s.Get(ctx, "org-other", fw.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("other org get: %v", err)
	}
	if _, err := f.s.Upload(ctx, f.org, "esp32-devkit", "1.2.0", f.sign(image), bytes.NewReader(image)); !errors.Is(err, ErrExists) {
		t.Fatalf("same version again: %v", err)
	}
}

func TestUploadRefuses(t *testing.T) {
	f := setup(t)
	image := []byte("firmware image")
	good := f.sign(image)
	big := make([]byte, MaxImage+1)
	for name, c := range map[string]struct {
		board, version string
		sig, image     []byte
		want           error
	}{
		"bad signature": {"esp32-devkit", "1.0.0", f.sign([]byte("other")), image, ErrBadSignature},
		"garbage sig":   {"esp32-devkit", "1.0.0", []byte("x"), image, ErrBadSignature},
		"unknown board": {"nope", "1.0.0", good, image, ErrUnknownBoard},
		"bad version":   {"esp32-devkit", "v1", good, image, ErrBadVersion},
		"long version":  {"esp32-devkit", "1.0.0-" + strings.Repeat("a", 40), good, image, ErrBadVersion},
		"empty":         {"esp32-devkit", "1.0.0", good, nil, ErrEmpty},
		"too large":     {"esp32-devkit", "1.0.0", good, big, ErrTooLarge},
	} {
		if _, err := f.s.Upload(ctx, f.org, c.board, c.version, c.sig, bytes.NewReader(c.image)); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
	if l, _ := f.s.List(ctx, f.org, ""); len(l) != 0 {
		t.Fatalf("refused uploads left rows: %+v", l)
	}
	left, _ := filepath.Glob(filepath.Join(f.dir, "*", "*"))
	if len(left) != 0 {
		t.Fatalf("refused uploads left files: %v", left)
	}

	off := New(f.s.pool, nil, f.dir)
	if _, err := off.Upload(ctx, f.org, "esp32-devkit", "1.0.0", good, bytes.NewReader(image)); !errors.Is(err, ErrDisabled) || off.Enabled() {
		t.Fatalf("disabled: %v", err)
	}
}
