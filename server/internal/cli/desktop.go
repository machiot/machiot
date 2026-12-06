package cli

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	embeddedpostgres "github.com/fergusstrange/embedded-postgres"
	"github.com/jackc/pgx/v5"

	"github.com/machiot/machiot/server/internal/progress"
)

// embedded is the private PostgreSQL that --desktop starts. Close stops it.
var embedded *embeddedpostgres.EmbeddedPostgres

// startDesktop starts a private PostgreSQL under dataDir and points the
// configuration at it through MACHIOT_* variables, so no database setup or
// environment is needed. Variables the user already set win, except
// MACHIOT_DB_URL: desktop mode always uses its own database.
//
// It connects as machiotd, a role without SUPERUSER, so Row-Level Security
// binds the owner as in production (docs/server/deployment.md#database-roles).
//
// Devices reach it over TLS at this machine's LAN address with a certificate
// from a private CA (desktopTLS); the browser uses a plaintext listener on
// localhost. serve reissues the certificate, so it follows address changes.
func startDesktop(ctx context.Context, dataDir string, serve, open bool) error {
	if dataDir == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return fmt.Errorf("desktop: %w (pass --data-dir)", err)
		}
		dataDir = filepath.Join(base, "machiot")
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return fmt.Errorf("desktop: %w", err)
	}
	if serve {
		if err := desktopBuilder(dataDir); err != nil {
			return err
		}
	}
	secret, err := loadSecret(filepath.Join(dataDir, "db_secret"))
	if err != nil {
		return err
	}
	if _, ok := os.LookupEnv("MACHIOT_SERVER_TLS_CERT_FILE"); !ok { // the user's own certificate wins
		tlsDir := filepath.Join(dataDir, "tls")
		if err := desktopTLS(tlsDir, serve, time.Now()); err != nil {
			return fmt.Errorf("desktop: tls: %w", err)
		}
		os.Setenv("MACHIOT_SERVER_TLS_CERT_FILE", filepath.Join(tlsDir, "server.pem"))
		os.Setenv("MACHIOT_SERVER_TLS_KEY_FILE", filepath.Join(tlsDir, "server.key"))
		setDefaultEnv("MACHIOT_SERVER_TLS_DEVICE_CA_FILE", filepath.Join(tlsDir, "ca.pem"))
	}
	// Another machiotd --desktop (say, serve) already runs this database: share it.
	if port, ok := runningPort(ctx, dataDir, secret); ok {
		setEnv(dataDir, secret, port)
		return nil
	}
	port, err := freePort()
	if err != nil {
		return err
	}
	logFile, err := os.OpenFile(filepath.Join(dataDir, "postgres.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("desktop: %w", err)
	}
	// The runtime path is wiped on every start, so data and binaries live beside it, not in it.
	pg := embeddedpostgres.NewDatabase(embeddedpostgres.DefaultConfig().
		Version(embeddedpostgres.V16). // what the Compose stacks run
		Port(port).
		Username("postgres").
		Password(secret).
		DataPath(filepath.Join(dataDir, "pgdata")).
		RuntimePath(filepath.Join(dataDir, "pgrun")).
		BinariesPath(filepath.Join(dataDir, "pgbin")).
		CachePath(filepath.Join(dataDir, "pgcache")).
		StartParameters(map[string]string{"listen_addresses": "localhost"}).
		Logger(logFile))
	fmt.Fprintf(os.Stderr, "desktop: starting PostgreSQL in %s (first run downloads it)\n", dataDir)
	if _, err := os.Stat(filepath.Join(dataDir, "pgdata")); err != nil && open { // first start: show progress
		defer startingPage()()
	}
	progress.Start("database", "Starting the database", 0)
	http.DefaultTransport = jarProgress{http.DefaultTransport}
	err = pg.Start()
	http.DefaultTransport = http.DefaultTransport.(jarProgress).RoundTripper
	progress.Finish("database", err)
	if err != nil {
		return fmt.Errorf("desktop: start postgres (log: %s): %w", logFile.Name(), err)
	}
	embedded = pg
	if err := bootstrap(ctx, port, secret); err != nil {
		return err
	}
	setEnv(dataDir, secret, port)
	return nil
}

func setEnv(dataDir, secret string, port uint32) {
	os.Setenv("MACHIOT_DB_URL", appURL(secret, port))
	// ponytail: a DHCP lease change moves the LAN address and strands provisioned devices; a DHCP
	// reservation fixes it (README), mDNS would too.
	setDefaultEnv("MACHIOT_SERVER_PUBLIC_URL", "https://"+net.JoinHostPort(primaryIP(), "8443"))
	setDefaultEnv("MACHIOT_SERVER_LOCAL_ADDR", "127.0.0.1:8444")
	setDefaultEnv("MACHIOT_OTA_STORAGE_DIR", filepath.Join(dataDir, "firmware"))
	setDefaultEnv("MACHIOT_UPDATES_ENABLED", "true")
	setDefaultEnv("MACHIOT_UPDATES_AUTO_DOWNLOAD", "true")
	setDefaultEnv("MACHIOT_UPDATES_DIR", filepath.Join(dataDir, "updates"))
}

