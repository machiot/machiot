package config

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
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
	Version   string    `mapstructure:"-"`
}

type Server struct {
	Addr            string        `mapstructure:"addr"`
	PublicURL       string        `mapstructure:"public_url"`
	TLS             TLS           `mapstructure:"tls"`
	DevMode         bool          `mapstructure:"dev_mode"`
	ShutdownTimeout time.Duration `mapstructure:"shutdown_timeout"`
	LocalAddr       string        `mapstructure:"local_addr"`
	TrustedProxies  []string      `mapstructure:"trusted_proxies"`
}

func (s Server) Proxies() []netip.Prefix {
	var out []netip.Prefix
	for _, v := range s.TrustedProxies {
		if p, ok := parseProxy(v); ok {
			out = append(out, p)
		}
	}
	return out
}

func parseProxy(v string) (netip.Prefix, bool) {
	v = strings.TrimSpace(v)
	if p, err := netip.ParsePrefix(v); err == nil {
		return p.Masked(), true
	}
	if a, err := netip.ParseAddr(v); err == nil {
		a = a.Unmap()
		return netip.PrefixFrom(a, a.BitLen()), true
	}
	return netip.Prefix{}, false
}

type Panels struct {
	PublicSharing string `mapstructure:"public_sharing"`
}

type TLS struct {
	CertFile     string `mapstructure:"cert_file"`
	KeyFile      string `mapstructure:"key_file"`
	DeviceCAFile string `mapstructure:"device_ca_file"`
}

type DB struct {
	URL         string `mapstructure:"url"`
	URLFile     string `mapstructure:"url_file"`
	MaxConns    int32  `mapstructure:"max_conns"`
	AutoMigrate bool   `mapstructure:"auto_migrate"`
}

type Transport struct {
	MQTT     MQTT     `mapstructure:"mqtt"`
	WS       Toggle   `mapstructure:"ws"`
	HTTPPoll HTTPPoll `mapstructure:"httppoll"`
}

type MQTT struct {
	Enabled      bool          `mapstructure:"enabled"`
	Addr         string        `mapstructure:"addr"`
	PlainAddr    string        `mapstructure:"plain_addr"`
	KeepaliveMax time.Duration `mapstructure:"keepalive_max"`
}

type Toggle struct {
	Enabled bool `mapstructure:"enabled"`
}

type HTTPPoll struct {
	Enabled  bool          `mapstructure:"enabled"`
	MaxWait  time.Duration `mapstructure:"max_wait"`
	MaxBatch int           `mapstructure:"max_batch"`
}

type Devices struct {
	ProvisioningTokenTTL time.Duration `mapstructure:"provisioning_token_ttl"`
	OfflineAfter         time.Duration `mapstructure:"offline_after"`
}

type Auth struct {
	SessionTTL time.Duration `mapstructure:"session_ttl"`
	Require2FA bool          `mapstructure:"require_2fa"`
}

type Commands struct {
	DefaultTTL time.Duration `mapstructure:"default_ttl"`
	MaxTTL     time.Duration `mapstructure:"max_ttl"`
}

type Limits struct {
	DeviceMsgsPerSec    int `mapstructure:"device_msgs_per_sec"`
	DeviceBurst         int `mapstructure:"device_burst"`
	MaxEnvelopeBytes    int `mapstructure:"max_envelope_bytes"`
	LoginAttemptsPerMin int `mapstructure:"login_attempts_per_min"`
	APIRequestsPerMin   int `mapstructure:"api_requests_per_min"`
}

type Log struct {
	Level  string `mapstructure:"level"`
	Format string `mapstructure:"format"`
}

type Metrics struct {
	Enabled bool   `mapstructure:"enabled"`
	Addr    string `mapstructure:"addr"`
}

type Telemetry struct {
	Retention        time.Duration `mapstructure:"retention"`
	MaxKeysPerDevice int           `mapstructure:"max_keys_per_device"`
}

type OTA struct {
	PublicKeyFile  string        `mapstructure:"public_key_file"`
	BuildKeyFile   string        `mapstructure:"build_key_file"`
	RollbackWindow time.Duration `mapstructure:"rollback_window"`
	StorageDir     string        `mapstructure:"storage_dir"`
	MaxConcurrent  int           `mapstructure:"max_concurrent"`
}

type Grafana struct {
	URL string `mapstructure:"url"`
}

type FWBuild struct {
	URL       string `mapstructure:"url"`
	TokenFile string `mapstructure:"token_file"`
	Token     string `mapstructure:"-"`
}

type Updates struct {
	Enabled      bool          `mapstructure:"enabled"`
	AutoDownload bool          `mapstructure:"auto_download"`
	CheckEvery   time.Duration `mapstructure:"check_every"`
	Dir          string        `mapstructure:"dir"`
}

var defaults = map[string]any{
	"server.addr":                    ":8443",
	"server.public_url":              "",
	"server.tls.cert_file":           "",
	"server.tls.key_file":            "",
	"server.tls.device_ca_file":      "",
	"server.local_addr":              "",
	"server.trusted_proxies":         "",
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
	for _, v := range c.Server.TrustedProxies {
		if _, ok := parseProxy(v); !ok {
			bad("server.trusted_proxies", "each entry must be an IP address or CIDR such as 10.0.0.0/8")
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

const maxDurationDays = 36500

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
