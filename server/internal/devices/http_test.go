package devices

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/machiot/machiot/server/internal/config"
)

func post(t *testing.T, h http.Handler, body string) (int, map[string]any) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/device/provision", strings.NewReader(body)))
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("response is not JSON: %q", rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q", ct)
	}
	return rec.Code, out
}

func TestProvisionEndpoint(t *testing.T) {
	s, org := newService(t)
	eps := map[string]string{"mqtt": "mqtts://iot.example.com:8883"}
	h := ProvisionHandler(s, eps, slog.New(slog.DiscardHandler))
	tok := mustToken(t, s, org, "esp32-devkit", "lab-1")
	body := `{"token":"` + tok.Value + `","board":"esp32-devkit","fw":"1.0.0"}`

	code, out := post(t, h, body)
	if code != http.StatusOK {
		t.Fatalf("status %d: %v", code, out)
	}
	id, _ := out["device_id"].(string)
	secret, _ := out["secret"].(string)
	if len(id) != 26 || len(secret) != 43 {
		t.Fatalf("bad identity %v", out)
	}
	if got := out["endpoints"].(map[string]any)["mqtt"]; got != "mqtts://iot.example.com:8883" {
		t.Fatalf("endpoints = %v", out["endpoints"])
	}
	if _, err := s.Authenticate(ctx, id, secret); err != nil {
		t.Fatalf("returned credentials do not authenticate: %v", err)
	}

	code, out = post(t, h, body)
	if code != http.StatusUnauthorized || out["code"] != "invalid_token" {
		t.Fatalf("reuse: %d %v", code, out)
	}
}

func TestProvisionEndpointErrors(t *testing.T) {
	s, org := newService(t)
	h := ProvisionHandler(s, map[string]string{}, slog.New(slog.DiscardHandler))
	tok := mustToken(t, s, org, "esp32-devkit", "")
	tests := []struct {
		name, body string
		status     int
		code       string
	}{
		{"not json", `{`, http.StatusBadRequest, "invalid_request"},
		{"unknown field", `{"token":"x","board":"esp32-devkit","extra":1}`, http.StatusBadRequest, "invalid_request"},
		{"missing token", `{"board":"esp32-devkit"}`, http.StatusBadRequest, "invalid_request"},
		{"trailing data", `{"token":"x","board":"esp32-devkit"} {}`, http.StatusBadRequest, "invalid_request"},
		{"unknown board", `{"token":"` + tok.Value + `","board":"no-such-board"}`, http.StatusUnprocessableEntity, "unknown_board"},
		{"board mismatch", `{"token":"` + tok.Value + `","board":"esp8266-nodemcu"}`, http.StatusUnprocessableEntity, "board_mismatch"},
		{"bad token", `{"token":"nope","board":"esp32-devkit"}`, http.StatusUnauthorized, "invalid_token"},
		{"too large", `{"token":"` + strings.Repeat("x", 5000) + `","board":"esp32-devkit"}`, http.StatusRequestEntityTooLarge, "body_too_large"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, out := post(t, h, tt.body)
			if code != tt.status || out["code"] != tt.code {
				t.Fatalf("got %d %v, want %d %s", code, out, tt.status, tt.code)
			}
			if _, ok := out["details"].(map[string]any); !ok {
				t.Fatalf("error body lacks details object: %v", out)
			}
		})
	}
}

func TestEndpoints(t *testing.T) {
	prod := config.Config{
		Server: config.Server{PublicURL: "https://iot.example.com",
			TLS: config.TLS{CertFile: "cert.pem", KeyFile: "key.pem"}},
		Transport: config.Transport{
			MQTT:     config.MQTT{Enabled: true, Addr: ":8883"},
			WS:       config.Toggle{Enabled: true},
			HTTPPoll: config.HTTPPoll{Enabled: true},
		},
	}
	dev := config.Config{
		Server: config.Server{PublicURL: "http://localhost:8443", DevMode: true},
		Transport: config.Transport{
			MQTT: config.MQTT{Enabled: true, Addr: ":8883", PlainAddr: ":1883"},
			WS:   config.Toggle{Enabled: true},
		},
	}
	devNoPlain := dev
	devNoPlain.Transport.MQTT.PlainAddr = ""
	disabled := prod
	disabled.Transport.MQTT.Enabled = false

	tests := []struct {
		name string
		cfg  config.Config
		want map[string]string
	}{
		{"production", prod, map[string]string{
			"mqtt": "mqtts://iot.example.com:8883",
			"ws":   "wss://iot.example.com/v1/device/ws",
			"http": "https://iot.example.com/v1/device",
		}},
		{"dev plaintext", dev, map[string]string{"mqtt": "mqtt://localhost:1883", "ws": "ws://localhost:8443/v1/device/ws"}},
		{"dev without plain_addr or TLS", devNoPlain, map[string]string{"ws": "ws://localhost:8443/v1/device/ws"}},
		{"mqtt disabled", disabled, map[string]string{
			"ws":   "wss://iot.example.com/v1/device/ws",
			"http": "https://iot.example.com/v1/device",
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Endpoints(tt.cfg)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != len(tt.want) {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
			for k, v := range tt.want {
				if got[k] != v {
					t.Errorf("%s = %q, want %q", k, got[k], v)
				}
			}
		})
	}
}
