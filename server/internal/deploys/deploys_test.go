package deploys_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/machiot/machiot/server/internal/commands"
	"github.com/machiot/machiot/server/internal/config"
	"github.com/machiot/machiot/server/internal/deploys"
	"github.com/machiot/machiot/server/internal/devices"
	"github.com/machiot/machiot/server/internal/fwbuild"
	"github.com/machiot/machiot/server/internal/loops"
	"github.com/machiot/machiot/server/internal/orgs"
	"github.com/machiot/machiot/server/internal/ota"
	"github.com/machiot/machiot/server/internal/store"
	"github.com/machiot/machiot/server/internal/store/storetest"
)

var ctx = context.Background()

// fakeBuild is fwbuild: one build id "b1" whose state the test sets.
type fakeBuild struct {
	mu    sync.Mutex
	posts int
	last  map[string]any
	state string
	gone  bool // Status answers 404, as after a fwbuild restart
}

func (f *fakeBuild) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case r.URL.Path == "/version":
		_ = json.NewEncoder(w).Encode(map[string]string{"version": "1.2.0"})
	case r.Method == http.MethodPost && r.URL.Path == "/builds":
		f.posts++
		_ = json.NewDecoder(r.Body).Decode(&f.last)
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(map[string]string{"id": "b1"})
	case f.gone:
		http.Error(w, `{"error":"no such build"}`, http.StatusNotFound)
	case r.URL.Path == "/builds/b1":
		_ = json.NewEncoder(w).Encode(map[string]string{"state": f.state, "log_tail": "pio says " + f.state})
	case r.URL.Path == "/builds/b1/image":
		_, _ = w.Write([]byte("an image"))
	default:
		http.NotFound(w, r)
	}
}

func (f *fakeBuild) set(state string) { f.mu.Lock(); f.state = state; f.mu.Unlock() }

type rig struct {
	svc      *deploys.Service
	fake     *fakeBuild
	pool     *pgxpool.Pool
	org, dev string
}

