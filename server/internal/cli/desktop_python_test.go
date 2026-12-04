package cli

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"
)

func tgz(t *testing.T, name, body string) *bytes.Buffer {
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	tw.Write([]byte(body))
	tw.Close()
	gz.Close()
	return &b
}

func TestUntar(t *testing.T) {
	dir := t.TempDir()
	if err := untar(tgz(t, "python/bin/python3", "hi"), dir); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "python", "bin", "python3")); string(b) != "hi" {
		t.Fatalf("got %q", b)
	}
	if err := untar(tgz(t, "../escape", "x"), dir); err == nil {
		t.Fatal("a path outside dir was accepted")
	}
}
