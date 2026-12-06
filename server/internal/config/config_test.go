package config

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spf13/pflag"
	"github.com/spf13/viper"
)

// minimal sets the environment for the smallest valid configuration.
func minimal(t *testing.T) {
	t.Helper()
	t.Setenv("MACHIOT_SERVER_PUBLIC_URL", "http://localhost:8443")
	t.Setenv("MACHIOT_SERVER_DEV_MODE", "true")
	t.Setenv("MACHIOT_DB_URL", "postgres://machiotd:secret@localhost:5432/machiotd")
}

func TestDefaults(t *testing.T) {
	minimal(t)
	c, err := Load(viper.New(), "")
	if err != nil {
		t.Fatal(err)
	}
	checks := []struct {
		name      string
		got, want any
	}{
		{"server.addr", c.Server.Addr, ":8443"},
		{"server.shutdown_timeout", c.Server.ShutdownTimeout, 30 * time.Second},
		{"db.max_conns", c.DB.MaxConns, int32(20)},
		{"db.auto_migrate", c.DB.AutoMigrate, true},
		{"transport.mqtt.enabled", c.Transport.MQTT.Enabled, true},
		{"transport.mqtt.addr", c.Transport.MQTT.Addr, ":8883"},
		{"transport.mqtt.plain_addr", c.Transport.MQTT.PlainAddr, ""},
		{"transport.mqtt.keepalive_max", c.Transport.MQTT.KeepaliveMax, 120 * time.Second},
		{"commands.default_ttl", c.Commands.DefaultTTL, 30 * time.Second},
		{"commands.max_ttl", c.Commands.MaxTTL, 24 * time.Hour},
		{"limits.device_msgs_per_sec", c.Limits.DeviceMsgsPerSec, 20},
		{"limits.device_burst", c.Limits.DeviceBurst, 40},
		{"limits.max_envelope_bytes", c.Limits.MaxEnvelopeBytes, 4096},
		{"limits.login_attempts_per_min", c.Limits.LoginAttemptsPerMin, 10},
		{"limits.api_requests_per_min", c.Limits.APIRequestsPerMin, 600},
		{"transport.ws.enabled", c.Transport.WS.Enabled, true},
		{"transport.httppoll.enabled", c.Transport.HTTPPoll.Enabled, true},
		{"mcp.enabled", c.MCP.Enabled, true},
		{"panels.public_sharing", c.Panels.PublicSharing, "off"},
		{"transport.httppoll.max_wait", c.Transport.HTTPPoll.MaxWait, 60 * time.Second},
		{"transport.httppoll.max_batch", c.Transport.HTTPPoll.MaxBatch, 16},
		{"devices.offline_after", c.Devices.OfflineAfter, 90 * time.Second},
		{"devices.provisioning_token_ttl", c.Devices.ProvisioningTokenTTL, 15 * time.Minute},
		{"auth.session_ttl", c.Auth.SessionTTL, 12 * time.Hour},
		{"auth.require_2fa", c.Auth.Require2FA, false},
		{"log.level", c.Log.Level, "info"},
		{"log.format", c.Log.Format, "json"},
		{"metrics.enabled", c.Metrics.Enabled, true},
		{"metrics.addr", c.Metrics.Addr, "127.0.0.1:9090"},
		{"telemetry.retention", c.Telemetry.Retention, 90 * 24 * time.Hour},
		{"telemetry.max_keys_per_device", c.Telemetry.MaxKeysPerDevice, 256},
		{"ota.public_key_file", c.OTA.PublicKeyFile, ""},
		{"ota.rollback_window", c.OTA.RollbackWindow, 120 * time.Second},
		{"ota.storage_dir", c.OTA.StorageDir, "./data/firmware"},
		{"ota.max_concurrent", c.OTA.MaxConcurrent, 50},
		{"fwbuild.url", c.FWBuild.URL, ""},
		{"fwbuild.token_file", c.FWBuild.TokenFile, ""},
		{"server.dev_mode (from env)", c.Server.DevMode, true},
	}
	for _, ch := range checks {
		if ch.got != ch.want {
			t.Errorf("%s = %v, want %v", ch.name, ch.got, ch.want)
		}
	}
}