func setup(t *testing.T, base string) rig {
	t.Helper()
	pool := storetest.New(t)
	org, err := orgs.EnsureDefault(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	reg := devices.NewService(pool, time.Minute)
	tok, err := reg.CreateToken(ctx, org.ID, "esp32-devkit", "d")
	if err != nil {
		t.Fatal(err)
	}
	p, err := reg.Provision(ctx, tok.Value, "esp32-devkit", "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	fake := &fakeBuild{state: "queued"}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	var cfg config.Config
	cfg.FWBuild.URL, cfg.FWBuild.Token, cfg.Version = srv.URL, "t", base
	cfg.Server.PublicURL, cfg.OTA.MaxConcurrent, cfg.OTA.RollbackWindow = "http://machiotd", 50, time.Minute
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	fw := ota.New(pool, nil, t.TempDir()).WithBuildKey(key)
	cmds := commands.NewService(pool, config.Commands{DefaultTTL: 30 * time.Second, MaxTTL: time.Hour})
	ro := ota.NewRollouts(pool, cmds, cfg)
	return rig{svc: deploys.New(pool, fw, ro, fwbuild.New(cfg), base), fake: fake, pool: pool, org: org.ID, dev: p.DeviceID}
}

func (r rig) sql(t *testing.T, q string, args ...any) {
	t.Helper()
	if err := store.System(ctx, r.pool, func(tx pgx.Tx) error { _, err := tx.Exec(ctx, q, args...); return err }); err != nil {
		t.Fatal(err)
	}
}

// tick runs one Tick and returns the deploy's stage.
func (r rig) tick(t *testing.T) deploys.Deploy {
	t.Helper()
	if err := r.svc.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	d, err := r.svc.Latest(ctx, r.org, r.dev)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

var standard = deploys.Recipe{Board: "esp32-devkit", Transport: "mqtt", Features: []string{"pins", "telem", "taskman", "i2c"}, Log: 1, AcceptBuildKey: true}

func TestDeployStages(t *testing.T) {
	r := setup(t, "1.2.0")
	d, err := r.svc.Start(ctx, r.org, r.dev, standard, false, "user:u")
	if err != nil || d.Stage != deploys.Queued || !strings.HasPrefix(d.Version, "1.2.0+") {
		t.Fatalf("Start: %+v %v", d, err)
	}
	if _, err := r.svc.Start(ctx, r.org, r.dev, standard, false, "user:u"); !errors.Is(err, deploys.ErrBusy) {
		t.Fatalf("second Start: %v, want ErrBusy", err)
	}
	if d = r.tick(t); d.Stage != deploys.Building || r.fake.last["version"] != d.Version ||
		!strings.Contains(r.fake.last["build_key"].(string), "PUBLIC KEY") {
		t.Fatalf("after build start: %+v, sent %v", d, r.fake.last)
	}
	r.fake.set("building")
	if d = r.tick(t); d.Stage != deploys.Building || d.LogTail != "pio says building" {
		t.Fatalf("while building: %+v", d)
	}
	r.fake.set("done")
	if d = r.tick(t); d.Stage != deploys.Signing {
		t.Fatalf("after build: %+v", d)
	}
	if d = r.tick(t); d.Stage != deploys.Flashing {
		t.Fatalf("after signing: %+v", d)
	}
	r.sql(t, `UPDATE ota_jobs SET status = 'succeeded' WHERE device_id = $1`, r.dev)
	if d = r.tick(t); d.Stage != deploys.Verifying {
		t.Fatalf("after flash: %+v", d)
	}
	if d = r.tick(t); d.Stage != deploys.Verifying { // hello has not reported the image yet
		t.Fatalf("before hello: %+v", d)
	}
	r.sql(t, `UPDATE devices SET fw_version = $2 WHERE id = $1`, r.dev, d.Version)
	if d = r.tick(t); d.Stage != deploys.Done {
		t.Fatalf("after hello: %+v", d)
	}

	// Same recipe again: the image is cached and the device already runs it.
	again, err := r.svc.Start(ctx, r.org, r.dev, standard, false, "user:u")
	if err != nil || again.Version != d.Version {
		t.Fatalf("again: %+v %v", again, err)
	}
	if d = r.tick(t); d.Stage != deploys.Verifying || r.fake.posts != 1 {
		t.Fatalf("cache hit: %+v, %d builds", d, r.fake.posts)
	}
	if d = r.tick(t); d.Stage != deploys.Done {
		t.Fatalf("cache hit done: %+v", d)
	}
}

func TestDeployFailures(t *testing.T) {
	r := setup(t, "1.2.0")
	start := func() {
		t.Helper()
		if _, err := r.svc.Start(ctx, r.org, r.dev, standard, false, "user:u"); err != nil {
			t.Fatal(err)
		}
		r.tick(t) // building
	}

	start()
	r.fake.set("failed")
	if d := r.tick(t); d.Stage != deploys.Failed || d.Error != "the build failed; see the log" || d.LogTail != "pio says failed" {
		t.Fatalf("build failure: %+v", d)
	}

	start()
	r.fake.mu.Lock()
	r.fake.gone = true
	r.fake.mu.Unlock()
	if d := r.tick(t); d.Stage != deploys.Failed || !strings.Contains(d.Error, "fwbuild lost the build") {
		t.Fatalf("lost build: %+v", d)
	}
	r.fake.mu.Lock()
	r.fake.gone = false
	r.fake.mu.Unlock()

	start()
	r.fake.set("done")
	r.tick(t) // signing
	r.tick(t) // flashing
	r.sql(t, `UPDATE ota_jobs SET status = 'rolled_back', reason = 'trial boot failed' WHERE device_id = $1`, r.dev)
	if d := r.tick(t); d.Stage != deploys.Failed || d.Error != "failed, still running the previous image: trial boot failed" {
		t.Fatalf("rollback: %+v", d)
	}
}

func TestDeployRefusals(t *testing.T) {
	r := setup(t, "dev")
	if _, err := r.svc.Start(ctx, r.org, r.dev, standard, false, "u"); !errors.Is(err, deploys.ErrDevVersion) {
		t.Fatalf("dev: %v", err)
	}
	r = setup(t, "1.2.0")
	other := standard
	other.Board = "esp8266-nodemcu"
	var ie *deploys.InvalidError
	if _, err := r.svc.Start(ctx, r.org, r.dev, other, false, "u"); !errors.As(err, &ie) {
		t.Fatalf("another board: %v", err)
	}
	loopRecipe := standard // a loop owns the pins, so the recipe drops them
	loopRecipe.Features = []string{"telem", "taskman", "i2c"}
	if _, err := r.svc.Start(ctx, r.org, r.dev, loopRecipe, true, "u"); !errors.Is(err, deploys.ErrNoLoop) {
		t.Fatalf("loop without a stored graph: %v", err)
	}
}

const lamp = `{"nodes":[{"id":"door","type":"DIN","params":{"pin":4}},{"id":"lamp","type":"DOUT","params":{"pin":2,"fail_safe":0}}],
	"wires":[{"from":"door","to":"lamp","port":0}]}`

func TestLoopDeploy(t *testing.T) {
	r := setup(t, "1.2.0")
	cmds := commands.NewService(r.pool, config.Commands{DefaultTTL: 30 * time.Second, MaxTTL: time.Hour})
	g, err := loops.ParseGraph([]byte(lamp))
	if err != nil {
		t.Fatal(err)
	}
	l, err := loops.NewService(r.pool, cmds).Save(ctx, r.org, r.dev, g, "user:u")
	if err != nil {
		t.Fatal(err)
	}
	rec := deploys.Recipe{Board: "esp32-devkit", Transport: "mqtt", Features: []string{"telem", "taskman", "i2c"}, Log: 1, AcceptBuildKey: true}
	d, err := r.svc.Start(ctx, r.org, r.dev, rec, true, "user:u")
	if err != nil || !d.Loop {
		t.Fatalf("Start: %+v %v", d, err)
	}
	r.tick(t)
	if cpp, _ := r.fake.last["loop_cpp"].(string); !strings.Contains(cpp, "namespace iot::loop::gen") {
		t.Fatalf("loop_cpp: %.80q", cpp)
	}
	r.fake.set("done")
	r.tick(t) // signing
	r.tick(t) // flashing
	r.sql(t, `UPDATE ota_jobs SET status = 'succeeded' WHERE device_id = $1`, r.dev)
	r.tick(t) // verifying
	r.sql(t, `UPDATE devices SET fw_version = $2 WHERE id = $1`, r.dev, d.Version)
	if d = r.tick(t); d.Stage != deploys.Verifying {
		t.Fatalf("done before hello reported the loop: %+v", d)
	}
	r.sql(t, `UPDATE loops SET reported_id = $2 WHERE device_id = $1`, r.dev, l.SourceID)
	if d = r.tick(t); d.Stage != deploys.Done {
		t.Fatalf("after loop hello: %+v", d)
	}
	var fw *string
	if err := store.System(ctx, r.pool, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT firmware_id FROM loops WHERE device_id = $1`, r.dev).Scan(&fw)
	}); err != nil {
		t.Fatal(err)
	}
	if fw == nil {
		t.Fatal("loops.firmware_id not set")
	}
}

func TestDeployTimeout(t *testing.T) {
	r := setup(t, "1.2.0")
	if _, err := r.svc.Start(ctx, r.org, r.dev, standard, false, "user:u"); err != nil {
		t.Fatal(err)
	}
	r.tick(t) // building
	r.fake.set("done")
	r.tick(t) // signing
	d := r.tick(t)
	if d.Stage != deploys.Flashing {
		t.Fatalf("before the timeout: %+v", d)
	}
	r.sql(t, `UPDATE deploys SET created_at = now() - interval '61 minutes' WHERE device_id = $1`, r.dev)
	if d = r.tick(t); d.Stage != deploys.Failed || d.Error != "timeout" {
		t.Fatalf("timeout: %+v", d)
	}
	var status string
	if err := store.System(ctx, r.pool, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT r.status FROM ota_rollouts r JOIN deploys d ON d.rollout_id = r.id
			WHERE d.id = $1`, d.ID).Scan(&status)
	}); err != nil {
		t.Fatal(err)
	}
	if status != "cancelled" {
		t.Fatalf("rollout after the timeout: %s, want cancelled", status)
	}
	if _, err := r.svc.Start(ctx, r.org, r.dev, standard, false, "user:u"); err != nil {
		t.Fatalf("Start after the timeout: %v (deploys_active not freed)", err)
	}
}

// The USB flasher's image: the standard recipe with the build key, built once per version.
func TestFactory(t *testing.T) {
	fake := &fakeBuild{state: "done"}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	var cfg config.Config
	cfg.FWBuild.URL, cfg.FWBuild.Token, cfg.Version = srv.URL, "t", "1.2.0"
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	svc := deploys.New(nil, ota.New(nil, nil, t.TempDir()).WithBuildKey(key), nil, fwbuild.New(cfg), "1.2.0")
	dir := t.TempDir()
	for range 2 {
		path, ver, err := svc.Factory(context.Background(), "esp32-devkit", dir)
		if err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(path); string(b) != "an image" || !strings.HasPrefix(ver, "1.2.0+") {
			t.Fatalf("%s %q %s", path, b, ver)
		}
	}
	if fake.posts != 1 || fake.last["factory"] != true || fake.last["build_key"] == nil {
		t.Fatalf("posts %d, last %v", fake.posts, fake.last)
	}
}
