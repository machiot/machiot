package cli

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// The secret is created once and then reused: regenerating it would lock the
// owner out of an existing database.
func TestLoadSecretIsStable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "db_secret")
	first, err := loadSecret(path)
	if err != nil || len(first) != 48 {
		t.Fatalf("first = %q, %v", first, err)
	}
	again, err := loadSecret(path)
	if err != nil || again != first {
		t.Fatalf("again = %q, %v; want %q", again, err, first)
	}
	if err := os.WriteFile(path, []byte("x'; DROP ROLE postgres; --"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadSecret(path); err == nil {
		t.Fatal("non-hex secret accepted; it is inlined into CREATE ROLE")
	}
}

// The CA is made once and kept (devices trust it); the server certificate
// chains to it, and the CA fits the firmware's serial setup line.
func TestDesktopTLS(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	if err := desktopTLS(dir, true, now); err != nil {
		t.Fatal(err)
	}
	caPEM, _ := os.ReadFile(filepath.Join(dir, "ca.pem"))
	if n := base64.StdEncoding.EncodedLen(len(pemDER(caPEM))); n > 768 { // kMaxCaB64 in iot_provision.h
		t.Fatalf("CA is %d base64 characters, the firmware takes 768", n)
	}
	if err := desktopTLS(dir, true, now); err != nil {
		t.Fatal(err)
	}
	if again, _ := os.ReadFile(filepath.Join(dir, "ca.pem")); string(again) != string(caPEM) {
		t.Fatal("CA replaced on reissue")
	}
	pair, err := tls.LoadX509KeyPair(filepath.Join(dir, "server.pem"), filepath.Join(dir, "server.key"))
	if err != nil {
		t.Fatal(err)
	}
	leaf, _ := x509.ParseCertificate(pair.Certificate[0])
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(caPEM)
	for _, ip := range lanIPs() {
		if _, err := leaf.Verify(x509.VerifyOptions{Roots: pool, DNSName: ip.String()}); err != nil {
			t.Errorf("%s: %v", ip, err)
		}
		if !slices.Contains(leaf.DNSNames, ip.String()) {
			t.Errorf("%s missing from DNS names (mbedTLS 2.x and BearSSL check only those)", ip)
		}
	}
	if _, err := leaf.Verify(x509.VerifyOptions{Roots: pool, DNSName: "localhost"}); err != nil {
		t.Error(err)
	}
}
