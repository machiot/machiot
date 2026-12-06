// Package config loads machiotd configuration (docs/server/configuration.md).
// Modules receive the typed Config through Fx and never read Viper directly.
package config

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-viper/mapstructure/v2"
	"github.com/spf13/viper"
)

// Config is the typed server configuration.
type Config struct {
	Server    Server    `mapstructure:"server"`
	DB        DB        `mapstructure:"db"`
	Transport Transport `mapstructure:"transport"`
	Devices   Devices   `mapstructure:"devices"`
	Auth      Auth      `mapstructure:"auth"`
	Commands  Commands  `mapstructure:"commands"`
	Limits    Limits    `mapstructure:"limits"`
	Log       Log       `mapstructure:"log"`
	Metrics   Metrics   `mapstructure:"metrics"`
	Telemetry Telemetry `mapstructure:"telemetry"`
	OTA       OTA       `mapstructure:"ota"`
	Grafana   Grafana   `mapstructure:"grafana"`
	FWBuild   FWBuild   `mapstructure:"fwbuild"`
	Updates   Updates   `mapstructure:"updates"`
	MCP       Toggle    `mapstructure:"mcp"`
	Panels    Panels    `mapstructure:"panels"`
	// Version is the machiotd build version. It is set by cli, not read from config.
	Version string `mapstructure:"-"`
}

// Server is the HTTPS listener.
type Server struct {
	Addr            string        `mapstructure:"addr"`
	PublicURL       string        `mapstructure:"public_url"`
	TLS             TLS           `mapstructure:"tls"`
	DevMode         bool          `mapstructure:"dev_mode"`
	ShutdownTimeout time.Duration `mapstructure:"shutdown_timeout"`
	// LocalAddr is an extra plaintext listener for a browser on this machine, loopback only. Desktop mode
	// uses it: Web Serial (USB flashing) needs a secure origin, and http://localhost is one.
	LocalAddr string `mapstructure:"local_addr"`
}

// Panels caps what panels may share publicly.
type Panels struct {
	// PublicSharing is off (no public links), view (control widgets only Hidden) or full.
	PublicSharing string `mapstructure:"public_sharing"`
}

// TLS holds PEM file paths.
type TLS struct {
	CertFile string `mapstructure:"cert_file"`
	KeyFile  string `mapstructure:"key_file"`
	// DeviceCAFile is a private CA (PEM) that the dashboard's USB flasher gives a device in serial setup,
	// for a certificate release firmware does not trust by default. Desktop mode sets it.
	DeviceCAFile string `mapstructure:"device_ca_file"`
}

// DB is the PostgreSQL connection.
type DB struct {
	URL         string `mapstructure:"url"`
	URLFile     string `mapstructure:"url_file"`
	MaxConns    int32  `mapstructure:"max_conns"`
	AutoMigrate bool   `mapstructure:"auto_migrate"`
}

// Transport lists the device transports.
type Transport struct {
	MQTT     MQTT     `mapstructure:"mqtt"`
	WS       Toggle   `mapstructure:"ws"`
	HTTPPoll HTTPPoll `mapstructure:"httppoll"`
}

// MQTT is the embedded broker. It listens with TLS on Addr when server.tls is
// configured, and in plaintext on PlainAddr (dev_mode only) when set.
type MQTT struct {
	Enabled      bool          `mapstructure:"enabled"`
	Addr         string        `mapstructure:"addr"`
	PlainAddr    string        `mapstructure:"plain_addr"`
	KeepaliveMax time.Duration `mapstructure:"keepalive_max"`
}

// Toggle enables or disables a transport.
type Toggle struct {
	Enabled bool `mapstructure:"enabled"`
}

// HTTPPoll is the HTTP polling transport (protocol §7.3).
type HTTPPoll struct {
	Enabled  bool          `mapstructure:"enabled"`
	MaxWait  time.Duration `mapstructure:"max_wait"`  // longest long-poll; devices ask for ≤ this
	MaxBatch int           `mapstructure:"max_batch"` // envelopes per uplink request
}

