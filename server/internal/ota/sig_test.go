package ota

import (
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/pem"
	"testing"
)

// testKey returns a fresh P-256 key and its public half as PEM.
func testKey(t *testing.T) (*ecdsa.PrivateKey, []byte) {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(&k.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	return k, pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})
}

func sign(t *testing.T, k *ecdsa.PrivateKey, image []byte) []byte {
	t.Helper()
	d := sha256.Sum256(image)
	sig, err := ecdsa.SignASN1(rand.Reader, k, d[:])
	if err != nil {
		t.Fatal(err)
	}
	return sig
}

func TestVerify(t *testing.T) {
	k, pubPEM := testKey(t)
	pub, err := ParsePublicKey(pubPEM)
	if err != nil {
		t.Fatal(err)
	}
	image := []byte("firmware image")
	sig := sign(t, k, image)
	if !Verify(pub, sha256.Sum256(image), sig) {
		t.Fatal("a good signature failed")
	}
	if Verify(pub, sha256.Sum256([]byte("firmware imagE")), sig) {
		t.Fatal("a signature verified for other bytes")
	}
	other, _ := testKey(t)
	if Verify(pub, sha256.Sum256(image), sign(t, other, image)) {
		t.Fatal("another key's signature verified")
	}
}

func TestParsePublicKeyRefuses(t *testing.T) {
	p384, _ := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	der384, _ := x509.MarshalPKIXPublicKey(&p384.PublicKey)
	x, _ := ecdh.X25519().GenerateKey(rand.Reader)
	derX, _ := x509.MarshalPKIXPublicKey(x.PublicKey())
	for name, in := range map[string][]byte{
		"not pem": []byte("hello"),
		"p384":    pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der384}),
		"x25519":  pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: derX}),
		"private": pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der384}),
	} {
		if _, err := ParsePublicKey(in); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
