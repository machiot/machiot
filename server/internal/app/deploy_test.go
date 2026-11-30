package app

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/machiot/machiot/profiles"
	"github.com/machiot/machiot/server/internal/config"
	"github.com/machiot/machiot/server/internal/sim"
)

// fakeFWBuild answers every build with "done" and a canned image, and counts builds.
type fakeFWBuild struct {
	mu     sync.Mutex
	builds int
}

func (f *fakeFWBuild) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case r.URL.Path == "/version":
		_ = json.NewEncoder(w).Encode(map[string]string{"version": "1.2.0"})
	case r.Method == http.MethodPost && r.URL.Path == "/builds":
		f.builds++
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(map[string]string{"id": "b1"})
	case r.URL.Path == "/builds/b1":
		_ = json.NewEncoder(w).Encode(map[string]string{"state": "done", "log_tail": "built"})
	case r.URL.Path == "/builds/b1/image":
		_, _ = w.Write([]byte(strings.Repeat("fw", 4096)))
	default:
		http.NotFound(w, r)
	}
}

func TestDeployEndToEnd(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	fake := &fakeFWBuild{}
	fb := httptest.NewServer(fake)
	t.Cleanup(fb.Close)
	dir := t.TempDir()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	der, _ := x509.MarshalPKCS8PrivateKey(key)
	keyFile := filepath.Join(dir, "build.pem")
	if err := os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	tokFile := filepath.Join(dir, "token")
	_ = os.WriteFile(tokFile, []byte("t"), 0o600)
	ia := startIsolationWith(t, func(c *config.Config) {
		c.Server.PublicURL = "http://" + ln.Addr().String()
		c.OTA = config.OTA{StorageDir: filepath.Join(dir, "fw"), BuildKeyFile: keyFile, RollbackWindow: 2 * time.Minute, MaxConcurrent: 50}
		c.FWBuild = config.FWBuild{URL: fb.URL, TokenFile: tokFile, Token: "t"}
		c.Version = "1.2.0"
	})
	go http.Serve(ln, ia.srv.Config.Handler) //nolint:errcheck // returns when ln closes
	t.Cleanup(func() { ln.Close() })

	prof, err := profiles.Load("esp32-devkit")
	if err != nil {
		t.Fatal(err)
	}
	s, err := sim.Start(sim.Options{DeviceID: ia.a.device, Secret: ia.a.deviceSecret, Profile: prof, FW: "1.0.0",
		URL: "ws" + ia.srv.URL[len("http"):] + "/v1/device/ws"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)

	recipe := `{"recipe":{"board":"esp32-devkit","transport":"ws","features":["pins","telem","taskman","i2c"],"log":1,"accept_build_key":true},"loop":false}`
	deploy := func() string {
		t.Helper()
		st, b := ia.send(t, ia.a, "cookie", "POST", "/api/v1/devices/"+ia.a.device+"/deploys", recipe)
		if st != http.StatusAccepted {
			t.Fatalf("deploy: %d %s", st, b)
		}
		var d struct{ Version string }
		_ = json.Unmarshal([]byte(b), &d)
		until(t, "the deploy to finish", func() bool {
			_, b := ia.send(t, ia.a, "cookie", "GET", "/api/v1/devices/"+ia.a.device+"/deploy", "")
			if strings.Contains(b, `"stage":"failed"`) {
				t.Fatalf("deploy failed: %s", b)
			}
			return strings.Contains(b, `"stage":"done"`)
		})
		return d.Version
	}
	v := deploy()
	if _, b := ia.send(t, ia.a, "cookie", "GET", "/api/v1/devices/"+ia.a.device, ""); !strings.Contains(b, `"fw_version":"`+v+`"`) {
		t.Fatalf("device after deploy: %s", b)
	}
	if again := deploy(); again != v || fake.builds != 1 {
		t.Fatalf("second deploy: version %s (want %s), %d builds (want 1: cached)", again, v, fake.builds)
	}
	if st, b := ia.send(t, ia.b, "cookie", "GET", "/api/v1/devices/"+ia.a.device+"/deploy", ""); st != http.StatusNotFound {
		t.Fatalf("another org reads the deploy: %d %s", st, b)
	}
}