// Devices configures the device registry.
type Devices struct {
	ProvisioningTokenTTL time.Duration `mapstructure:"provisioning_token_ttl"`
	OfflineAfter         time.Duration `mapstructure:"offline_after"` // presence timeout for transports without connection state
}

// Auth configures user sessions and sign-in.
type Auth struct {
	SessionTTL time.Duration `mapstructure:"session_ttl"`
	Require2FA bool          `mapstructure:"require_2fa"`
}

// Commands configures command expiry.
type Commands struct {
	DefaultTTL time.Duration `mapstructure:"default_ttl"`
	MaxTTL     time.Duration `mapstructure:"max_ttl"`
}

// Limits bounds what one device may send (protocol §2, §6.4).
type Limits struct {
	DeviceMsgsPerSec    int `mapstructure:"device_msgs_per_sec"`
	DeviceBurst         int `mapstructure:"device_burst"`
	MaxEnvelopeBytes    int `mapstructure:"max_envelope_bytes"`
	LoginAttemptsPerMin int `mapstructure:"login_attempts_per_min"` // per IP: sign-in, provisioning, bad API tokens
	APIRequestsPerMin   int `mapstructure:"api_requests_per_min"`   // per API token or signed-in user, on Allow routes
}

// Log configures structured logging.
type Log struct {
	Level  string `mapstructure:"level"`
	Format string `mapstructure:"format"`
}

// Metrics is the Prometheus endpoint. It is never served on the public
// listener: the numbers cover every organisation.
type Metrics struct {
	Enabled bool   `mapstructure:"enabled"`
	Addr    string `mapstructure:"addr"`
}

// Telemetry is device telemetry storage.
type Telemetry struct {
	// Retention: partitions whose month ended longer ago than this are
	// dropped, so data is kept for at least Retention and at most a month more.
	Retention        time.Duration `mapstructure:"retention"`
	MaxKeysPerDevice int           `mapstructure:"max_keys_per_device"`
}

// OTA is firmware updates.
type OTA struct {
	// PublicKeyFile is the PEM ECDSA P-256 public key that uploaded images
	// must verify against. Empty: OTA is off and uploads are refused.
	PublicKeyFile string `mapstructure:"public_key_file"`
	// BuildKeyFile is machiotd's PKCS #8 ECDSA P-256 private key for images it builds (deploys). Empty: deploys are off.
	BuildKeyFile   string        `mapstructure:"build_key_file"`
	RollbackWindow time.Duration `mapstructure:"rollback_window"`
	StorageDir     string        `mapstructure:"storage_dir"`
	MaxConcurrent  int           `mapstructure:"max_concurrent"`
}

// Grafana is the chart service machiotd proxies under /grafana/.
type Grafana struct {
	// URL is where machiotd reaches Grafana, e.g. http://grafana:3000.
	// Empty: Grafana is off and /grafana/ answers 404.
	URL string `mapstructure:"url"`
}

// FWBuild is the firmware build service.
type FWBuild struct {
	// URL is where machiotd reaches fwbuild, e.g. http://fwbuild:8080. Empty: loop deploys are off.
	URL string `mapstructure:"url"`
	// TokenFile holds the token fwbuild expects; Load reads it into Token.
	TokenFile string `mapstructure:"token_file"`
	Token     string `mapstructure:"-"`
}

// Updates configures release checking and installer downloads.
type Updates struct {
	Enabled      bool          `mapstructure:"enabled"`
	AutoDownload bool          `mapstructure:"auto_download"`
	CheckEvery   time.Duration `mapstructure:"check_every"`
	Dir          string        `mapstructure:"dir"`
}

