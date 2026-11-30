package app

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/machiot/machiot/profiles"
	"github.com/machiot/machiot/server/internal/config"
	"github.com/machiot/machiot/server/internal/devices"
	"github.com/machiot/machiot/server/internal/ota"
	"github.com/machiot/machiot/server/internal/sim"
)

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); !ok(); time.Sleep(100 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

// TestOTAEndToEnd rolls 1.1.0 out to two simulated devices; the second one
// reverts.
func TestOTAEndToEnd(t *testing.T) {
	// ota.start's URL comes from server.public_url, so listen first.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	ia := startIsolationWith(t, func(c *config.Config) {
		c.Server.PublicURL = "http://" + ln.Addr().String()
		c.OTA = config.OTA{StorageDir: dir, RollbackWindow: 2 * time.Minute, MaxConcurrent: 50}
	})
	go http.Serve(ln, ia.srv.Config.Handler) //nolint:errcheck // returns when ln closes
	t.Cleanup(func() { ln.Close() })

	ctx := context.Background()
	devs := devices.NewService(ia.pool, time.Hour)
	tok, err := devs.CreateToken(ctx, ia.a.org, "esp32-devkit", "ota-rollback")
	if err != nil {
		t.Fatal(err)
	}
	second, err := devs.Provision(ctx, tok.Value, "esp32-devkit", "1.0.0")
	if err != nil {
		t.Fatal(err)
	}

	// The upload route is tested in 6c; store the image directly, in the
	// directory the server reads.
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	image := bytes.Repeat([]byte("fw"), 4096)
	digest := sha256.Sum256(image)
	sig, err := ecdsa.SignASN1(rand.Reader, key, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	fw, err := ota.New(ia.pool, &key.PublicKey, dir).Upload(ctx, ia.a.org, "esp32-devkit", "1.1.0", sig, bytes.NewReader(image))
	if err != nil {
		t.Fatal(err)
	}

	prof, err := profiles.Load("esp32-devkit")
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range []sim.Options{
		{DeviceID: ia.a.device, Secret: ia.a.deviceSecret},
		{DeviceID: second.DeviceID, Secret: second.Secret, OTARollback: true},
	} {
		o.URL, o.Profile, o.FW = "ws"+ia.srv.URL[len("http"):]+"/v1/device/ws", prof, "1.0.0"
		s, err := sim.Start(o)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.Close)
	}
	until(t, "both devices online", func() bool {
		for _, id := range []string{ia.a.device, second.DeviceID} {
			if st, b := ia.send(t, ia.a, "cookie", "GET", "/api/v1/devices/"+id, ""); st != 200 || !strings.Contains(b, `"online":true`) {
				return false
			}
		}
		return true
	})

	st, b := ia.send(t, ia.a, "cookie", "POST", "/api/v1/rollouts",
		fmt.Sprintf(`{"firmware_id":%q,"devices":[%q,%q]}`, fw.ID, ia.a.device, second.DeviceID))
	if st != http.StatusCreated {
		t.Fatalf("create rollout: %d %s", st, b)
	}
	var ro struct {
		ID     string         `json:"id"`
		Status string         `json:"status"`
		Jobs   map[string]int `json:"jobs"`
	}
	_ = json.Unmarshal([]byte(b), &ro)
	until(t, "the rollout to finish", func() bool {
		_, b := ia.send(t, ia.a, "cookie", "GET", "/api/v1/rollouts/"+ro.ID, "")
		_ = json.Unmarshal([]byte(b), &ro)
		return ro.Status == "done"
	})
	if ro.Jobs["succeeded"] != 1 || ro.Jobs["rolled_back"] != 1 {
		t.Fatalf("jobs %v, want one succeeded and one rolled_back", ro.Jobs)
	}
	_, b = ia.send(t, ia.a, "cookie", "GET", "/api/v1/devices/"+ia.a.device, "")
	if !strings.Contains(b, `"fw_version":"1.1.0"`) {
		t.Fatalf("updated device: %s", b)
	}
}
