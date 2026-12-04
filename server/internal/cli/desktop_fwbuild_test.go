package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/machiot/machiot/server/internal/ota"
	"github.com/machiot/machiot/server/internal/progress"
)

// The builder's inputs: the sources fwbuild runs from, and a build key machiotd can load.
func TestBuilderFiles(t *testing.T) {
	dir := t.TempDir()
	if err := extract(dir); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"fwbuild/server.py", "firmware/platformio.ini", "firmware/scripts/size_gate.py", "firmware/src/loop_gen/loop_gen.cpp"} {
		if _, err := os.Stat(filepath.Join(dir, p)); err != nil {
			t.Error(err)
		}
	}
	key, pub := filepath.Join(dir, "k.pem"), filepath.Join(dir, "k.pub.pem")
	if err := buildKey(key, pub); err != nil {
		t.Fatal(err)
	}
	first, _ := os.ReadFile(key)
	if err := buildKey(key, pub); err != nil {
		t.Fatal(err)
	}
	again, _ := os.ReadFile(key)
	if string(first) != string(again) {
		t.Error("buildKey replaced an existing key")
	}
	if _, err := ota.ParsePrivateKey(first); err != nil {
		t.Error(err)
	}
	b, _ := os.ReadFile(pub)
	if _, err := ota.ParsePublicKey(b); err != nil {
		t.Error(err)
	}
}

func TestPioProgress(t *testing.T) {
	progress.Start("builder", "", 0)
	pioProgress(strings.NewReader("Platform Manager: Installing toolchain-xtensa-esp32 @ 8.4.0\nDownloading 0% 10% 20% 30%\nUnpacking 0% 10% 100%\n"))
	for _, task := range progress.Snapshot() {
		if task.ID == "builder" && (task.Done != 30 || task.Total != 100 || !strings.Contains(task.Label, "toolchain-xtensa-esp32")) {
			t.Fatalf("%+v", task)
		}
	}
}