// defaults lists every key this version knows. Viper only maps environment
// variables onto known keys, so every key must have an entry here.
var defaults = map[string]any{
	"server.addr":                    ":8443",
	"server.public_url":              "",
	"server.tls.cert_file":           "",
	"server.tls.key_file":            "",
	"server.tls.device_ca_file":      "",
	"server.local_addr":              "",
	"server.dev_mode":                false,
	"server.shutdown_timeout":        "30s",
	"db.url":                         "",
	"db.url_file":                    "",
	"db.max_conns":                   20,
	"db.auto_migrate":                true,
	"transport.mqtt.enabled":         true,
	"transport.mqtt.addr":            ":8883",
	"transport.mqtt.plain_addr":      "",
	"transport.mqtt.keepalive_max":   "120s",
	"transport.ws.enabled":           true,
	"transport.httppoll.enabled":     true,
	"transport.httppoll.max_wait":    "60s",
	"transport.httppoll.max_batch":   16,
	"devices.provisioning_token_ttl": "15m",
	"devices.offline_after":          "90s",
	"auth.session_ttl":               "12h",
	"auth.require_2fa":               false,
	"commands.default_ttl":           "30s",
	"commands.max_ttl":               "24h",
	"limits.device_msgs_per_sec":     20,
	"limits.device_burst":            40,
	"limits.max_envelope_bytes":      4096,
	"limits.login_attempts_per_min":  10,
	"limits.api_requests_per_min":    600,
	"log.level":                      "info",
	"log.format":                     "json",
	"metrics.enabled":                true,
	"metrics.addr":                   "127.0.0.1:9090",
	"telemetry.retention":            "90d",
	"telemetry.max_keys_per_device":  256,
	"ota.public_key_file":            "",
	"ota.build_key_file":             "",
	"ota.rollback_window":            "120s",
	"ota.storage_dir":                "./data/firmware",
	"ota.max_concurrent":             50,
	"grafana.url":                    "",
	"fwbuild.url":                    "",
	"fwbuild.token_file":             "",
	"updates.enabled":                false,
	"updates.auto_download":          false,
	"updates.check_every":            "6h",
	"updates.dir":                    "./data/updates",
	"mcp.enabled":                    true,
	"panels.public_sharing":          "off",
}

// Load reads configuration into v and decodes it. Precedence, lowest first:
// defaults, the config file, MACHIOT_* environment variables, flags bound to v.
// An empty file means machiot.yaml is looked up in . and then /etc/machiotd.
func Load(v *viper.Viper, file string) (Config, error) {
	for k, val := range defaults {
		v.SetDefault(k, val)
	}
	v.SetEnvPrefix("MACHIOT")
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	v.AutomaticEnv()
	if err := readFile(v, file); err != nil {
		return Config{}, err
	}
	var c Config
	// Passing a hook replaces Viper's default pair (string to duration, string
	// to slice), so the slice hook is kept here.
	hook := viper.DecodeHook(mapstructure.ComposeDecodeHookFunc(durationHook, mapstructure.StringToSliceHookFunc(",")))
	if err := v.Unmarshal(&c, hook); err != nil {
		return Config{}, fmt.Errorf("config: %w", err)
	}
	if c.DB.URLFile != "" {
		b, err := os.ReadFile(c.DB.URLFile)
		if err != nil {
			return Config{}, fmt.Errorf("config: db.url_file: %w", err)
		}
		c.DB.URL = strings.TrimSpace(string(b))
	}
	if c.FWBuild.TokenFile != "" {
		b, err := os.ReadFile(c.FWBuild.TokenFile)
		if err != nil {
			return Config{}, fmt.Errorf("config: fwbuild.token_file: %w", err)
		}
		c.FWBuild.Token = strings.TrimSpace(string(b))
	}
	return c, c.Validate()
}

func readFile(v *viper.Viper, file string) error {
	if file != "" {
		v.SetConfigFile(file)
		if err := v.ReadInConfig(); err != nil {
			return fmt.Errorf("config: %w", err)
		}
		return nil
	}
	v.SetConfigName("machiot")
	v.SetConfigType("yaml")
	v.AddConfigPath(".")
	v.AddConfigPath("/etc/machiotd")
	var notFound viper.ConfigFileNotFoundError
	if err := v.ReadInConfig(); err != nil && !errors.As(err, &notFound) {
		return fmt.Errorf("config: %w", err)
	}
	return nil
}

