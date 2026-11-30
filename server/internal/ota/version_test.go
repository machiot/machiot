package ota

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestUploadVersionLimit(t *testing.T) {
	f := setup(t)
	image := []byte("firmware image")
	good := f.sign(image)
	// The device stores at most 31 characters (kMaxVer); "1.0.0-" is 6 characters.
	ok31 := "1.0.0-" + strings.Repeat("a", 25)
	if _, err := f.s.Upload(ctx, f.org, "esp32-devkit", ok31, good, bytes.NewReader(image)); err != nil {
		t.Fatalf("31-character version: %v", err)
	}
	long32 := "1.0.0-" + strings.Repeat("a", 26)
	if _, err := f.s.Upload(ctx, f.org, "esp32-devkit", long32, good, bytes.NewReader(image)); !errors.Is(err, ErrBadVersion) {
		t.Fatalf("32-character version: %v, want ErrBadVersion", err)
	}
}
