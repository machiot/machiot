package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/machiot/machiot/server/internal/ota"
	"github.com/machiot/machiot/server/internal/users"
)

// upload posts a raw image; do() cannot set X-Signature.
func upload(t *testing.T, f *fixture, bearer, query, sig, image string) (int, map[string]any) {
	t.Helper()
	req, _ := http.NewRequest("POST", f.srv.URL+"/api/v1/firmware?"+query, strings.NewReader(image))
	req.Header.Set("Authorization", bearer)
	req.Header.Set("X-Signature", sig)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	var body map[string]any
	_ = json.Unmarshal(b, &body)
	return res.StatusCode, body
}

func TestFirmwareRoutes(t *testing.T) {
	f := testAPI(t)
	admin := f.token(t, users.Admin, users.ScopeOTAWrite, users.ScopeDevicesRead)
	op := f.token(t, users.Operator, users.ScopeOTAWrite)
	image := "firmware image"
	q := "board=esp32-devkit&version=1.2.0"

	if st, _ := upload(t, f, op, q, f.sign([]byte(image)), image); st != http.StatusForbidden {
		t.Fatalf("operator upload: %d, want 403", st)
	}
	for name, c := range map[string]struct {
		query, sig string
		status     int
		code       string
	}{
		"bad signature": {q, f.sign([]byte("other")), 422, "bad_signature"},
		"not base64":    {q, "%%%", 422, "bad_signature"},
		"bad version":   {"board=esp32-devkit&version=v1", f.sign([]byte(image)), 400, "invalid_request"},
		"unknown board": {"board=nope&version=1.0.0", f.sign([]byte(image)), 400, "invalid_request"},
	} {
		if st, body := upload(t, f, admin, c.query, c.sig, image); st != c.status || body["code"] != c.code {
			t.Errorf("%s: %d %v", name, st, body)
		}
	}
	st, fw := upload(t, f, admin, q, f.sign([]byte(image)), image)
	if st != http.StatusCreated || fw["size"] != float64(14) || fw["version"] != "1.2.0" {
		t.Fatalf("upload: %d %v", st, fw)
	}
	if st, body := upload(t, f, admin, q, f.sign([]byte(image)), image); st != 409 || body["code"] != "already_exists" {
		t.Fatalf("same version: %d %v", st, body)
	}

	viewer := f.token(t, users.Viewer, users.ScopeDevicesRead)
	r := do(t, f.srv, "GET", "/api/v1/firmware?board=esp32-devkit", viewer, "")
	if list, _ := r.body["firmware"].([]any); r.status != 200 || len(list) != 1 {
		t.Fatalf("list: %d %v", r.status, r.body)
	}
	if r := do(t, f.srv, "GET", "/api/v1/firmware/"+fw["id"].(string), viewer, ""); r.status != 200 || r.body["sha256"] != fw["sha256"] {
		t.Fatalf("get: %d %v", r.status, r.body)
	}
	if r := do(t, f.srv, "GET", "/api/v1/firmware/nope", viewer, ""); r.status != 404 || r.body["code"] != "not_found" {
		t.Fatalf("unknown: %d %v", r.status, r.body)
	}
}

func TestFirmwareDisabledWithoutKey(t *testing.T) {
	f := testAPI(t)
	d := f.deps
	d.Firmware = ota.New(nil, nil, "") // no ota.public_key_file: Upload answers ErrDisabled before it touches the pool
	r := chi.NewRouter()
	for _, rt := range Routes(d) {
		r.Method(rt.Method, rt.Pattern, rt.Handler)
	}
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	f.srv = srv
	admin := f.token(t, users.Admin, users.ScopeOTAWrite)

	// No X-Signature: the disabled check comes before the signature is decoded.
	req, _ := http.NewRequest("POST", srv.URL+"/api/v1/firmware?board=esp32-devkit&version=1.0.0", strings.NewReader("x"))
	req.Header.Set("Authorization", admin)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var body map[string]any
	b, _ := io.ReadAll(res.Body)
	_ = json.Unmarshal(b, &body)
	if res.StatusCode != http.StatusConflict || body["code"] != "ota_disabled" {
		t.Fatalf("upload without a key: %d %v, want 409 ota_disabled", res.StatusCode, body)
	}
}

func TestFirmwareTooLarge(t *testing.T) {
	f := testAPI(t)
	admin := f.token(t, users.Admin, users.ScopeOTAWrite, users.ScopeDevicesRead)
	viewer := f.token(t, users.Viewer, users.ScopeDevicesRead)
	image := strings.Repeat("a", ota.MaxImage+1)

	st, body := upload(t, f, admin, "board=esp32-devkit&version=1.0.0", f.sign([]byte(image)), image)
	if st != http.StatusRequestEntityTooLarge || body["code"] != "body_too_large" {
		t.Fatalf("oversize upload: %d %v, want 413 body_too_large", st, body)
	}
	if r := do(t, f.srv, "GET", "/api/v1/firmware?board=esp32-devkit", viewer, ""); r.status != 200 || len(r.body["firmware"].([]any)) != 0 {
		t.Fatalf("list after refused upload: %d %v, want no rows", r.status, r.body)
	}
}