// Validate reports every invalid key at once.
func (c Config) Validate() error {
	var errs []error
	bad := func(key, why string) { errs = append(errs, fmt.Errorf("%s: %s", key, why)) }

	if u, err := url.Parse(c.Server.PublicURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		bad("server.public_url", "must be an http(s) URL such as https://iot.example.com")
	}
	if t := c.Server.TLS; (t.CertFile == "") != (t.KeyFile == "") {
		bad("server.tls", "set both cert_file and key_file, or neither")
	} else if !c.Server.DevMode && t.CertFile == "" {
		bad("server.tls", "cert_file and key_file are required unless server.dev_mode is true")
	}
	if a := c.Server.LocalAddr; a != "" {
		host, _, err := net.SplitHostPort(a)
		if ip := net.ParseIP(host); err != nil || (host != "localhost" && (ip == nil || !ip.IsLoopback())) {
			bad("server.local_addr", "must be a loopback host:port such as 127.0.0.1:8444")
		}
	}
	if c.DB.URL == "" {
		bad("db.url", "is required (or set db.url_file)")
	}
	if c.DB.MaxConns < 1 {
		bad("db.max_conns", "must be at least 1")
	}
	if m := c.Transport.MQTT; m.Enabled {
		if _, _, err := net.SplitHostPort(m.Addr); err != nil {
			bad("transport.mqtt.addr", "must be host:port or :port")
		}
		if m.PlainAddr != "" {
			if !c.Server.DevMode {
				bad("transport.mqtt.plain_addr", "is allowed only when server.dev_mode is true")
			}
			if _, _, err := net.SplitHostPort(m.PlainAddr); err != nil {
				bad("transport.mqtt.plain_addr", "must be host:port or :port")
			}
		}
		if m.KeepaliveMax <= 0 {
			bad("transport.mqtt.keepalive_max", "must be positive")
		}
	}
	if c.Devices.ProvisioningTokenTTL <= 0 {
		bad("devices.provisioning_token_ttl", "must be positive")
	}
	if h := c.Transport.HTTPPoll; h.Enabled {
		if h.MaxWait < time.Second || h.MaxWait > 60*time.Second {
			bad("transport.httppoll.max_wait", "must be between 1s and 60s")
		}
		if h.MaxBatch < 1 || h.MaxBatch > 16 {
			bad("transport.httppoll.max_batch", "must be between 1 and 16")
		}
		if c.Devices.OfflineAfter < 3*time.Second {
			bad("devices.offline_after", "must be at least 3s")
		}
	}
	if c.Commands.DefaultTTL <= 0 {
		bad("commands.default_ttl", "must be positive")
	}
	if c.Commands.MaxTTL <= 0 {
		bad("commands.max_ttl", "must be positive")
	} else if c.Commands.DefaultTTL > c.Commands.MaxTTL {
		bad("commands.default_ttl", "must not exceed commands.max_ttl")
	}
	if c.Limits.DeviceMsgsPerSec < 1 {
		bad("limits.device_msgs_per_sec", "must be at least 1")
	}
	if c.Limits.DeviceBurst < 1 {
		bad("limits.device_burst", "must be at least 1")
	}
	if c.Limits.MaxEnvelopeBytes < 1 || c.Limits.MaxEnvelopeBytes > 4096 {
		bad("limits.max_envelope_bytes", "must be between 1 and 4096 (protocol §2)")
	}
	if c.Limits.LoginAttemptsPerMin < 1 {
		bad("limits.login_attempts_per_min", "must be at least 1")
	}
	if c.Limits.APIRequestsPerMin < 1 {
		bad("limits.api_requests_per_min", "must be at least 1")
	}
	switch c.Log.Level {
	case "debug", "info", "warn", "error":
	default:
		bad("log.level", "must be debug, info, warn or error")
	}
	if c.Log.Format != "json" && c.Log.Format != "text" {
		bad("log.format", "must be json or text")
	}
	if c.Auth.SessionTTL <= 0 {
		bad("auth.session_ttl", "must be greater than 0")
	}
	if c.Metrics.Enabled && c.Metrics.Addr == "" {
		bad("metrics.addr", "required while metrics.enabled (metrics have their own listener)")
	}
	if c.Telemetry.Retention < 24*time.Hour {
		bad("telemetry.retention", "must be at least 1d")
	}
	if c.Telemetry.MaxKeysPerDevice < 1 {
		bad("telemetry.max_keys_per_device", "must be at least 1")
	}
	if c.OTA.RollbackWindow < 30*time.Second {
		bad("ota.rollback_window", "must be at least 30s")
	}
	if strings.TrimSpace(c.OTA.StorageDir) == "" {
		bad("ota.storage_dir", "must be set")
	}
	if c.OTA.MaxConcurrent < 1 {
		bad("ota.max_concurrent", "must be at least 1")
	}
	if c.Grafana.URL != "" {
		if u, err := url.Parse(c.Grafana.URL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			bad("grafana.url", "must be an http(s) URL with a host, or empty")
		}
	}
	if c.FWBuild.URL != "" {
		if u, err := url.Parse(c.FWBuild.URL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			bad("fwbuild.url", "must be an http(s) URL with a host, or empty")
		}
		if c.FWBuild.Token == "" {
			bad("fwbuild.token_file", "is required when fwbuild.url is set, and must not be empty")
		}
	}
	switch c.Panels.PublicSharing {
	case "off", "view", "full":
	default:
		bad("panels.public_sharing", "must be off, view or full")
	}
	if c.Updates.CheckEvery < time.Minute {
		bad("updates.check_every", "must be at least 1m")
	}
	if c.Updates.Enabled && strings.TrimSpace(c.Updates.Dir) == "" {
		bad("updates.dir", "must be set when updates.enabled is true")
	}
	return errors.Join(errs...)
}

