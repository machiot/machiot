package ota

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"testing"

	"github.com/machiot/machiot/server/internal/orgs"
	"github.com/machiot/machiot/server/internal/store/storetest"
)

func TestStoreBuilt(t *testing.T) {
	pool := storetest.New(t)
	org, err := orgs.EnsureDefault(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	s := New(pool, nil, t.TempDir())
	if _, err := s.StoreBuilt(ctx, org.ID, "esp32-devkit", "1.2.0+0a1b2c3d", nil, []byte("img")); !errors.Is(err, ErrNoBuildKey) {
		t.Fatalf("without a key: %v", err)
	}
	s.WithBuildKey(key)
	if b, _ := pem.Decode(s.BuildPublicPEM()); b == nil || b.Type != "PUBLIC KEY" {
		t.Fatalf("BuildPublicPEM: %q", s.BuildPublicPEM())
	}

	recipe := json.RawMessage(`{"board":"esp32-devkit","transport":"mqtt","features":[],"log":1,"accept_build_key":true}`)
	image := bytes.Repeat([]byte("fw"), 100)
	fw, err := s.StoreBuilt(ctx, org.ID, "esp32-devkit", "1.2.0+0a1b2c3d", recipe, image)
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(image)
	if !Verify(&key.PublicKey, digest, fw.Signature) {
		t.Fatal("not signed with the build key")
	}
	got, err := s.ByVersion(ctx, org.ID, "esp32-devkit", "1.2.0+0a1b2c3d")
	if err != nil || got.ID != fw.ID || string(got.Recipe) != `{"log": 1, "board": "esp32-devkit", "features": [], "transport": "mqtt", "accept_build_key": true}` {
		t.Fatalf("ByVersion: %+v %v", got, err) // jsonb text output reorders keys
	}
	if _, err := s.StoreBuilt(ctx, org.ID, "esp32-devkit", "1.2.0+0a1b2c3d", recipe, image); !errors.Is(err, ErrExists) {
		t.Fatalf("again: %v, want ErrExists", err)
	}
	if _, err := s.ByVersion(ctx, org.ID, "esp32-devkit", "9.9.9"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}

	der, _ := x509.MarshalPKCS8PrivateKey(key)
	back, err := ParsePrivateKey(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	if err != nil || !back.Equal(key) {
		t.Fatalf("ParsePrivateKey: %v", err)
	}
	if _, err := ParsePrivateKey([]byte("nope")); err == nil {
		t.Fatal("ParsePrivateKey accepted garbage")
	}
}

func TestVersionAcceptsBuildHash(t *testing.T) {
	for v, ok := range map[string]bool{"1.2.0": true, "1.2.0-rc.1": true, "1.2.0+0a1b2c3d": true,
		"1.2.0-rc.1+0a1b2c3d": true, "1.2.0+0A1B2C3D": false, "1.2.0+0a1b": false, "dev": false} {
		if versionRE.MatchString(v) != ok {
			t.Errorf("%q: match %v, want %v", v, !ok, ok)
		}
	}
}
