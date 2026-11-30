// Command machiotsign creates the OTA signing key pair and signs firmware images.
// Keep the private key offline; the server only needs <base>.pub.pem.
package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
)

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "machiotsign:", err)
		os.Exit(1)
	}
}

const usage = "usage: machiotsign keygen -out <base> | machiotsign sign -key <base>.pem <image>"

func run(args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	fs := flag.NewFlagSet(args[0], flag.ContinueOnError)
	switch args[0] {
	case "keygen":
		base := fs.String("out", "", "write <out>.pem (private) and <out>.pub.pem (public)")
		if err := fs.Parse(args[1:]); err != nil || *base == "" {
			return errors.New(usage)
		}
		return keygen(*base, out)
	case "sign":
		key := fs.String("key", "", "the private key file")
		if err := fs.Parse(args[1:]); err != nil || *key == "" || fs.NArg() != 1 {
			return errors.New(usage)
		}
		return sign(*key, fs.Arg(0), out)
	}
	return errors.New(usage)
}

func keygen(base string, out io.Writer) error {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	priv, err := x509.MarshalPKCS8PrivateKey(k)
	if err != nil {
		return err
	}
	pub, err := x509.MarshalPKIXPublicKey(&k.PublicKey)
	if err != nil {
		return err
	}
	if err := create(base+".pem", 0o600, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: priv})); err != nil {
		return err
	}
	if err := create(base+".pub.pem", 0o644, pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pub})); err != nil {
		return err
	}
	fmt.Fprintf(out, "wrote %s.pem (keep it offline) and %s.pub.pem (ota.public_key_file)\n", base, base)
	return nil
}

// create writes a new file and refuses to replace an existing one.
func create(path string, mode os.FileMode, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func sign(keyFile, image string, out io.Writer) error {
	b, err := os.ReadFile(keyFile)
	if err != nil {
		return err
	}
	block, _ := pem.Decode(b)
	if block == nil || block.Type != "PRIVATE KEY" {
		return fmt.Errorf("%s: not a PEM PRIVATE KEY", keyFile)
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	k, ok := parsed.(*ecdsa.PrivateKey)
	if err != nil || !ok || k.Curve != elliptic.P256() {
		return fmt.Errorf("%s: not an ECDSA P-256 key", keyFile)
	}
	data, err := os.ReadFile(image)
	if err != nil {
		return err
	}
	digest := sha256.Sum256(data)
	sig, err := ecdsa.SignASN1(rand.Reader, k, digest[:])
	if err != nil {
		return err
	}
	if err := os.WriteFile(image+".sig", []byte(base64.StdEncoding.EncodeToString(sig)+"\n"), 0o644); err != nil {
		return err
	}
	fmt.Fprintf(out, "sha256 %x  size %d\nwrote %s.sig\n", digest, len(data), image)
	return nil
}