// maxDurationDays keeps days*24h inside time.Duration (about 292 years).
const maxDurationDays = 36500

// durationHook decodes a duration string. It accepts everything
// time.ParseDuration does, plus a whole number of days such as "90d".
func durationHook(from, to reflect.Type, data any) (any, error) {
	if from.Kind() != reflect.String || to != reflect.TypeFor[time.Duration]() {
		return data, nil
	}
	s := data.(string)
	if n, ok := strings.CutSuffix(s, "d"); ok {
		days, err := strconv.Atoi(n)
		if err != nil || days < 0 || days > maxDurationDays {
			return nil, fmt.Errorf("invalid duration %q: days must be a whole number from 0 to %d, such as 90d", s, maxDurationDays)
		}
		return time.Duration(days) * 24 * time.Hour, nil
	}
	return time.ParseDuration(s)
}

// Print writes the merged configuration as sorted "key = value" lines with the
// database password redacted.
func Print(w io.Writer, v *viper.Viper, c Config) {
	keys := v.AllKeys()
	sort.Strings(keys)
	for _, k := range keys {
		val := v.Get(k)
		if k == "db.url" {
			val = redactURL(c.DB.URL)
		}
		fmt.Fprintf(w, "%s = %v\n", k, val)
	}
}

// redactURL hides the password in a postgres:// URL. A keyword-style DSN that
// mentions a password is hidden entirely.
func redactURL(s string) string {
	u, err := url.Parse(s)
	if err != nil || u.User == nil {
		if strings.Contains(s, "password") {
			return "REDACTED"
		}
		return s
	}
	if _, ok := u.User.Password(); ok {
		u.User = url.UserPassword(u.User.Username(), "REDACTED")
	}
	return u.String()
}