func appURL(secret string, port uint32) string {
	return fmt.Sprintf("postgres://machiotd:%s@localhost:%d/machiotd?sslmode=disable", secret, port)
}

// runningPort reports the port of a PostgreSQL already serving dataDir, read
// from postmaster.pid (line 4) and confirmed by connecting. A stale pid file
// fails the connect, and then Start recovers the data directory as usual.
func runningPort(ctx context.Context, dataDir, secret string) (uint32, bool) {
	b, err := os.ReadFile(filepath.Join(dataDir, "pgdata", "postmaster.pid"))
	if err != nil {
		return 0, false
	}
	lines := strings.Split(string(b), "\n")
	if len(lines) < 4 {
		return 0, false
	}
	port, err := strconv.ParseUint(strings.TrimSpace(lines[3]), 10, 16)
	if err != nil {
		return 0, false
	}
	conn, err := pgx.Connect(ctx, appURL(secret, uint32(port)))
	if err != nil {
		return 0, false
	}
	conn.Close(context.Background())
	return uint32(port), true
}

// bootstrap creates the machiotd role and database once, as the superuser.
func bootstrap(ctx context.Context, port uint32, secret string) error {
	conn, err := pgx.Connect(ctx, fmt.Sprintf("postgres://postgres:%s@localhost:%d/postgres?sslmode=disable", secret, port))
	if err != nil {
		return fmt.Errorf("desktop: bootstrap: %w", err)
	}
	defer conn.Close(context.Background())
	var exists bool
	if err := conn.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'machiotd')`).Scan(&exists); err != nil {
		return fmt.Errorf("desktop: bootstrap: %w", err)
	}
	if !exists {
		// CREATEROLE lets the migrations create iotd_rls and iotd_reader. secret is hex, so it is safe to inline.
		if _, err := conn.Exec(ctx, `CREATE ROLE machiotd LOGIN CREATEROLE PASSWORD '`+secret+`'`); err != nil {
			return fmt.Errorf("desktop: bootstrap: %w", err)
		}
	}
	if err := conn.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = 'machiotd')`).Scan(&exists); err != nil {
		return fmt.Errorf("desktop: bootstrap: %w", err)
	}
	if !exists {
		if _, err := conn.Exec(ctx, `CREATE DATABASE machiotd OWNER machiotd`); err != nil {
			return fmt.Errorf("desktop: bootstrap: %w", err)
		}
	}
	return nil
}

// Close stops the firmware builder and the embedded PostgreSQL, if --desktop started them.
func Close() {
	stopBuilder()
	if embedded == nil {
		return
	}
	if err := embedded.Stop(); err != nil {
		fmt.Fprintf(os.Stderr, "desktop: stop postgres: %v\n", err)
	}
	embedded = nil
}

// loadSecret reads the database password from path, creating it on first run.
// Losing it locks you out of the data, so it is never regenerated.
func loadSecret(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err == nil {
		s := strings.TrimSpace(string(b))
		if _, err := hex.DecodeString(s); err != nil || s == "" {
			return "", fmt.Errorf("desktop: %s is not a hex secret", path)
		}
		return s, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("desktop: %w", err)
	}
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("desktop: %w", err)
	}
	s := hex.EncodeToString(raw)
	if err := os.WriteFile(path, []byte(s+"\n"), 0o600); err != nil {
		return "", fmt.Errorf("desktop: %w", err)
	}
	return s, nil
}

// freePort asks the OS for an unused localhost port.
// ponytail: racy between Close and pg start; a fixed port in config if it ever bites.
func freePort() (uint32, error) {
	l, err := net.Listen("tcp", "localhost:0")
	if err != nil {
		return 0, fmt.Errorf("desktop: %w", err)
	}
	defer l.Close()
	return uint32(l.Addr().(*net.TCPAddr).Port), nil
}

func setDefaultEnv(key, val string) {
	if _, ok := os.LookupEnv(key); !ok {
		os.Setenv(key, val)
	}
}

// openBrowser opens the dashboard on localhost (server.local_addr), not the
// public URL: the browser does not trust the private CA, and Web Serial (USB
// flashing) needs a secure origin, which http://localhost is.
func openBrowser(addr string) {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return
	}
	url := "http://localhost:" + port
	var c *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		c = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		c = exec.Command("open", url)
	default:
		c = exec.Command("xdg-open", url)
	}
	if err := c.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "desktop: open %s in your browser (%v)\n", url, err)
		return
	}
	go c.Wait() //nolint:errcheck // reap the launcher; its exit status says nothing useful
	fmt.Fprintf(os.Stderr, "desktop: dashboard at %s\n", url)
}
