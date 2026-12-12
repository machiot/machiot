package cli

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	embeddedpostgres "github.com/fergusstrange/embedded-postgres"
	"github.com/jackc/pgx/v5"

	"github.com/machiot/machiot/server/internal/progress"
)

type Desktop struct {
	pg            *pgCtl
	localAddr     string
	usedPorts     map[uint32]bool
	browserOpened bool

	mu           sync.Mutex
	builder      *exec.Cmd
	builderStdin io.WriteCloser
	stopped      bool
}

type pgCtl struct {
	bin, data string
	log       *os.File
}

func (p *pgCtl) run(args ...string) error {
	c := exec.Command(p.bin, append(args, "-D", p.data)...)
	c.Stdout, c.Stderr = p.log, p.log
	detach(c)
	return c.Run()
}

func prepare(dataDir string, pg *pgCtl, port uint32, secret string) error {
	_, errBin := os.Stat(pg.bin)
	_, errData := os.Stat(filepath.Join(pg.data, "PG_VERSION"))
	if errBin == nil && errData == nil {
		return nil
	}
	lib := embeddedpostgres.NewDatabase(embeddedpostgres.DefaultConfig().
		Version(embeddedpostgres.V16).
		Port(port).
		Username("postgres").
		Password(secret).
		DataPath(pg.data).
		RuntimePath(filepath.Join(dataDir, "pgrun")).
		BinariesPath(filepath.Join(dataDir, "pgbin")).
		CachePath(filepath.Join(dataDir, "pgcache")).
		StartParameters(map[string]string{"listen_addresses": "localhost"}).
		Logger(pg.log))
	http.DefaultTransport = jarProgress{http.DefaultTransport}
	err := lib.Start()
	http.DefaultTransport = http.DefaultTransport.(jarProgress).RoundTripper
	if err != nil {
		return err
	}
	return lib.Stop()
}

func (d *Desktop) start(ctx context.Context, dataDir, localAddr string, serve, open bool) error {
	d.localAddr = localAddr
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
		if err := d.startBuilder(ctx, dataDir); err != nil {
			return err
		}
	}
	secret, err := loadSecret(filepath.Join(dataDir, "db_secret"))
	if err != nil {
		return err
	}
	if _, ok := os.LookupEnv("MACHIOT_SERVER_TLS_CERT_FILE"); !ok {
		tlsDir := filepath.Join(dataDir, "tls")
		if err := desktopTLS(tlsDir, serve, time.Now()); err != nil {
			return fmt.Errorf("desktop: tls: %w", err)
		}
		os.Setenv("MACHIOT_SERVER_TLS_CERT_FILE", filepath.Join(tlsDir, "server.pem"))
		os.Setenv("MACHIOT_SERVER_TLS_KEY_FILE", filepath.Join(tlsDir, "server.key"))
		setDefaultEnv("MACHIOT_SERVER_TLS_DEVICE_CA_FILE", filepath.Join(tlsDir, "ca.pem"))
	}
	logFile, err := os.OpenFile(filepath.Join(dataDir, "postgres.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("desktop: %w", err)
	}
	pg := &pgCtl{
		bin:  filepath.Join(dataDir, "pgbin", "bin", exe("pg_ctl")),
		data: filepath.Join(dataDir, "pgdata"),
		log:  logFile,
	}
	if port, ok := runningPort(ctx, dataDir, secret); ok {
		if serve && addrFree(d.localAddr) {
			d.pg = pg
		}
		setEnv(dataDir, secret, port)
		return nil
	}
	port, err := d.freePort()
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "desktop: starting PostgreSQL in %s (first run downloads it)\n", dataDir)
	if _, err := os.Stat(pg.data); err != nil && open {
		defer d.startingPage()()
	}
	progress.Start("database", "Starting the database", 0)
	err = prepare(dataDir, pg, port, secret)
	if err == nil {
		err = pg.run("start", "-w", "-t", "300", "-o", fmt.Sprintf(`-p %d -c listen_addresses="localhost"`, port))
	}
	progress.Finish("database", err)
	if err != nil {
		return fmt.Errorf("desktop: start postgres (log: %s): %w", logFile.Name(), err)
	}
	d.pg = pg
	if err := bootstrap(ctx, port, secret); err != nil {
		return err
	}
	setEnv(dataDir, secret, port)
	return nil
}

func setEnv(dataDir, secret string, port uint32) {
	os.Setenv("MACHIOT_DB_URL", appURL(secret, port))
	// ponytail: a DHCP lease change moves the LAN address and strands provisioned devices; a DHCP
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
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, appURL(secret, uint32(port)))
	if err != nil {
		return 0, false
	}
	conn.Close(context.Background())
	return uint32(port), true
}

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

func (d *Desktop) Close() {
	d.stopBuilder()
	if d.pg == nil {
		return
	}
	if err := d.pg.run("stop", "-w", "-m", "fast"); err != nil {
		fmt.Fprintf(os.Stderr, "desktop: stop postgres: %v\n", err)
	}
	d.pg = nil
}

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

// ponytail: racy between Close and pg start; a fixed port in config if it ever bites.
func (d *Desktop) freePort() (uint32, error) {
	if d.usedPorts == nil {
		d.usedPorts = map[uint32]bool{}
	}
	for range 10 {
		l, err := net.Listen("tcp", "localhost:0")
		if err != nil {
			return 0, fmt.Errorf("desktop: %w", err)
		}
		port := uint32(l.Addr().(*net.TCPAddr).Port)
		l.Close()
		if !d.usedPorts[port] {
			d.usedPorts[port] = true
			return port, nil
		}
	}
	return 0, errors.New("desktop: no free port")
}

func addrFree(addr string) bool {
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return false
	}
	l.Close()
	return true
}

func setDefaultEnv(key, val string) {
	if _, ok := os.LookupEnv(key); !ok {
		os.Setenv(key, val)
	}
}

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