func TestFileThenEnvPrecedence(t *testing.T) {
	minimal(t)
	file := filepath.Join(t.TempDir(), "machiot.yaml")
	yaml := "server:\n  addr: \":9000\"\nlog:\n  level: debug\n"
	if err := os.WriteFile(file, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MACHIOT_LOG_LEVEL", "warn")
	c, err := Load(viper.New(), file)
	if err != nil {
		t.Fatal(err)
	}
	if c.Server.Addr != ":9000" {
		t.Errorf("server.addr = %q, want the file's :9000", c.Server.Addr)
	}
	if c.Log.Level != "warn" {
		t.Errorf("log.level = %q, want the environment's warn", c.Log.Level)
	}
}

func TestFlagOverridesEnv(t *testing.T) {
	minimal(t)
	t.Setenv("MACHIOT_SERVER_ADDR", ":6000")
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	fs.String("addr", ":8443", "")
	if err := fs.Parse([]string{"--addr", ":7000"}); err != nil {
		t.Fatal(err)
	}
	v := viper.New()
	if err := v.BindPFlag("server.addr", fs.Lookup("addr")); err != nil {
		t.Fatal(err)
	}
	c, err := Load(v, "")
	if err != nil {
		t.Fatal(err)
	}
	if c.Server.Addr != ":7000" {
		t.Errorf("server.addr = %q, want the flag's :7000", c.Server.Addr)
	}
}

func TestDBURLFromFile(t *testing.T) {
	minimal(t)
	t.Setenv("MACHIOT_DB_URL", "")
	file := filepath.Join(t.TempDir(), "db_url")
	if err := os.WriteFile(file, []byte("postgres://from-file/machiotd\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MACHIOT_DB_URL_FILE", file)
	c, err := Load(viper.New(), "")
	if err != nil {
		t.Fatal(err)
	}
	if c.DB.URL != "postgres://from-file/machiotd" {
		t.Errorf("db.url = %q", c.DB.URL)
	}
}

func TestValidateReportsEveryBadKey(t *testing.T) {
	t.Setenv("MACHIOT_LOG_LEVEL", "loud")
	t.Setenv("MACHIOT_TRANSPORT_MQTT_ADDR", "8883")
	t.Setenv("MACHIOT_TRANSPORT_MQTT_PLAIN_ADDR", "1883")
	t.Setenv("MACHIOT_TRANSPORT_MQTT_KEEPALIVE_MAX", "0s")
	t.Setenv("MACHIOT_COMMANDS_DEFAULT_TTL", "48h")
	t.Setenv("MACHIOT_LIMITS_DEVICE_MSGS_PER_SEC", "0")
	t.Setenv("MACHIOT_LIMITS_DEVICE_BURST", "0")
	t.Setenv("MACHIOT_LIMITS_MAX_ENVELOPE_BYTES", "5000")
	t.Setenv("MACHIOT_LIMITS_LOGIN_ATTEMPTS_PER_MIN", "0")
	t.Setenv("MACHIOT_LIMITS_API_REQUESTS_PER_MIN", "0")
	t.Setenv("MACHIOT_TELEMETRY_RETENTION", "1h")
	t.Setenv("MACHIOT_TELEMETRY_MAX_KEYS_PER_DEVICE", "0")
	t.Setenv("MACHIOT_OTA_ROLLBACK_WINDOW", "5s")
	t.Setenv("MACHIOT_OTA_STORAGE_DIR", " ")
	t.Setenv("MACHIOT_OTA_MAX_CONCURRENT", "0")
	t.Setenv("MACHIOT_GRAFANA_URL", "grafana:3000")
	// Viper ignores an empty MACHIOT_METRICS_ADDR, so the empty address comes from the file.
	file := filepath.Join(t.TempDir(), "machiot.yaml")
	if err := os.WriteFile(file, []byte("metrics:\n  addr: \"\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Load(viper.New(), file)
	if err == nil {
		t.Fatal("want validation error")
	}
	for _, key := range []string{
		"server.public_url", "server.tls", "db.url", "log.level", "transport.mqtt.addr",
		"transport.mqtt.plain_addr", "transport.mqtt.keepalive_max", "commands.default_ttl",
		"limits.device_msgs_per_sec", "limits.device_burst", "limits.max_envelope_bytes",
		"limits.login_attempts_per_min", "limits.api_requests_per_min", "metrics.addr",
		"telemetry.retention", "telemetry.max_keys_per_device",
		"ota.rollback_window", "ota.storage_dir", "ota.max_concurrent", "grafana.url",
	} {
		if !strings.Contains(err.Error(), key) {
			t.Errorf("error does not mention %s: %v", key, err)
		}
	}
}

func TestPlainMQTTOnlyInDevMode(t *testing.T) {
	minimal(t)
	t.Setenv("MACHIOT_TRANSPORT_MQTT_PLAIN_ADDR", ":1883")
	c, err := Load(viper.New(), "")
	if err != nil {
		t.Fatalf("plain_addr in dev mode must be valid: %v", err)
	}
	if c.Transport.MQTT.PlainAddr != ":1883" {
		t.Fatalf("plain_addr = %q", c.Transport.MQTT.PlainAddr)
	}
	t.Setenv("MACHIOT_SERVER_DEV_MODE", "false")
	t.Setenv("MACHIOT_SERVER_TLS_CERT_FILE", "cert.pem")
	t.Setenv("MACHIOT_SERVER_TLS_KEY_FILE", "key.pem")
	_, err = Load(viper.New(), "")
	if err == nil || !strings.Contains(err.Error(), "transport.mqtt.plain_addr: is allowed only when server.dev_mode is true") {
		t.Fatalf("want plain_addr error outside dev mode, got %v", err)
	}
}

// The local listener is plaintext, so it must never be reachable from the network.
func TestLocalAddrIsLoopbackOnly(t *testing.T) {
	minimal(t)
	for addr, ok := range map[string]bool{"127.0.0.1:8444": true, "localhost:8444": true, "[::1]:8444": true,
		":8444": false, "0.0.0.0:8444": false, "192.168.1.5:8444": false, "8444": false} {
		t.Setenv("MACHIOT_SERVER_LOCAL_ADDR", addr)
		_, err := Load(viper.New(), "")
		if (err == nil) != ok {
			t.Errorf("local_addr %q: err = %v, want ok=%v", addr, err, ok)
		}
	}
}

func TestTLSNotRequiredInDevMode(t *testing.T) {
	minimal(t)
	if _, err := Load(viper.New(), ""); err != nil {
		t.Fatalf("dev mode must not require TLS files: %v", err)
	}
	t.Setenv("MACHIOT_SERVER_TLS_CERT_FILE", "cert.pem") // no key file
	if _, err := Load(viper.New(), ""); err == nil || !strings.Contains(err.Error(), "server.tls") {
		t.Fatalf("want server.tls error for a cert without a key in dev mode, got %v", err)
	}
	t.Setenv("MACHIOT_SERVER_TLS_CERT_FILE", "")
	t.Setenv("MACHIOT_SERVER_DEV_MODE", "false")
	if _, err := Load(viper.New(), ""); err == nil || !strings.Contains(err.Error(), "server.tls") {
		t.Fatalf("want server.tls error outside dev mode, got %v", err)
	}
}

func TestPrintRedactsDatabasePassword(t *testing.T) {
	minimal(t)
	v := viper.New()
	c, err := Load(v, "")
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	Print(&buf, v, c)
	out := buf.String()
	if strings.Contains(out, "secret") {
		t.Fatalf("password leaked:\n%s", out)
	}
	if !strings.Contains(out, "db.url = postgres://machiotd:REDACTED@localhost:5432/machiotd") {
		t.Fatalf("redacted url missing:\n%s", out)
	}
	if !strings.Contains(out, "server.addr = :8443") {
		t.Fatalf("defaults missing:\n%s", out)
	}
}

func TestRedactKeywordDSN(t *testing.T) {
	if got := redactURL("host=db user=machiotd password=hunter2"); got != "REDACTED" {
		t.Fatalf("got %q", got)
	}
}

func TestValidateHTTPPoll(t *testing.T) {
	for _, tc := range []struct{ env, val, key string }{
		{"MACHIOT_TRANSPORT_HTTPPOLL_MAX_WAIT", "61s", "transport.httppoll.max_wait"},
		{"MACHIOT_TRANSPORT_HTTPPOLL_MAX_BATCH", "17", "transport.httppoll.max_batch"},
		{"MACHIOT_DEVICES_OFFLINE_AFTER", "1s", "devices.offline_after"},
	} {
		t.Run(tc.key, func(t *testing.T) {
			minimal(t)
			t.Setenv(tc.env, tc.val)
			_, err := Load(viper.New(), "")
			key := tc.key
			if err == nil || !strings.Contains(err.Error(), key) {
				t.Fatalf("want an error naming %s, got %v", key, err)
			}
			t.Setenv("MACHIOT_TRANSPORT_HTTPPOLL_ENABLED", "false")
			if _, err := Load(viper.New(), ""); err != nil {
				t.Fatalf("checked although httppoll is disabled: %v", err)
			}
		})
	}
}

func TestValidatePanelsPublicSharing(t *testing.T) {
	for _, v := range []string{"off", "view", "full"} {
		minimal(t)
		t.Setenv("MACHIOT_PANELS_PUBLIC_SHARING", v)
		if _, err := Load(viper.New(), ""); err != nil {
			t.Fatalf("%s: %v", v, err)
		}
	}
	minimal(t)
	t.Setenv("MACHIOT_PANELS_PUBLIC_SHARING", "on")
	if _, err := Load(viper.New(), ""); err == nil || !strings.Contains(err.Error(), "panels.public_sharing") {
		t.Fatalf("want an error naming panels.public_sharing, got %v", err)
	}
}

func TestDurationsAcceptDays(t *testing.T) {
	for in, want := range map[string]time.Duration{"180d": 180 * 24 * time.Hour, "36h": 36 * time.Hour, "1500m": 25 * time.Hour} {
		minimal(t)
		t.Setenv("MACHIOT_TELEMETRY_RETENTION", in)
		c, err := Load(viper.New(), "")
		if err != nil {
			t.Fatalf("%s: %v", in, err)
		}
		if c.Telemetry.Retention != want {
			t.Errorf("%s = %v, want %v", in, c.Telemetry.Retention, want)
		}
	}
	for _, in := range []string{"1.5d", "d", "ninety", "36501d"} {
		minimal(t)
		t.Setenv("MACHIOT_TELEMETRY_RETENTION", in)
		if _, err := Load(viper.New(), ""); err == nil {
			t.Errorf("%q: Load succeeded, want an error", in)
		}
	}
}

func TestGrafanaURL(t *testing.T) {
	minimal(t)
	cfg, err := Load(viper.New(), "")
	if err != nil || cfg.Grafana.URL != "" {
		t.Fatalf("default: %q %v", cfg.Grafana.URL, err)
	}
	t.Setenv("MACHIOT_GRAFANA_URL", "http://grafana:3000")
	if cfg, err = Load(viper.New(), ""); err != nil || cfg.Grafana.URL != "http://grafana:3000" {
		t.Fatalf("set: %q %v", cfg.Grafana.URL, err)
	}
}

func TestFWBuildTokenFile(t *testing.T) {
	minimal(t)
	file := filepath.Join(t.TempDir(), "fwbuild_token")
	if err := os.WriteFile(file, []byte("s3cret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MACHIOT_FWBUILD_URL", "http://fwbuild:8080")
	t.Setenv("MACHIOT_FWBUILD_TOKEN_FILE", file)
	c, err := Load(viper.New(), "")
	if err != nil {
		t.Fatal(err)
	}
	if c.FWBuild.Token != "s3cret" {
		t.Fatalf("token = %q", c.FWBuild.Token)
	}
}

func TestFWBuildValidate(t *testing.T) {
	minimal(t)
	t.Setenv("MACHIOT_FWBUILD_URL", "fwbuild:8080")
	if _, err := Load(viper.New(), ""); err == nil || !strings.Contains(err.Error(), "fwbuild.url") {
		t.Fatalf("err = %v", err)
	}
	t.Setenv("MACHIOT_FWBUILD_URL", "http://fwbuild:8080")
	if _, err := Load(viper.New(), ""); err == nil || !strings.Contains(err.Error(), "fwbuild.token_file") {
		t.Fatalf("err = %v", err)
	}
}
