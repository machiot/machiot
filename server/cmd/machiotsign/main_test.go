package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/machiot/machiot/server/internal/ota"
)

func TestKeygenAndSign(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "ota")
	var out bytes.Buffer
	if err := run([]string{"keygen", "-out", base}, &out); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"keygen", "-out", base}, &out); err == nil {
		t.Fatal("keygen overwrote an existing key")
	}
	if fi, err := os.Stat(base + ".pem"); err != nil || fi.Mode().Perm()&0o077 != 0 && os.PathSeparator == '/' {
		t.Fatalf("private key file: %v %v", fi, err)
	}

	image := filepath.Join(dir, "fw.bin")
	if err := os.WriteFile(image, []byte("firmware image"), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := run([]string{"sign", "-key", base + ".pem", image}, &out); err != nil {
		t.Fatal(err)
	}
	priv, _ := os.ReadFile(base + ".pem")
	if strings.Contains(out.String(), "PRIVATE") || bytes.Contains(out.Bytes(), priv) {
		t.Fatal("sign printed the private key")
	}
	digest := sha256.Sum256([]byte("firmware image"))
	if !strings.Contains(out.String(), "size 14") {
		t.Fatalf("output %q", out.String())
	}

	b64, _ := os.ReadFile(image + ".sig")
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(b64)))
	if err != nil {
		t.Fatal(err)
	}
	pubPEM, _ := os.ReadFile(base + ".pub.pem")
	pub, err := ota.ParsePublicKey(pubPEM)
	if err != nil {
		t.Fatal(err)
	}
	if !ota.Verify(pub, digest, sig) {
		t.Fatal("machiotsign's signature does not verify")
	}
}
