package cli

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"time"
)

// desktopTLS keeps a private ECDSA P-256 CA in dir (ca.pem, ca.key) and
// issues server.pem (leaf, then CA) and server.key from it: on reissue, or
// when they are missing. P-256 keeps the CA small enough for the firmware's
// serial setup (kMaxCaB64 in iot_provision.h).
func desktopTLS(dir string, reissue bool, now time.Time) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	ca, caKey, err := loadCA(dir, now)
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(dir, "server.pem")); err == nil && !reissue {
		return nil
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	tmpl := &x509.Certificate{
		SerialNumber: serial(),
		Subject:      pkix.Name{CommonName: "machiotd"},
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.AddDate(1, 0, 0),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{"localhost"},
		IPAddresses:  []net.IP{net.IPv4(127, 0, 0, 1)},
	}
	if h, err := os.Hostname(); err == nil && h != "" {
		tmpl.DNSNames = append(tmpl.DNSNames, h)
	}
	for _, ip := range lanIPs() {
		// The IP as a DNS name too: ESP32 (mbedTLS 2.x) and ESP8266 (BearSSL) match the host against DNS names only.
		tmpl.IPAddresses = append(tmpl.IPAddresses, ip)
		tmpl.DNSNames = append(tmpl.DNSNames, ip.String())
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca, &key.PublicKey, caKey)
	if err != nil {
		return err
	}
	chain := append(pemBlock("CERTIFICATE", der), pemBlock("CERTIFICATE", ca.Raw)...)
	if err := writeKey(filepath.Join(dir, "server.key"), key); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "server.pem"), chain, 0o600)
}

// loadCA reads the CA, creating it on first run. It is never replaced:
// every provisioned device trusts it.
func loadCA(dir string, now time.Time) (*x509.Certificate, *ecdsa.PrivateKey, error) {
	certPath, keyPath := filepath.Join(dir, "ca.pem"), filepath.Join(dir, "ca.key")
	certPEM, err := os.ReadFile(certPath)
	if errors.Is(err, os.ErrNotExist) {
		return newCA(certPath, keyPath, now)
	}
	if err != nil {
		return nil, nil, err
	}
	keyPEM, err := os.ReadFile(keyPath)
	if err != nil {
		return nil, nil, err
	}
	cb, kb := pemDER(certPEM), pemDER(keyPEM)
	cert, err := x509.ParseCertificate(cb)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", certPath, err)
	}
	k, err := x509.ParsePKCS8PrivateKey(kb)
	key, ok := k.(*ecdsa.PrivateKey)
	if err != nil || !ok {
		return nil, nil, fmt.Errorf("%s: not an ECDSA PKCS #8 key", keyPath)
	}
	return cert, key, nil
}

func newCA(certPath, keyPath string, now time.Time) (*x509.Certificate, *ecdsa.PrivateKey, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	tmpl := &x509.Certificate{
		SerialNumber:          serial(),
		Subject:               pkix.Name{CommonName: "machiot desktop CA"},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.AddDate(25, 0, 0),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLenZero:        true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, nil, err
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, nil, err
	}
	if err := writeKey(keyPath, key); err != nil {
		return nil, nil, err
	}
	return cert, key, os.WriteFile(certPath, pemBlock("CERTIFICATE", der), 0o644)
}

func writeKey(path string, key *ecdsa.PrivateKey) error {
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return err
	}
	return os.WriteFile(path, pemBlock("PRIVATE KEY", der), 0o600)
}

func pemBlock(typ string, der []byte) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: typ, Bytes: der})
}

func pemDER(b []byte) []byte {
	if p, _ := pem.Decode(b); p != nil {
		return p.Bytes
	}
	return nil
}

func serial() *big.Int {
	n, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	return n
}

// lanIPs lists this machine's private IPv4 addresses on interfaces that are up.
func lanIPs() []net.IP {
	var ips []net.IP
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && n.IP.IsPrivate() {
				ips = append(ips, n.IP.To4())
			}
		}
	}
	return ips
}

// primaryIP is the LAN address of the default route: a UDP "dial" only picks
// the source address and sends nothing. localhost when offline.
func primaryIP() string {
	c, err := net.Dial("udp", "192.0.2.1:9") // TEST-NET-1, never contacted
	if err != nil {
		return "localhost"
	}
	defer c.Close()
	if ip := c.LocalAddr().(*net.UDPAddr).IP; ip.IsPrivate() {
		return ip.String()
	}
	if ips := lanIPs(); len(ips) > 0 {
		return ips[0].String()
	}
	return "localhost"
}
