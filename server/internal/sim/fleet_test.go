package sim

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFleetFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fleet.json")
	if cs, err := LoadFleet(path); err != nil || len(cs) != 0 {
		t.Fatalf("missing file: %v, %v", cs, err)
	}
	want := []Creds{{DeviceID: "a", Secret: "s1", Board: "esp32-devkit"}, {DeviceID: "b", Secret: "s2", Board: "esp32-devkit"}}
	if err := SaveFleet(path, want); err != nil {
		t.Fatal(err)
	}
	got, err := LoadFleet(path)
	if err != nil || len(got) != 2 || got[1].DeviceID != "b" || got[1].Secret != "s2" {
		t.Fatalf("got %+v, %v", got, err)
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm()&0o077 != 0 && os.PathSeparator == '/' {
		t.Fatalf("mode %v, want 0600", fi.Mode().Perm())
	}
}
