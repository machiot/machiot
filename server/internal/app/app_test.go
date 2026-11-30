package app

import (
	"testing"
	"time"

	"go.uber.org/fx"

	"github.com/machiot/machiot/server/internal/config"
)

// TestGraphIsComplete checks every dependency is provided, without running
// any constructor (so no database is needed).
func TestGraphIsComplete(t *testing.T) {
	cfg := config.Config{
		Server: config.Server{Addr: ":0", PublicURL: "http://localhost:8443", DevMode: true, ShutdownTimeout: time.Second},
		DB:     config.DB{URL: "postgres://unused", MaxConns: 1},
		Log:    config.Log{Level: "info", Format: "json"},
	}
	if err := fx.ValidateApp(Options(cfg)); err != nil {
		t.Fatal(err)
	}
}

func TestDevModeDefaultsThePlainListener(t *testing.T) {
	dev := config.Config{
		Server:    config.Server{DevMode: true},
		Transport: config.Transport{MQTT: config.MQTT{Enabled: true, Addr: ":8883"}},
	}
	withTLS := dev
	withTLS.Server.TLS = config.TLS{CertFile: "cert.pem", KeyFile: "key.pem"}
	halfTLS := dev
	halfTLS.Server.TLS = config.TLS{CertFile: "cert.pem"}
	withPlain := dev
	withPlain.Transport.MQTT.PlainAddr = ":1884"
	prod := dev
	prod.Server.DevMode = false
	off := dev
	off.Transport.MQTT.Enabled = false

	for _, tc := range []struct {
		name      string
		cfg       config.Config
		want      string
		defaulted bool
	}{
		{"dev without a listener", dev, "127.0.0.1:1883", true},
		{"dev with TLS", withTLS, "", false},
		{"dev with half a TLS pair", halfTLS, "", false},
		{"dev with plain_addr", withPlain, ":1884", false},
		{"production", prod, "", false},
		{"mqtt disabled", off, "", false},
	} {
		got, ok := withDevListener(tc.cfg)
		if got.Transport.MQTT.PlainAddr != tc.want || ok != tc.defaulted {
			t.Errorf("%s: plain_addr = %q, defaulted = %v; want %q, %v", tc.name, got.Transport.MQTT.PlainAddr, ok, tc.want, tc.defaulted)
		}
	}
}
