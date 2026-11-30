package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"

	"github.com/machiot/machiot/server/internal/devices"
	"github.com/machiot/machiot/server/internal/orgs"
	"github.com/machiot/machiot/server/internal/users"
)

// TestDeviceAPI reads the device list through the real router with a
// browser session, and checks that cookie writes still need the CSRF header.
func TestDeviceAPI(t *testing.T) {
	cfg := serveConfig(t)
	cfg.Auth.SessionTTL = time.Hour
	var svc *users.Service
	var reg *devices.Service
	var org orgs.Default
	var h http.Handler
	a := fxtest.New(t, Options(cfg), fx.Populate(&svc, &reg, &org, &h))
	a.RequireStart()
	defer a.RequireStop()

	ctx := context.Background()
	if _, err := svc.Add(ctx, org.ID, "admin@example.com", authPW, users.Admin); err != nil {
		t.Fatal(err)
	}
	tok, err := reg.CreateToken(ctx, org.ID, "esp32-devkit", "lab-1")
	if err != nil {
		t.Fatal(err)
	}
	p, err := reg.Provision(ctx, tok.Value, "esp32-devkit", "1.0.0")
	if err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(h)
	defer srv.Close()
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar}
	do := func(method, path, body string) (int, map[string]any) {
		t.Helper()
		req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		res, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var m map[string]any
		_ = json.NewDecoder(res.Body).Decode(&m)
		return res.StatusCode, m
	}

	if st, _ := do("GET", "/api/v1/devices", ""); st != http.StatusUnauthorized {
		t.Fatalf("signed out: %d, want 401", st)
	}
	if st, m := do("POST", "/api/v1/auth/login", `{"email":"admin@example.com","password":"`+authPW+`"}`); st != http.StatusOK {
		t.Fatalf("login: %d %v", st, m)
	}
	st, m := do("GET", "/api/v1/devices", "")
	list, _ := m["devices"].([]any)
	if st != http.StatusOK || len(list) != 1 || list[0].(map[string]any)["id"] != p.DeviceID {
		t.Fatalf("list: %d %v", st, m)
	}
	// A cookie write without X-CSRF-Token is refused before the handler runs.
	if st, _ := do("POST", "/api/v1/provisioning-tokens", `{"board":"esp32-devkit"}`); st != http.StatusForbidden {
		t.Fatalf("POST without CSRF: %d, want 403", st)
	}
}
