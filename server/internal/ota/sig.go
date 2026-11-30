// Package ota stores signed firmware images and serves them to devices
package ota

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"crypto/x509"
	"encoding/pem"
	"errors"
)

func ParsePublicKey(pemBytes []byte) (*ecdsa.PublicKey, error) {
	b, _ := pem.Decode(pemBytes)
	if b == nil || b.Type != "PUBLIC KEY" {
		return nil, errors.New("ota: want a PEM PUBLIC KEY block")
	}
	k, err := x509.ParsePKIXPublicKey(b.Bytes)
	if err != nil {
		return nil, err
	}
	pub, ok := k.(*ecdsa.PublicKey)
	if !ok || pub.Curve != elliptic.P256() {
		return nil, errors.New("ota: the public key must be ECDSA P-256")
	}
	return pub, nil
}

// ParsePrivateKey reads the build key: PKCS #8 PEM "PRIVATE KEY", ECDSA P-256 (machiotsign keygen's format).
func ParsePrivateKey(pemBytes []byte) (*ecdsa.PrivateKey, error) {
	b, _ := pem.Decode(pemBytes)
	if b == nil || b.Type != "PRIVATE KEY" {
		return nil, errors.New("ota: want a PEM PRIVATE KEY block (PKCS #8)")
	}
	k, err := x509.ParsePKCS8PrivateKey(b.Bytes)
	if err != nil {
		return nil, err
	}
	priv, ok := k.(*ecdsa.PrivateKey)
	if !ok || priv.Curve != elliptic.P256() {
		return nil, errors.New("ota: the build key must be ECDSA P-256")
	}
	return priv, nil
}

func Verify(pub *ecdsa.PublicKey, digest [sha256.Size]byte, sig []byte) bool {
	return ecdsa.VerifyASN1(pub, digest[:], sig)
}
