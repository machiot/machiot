package deploys

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/oklog/ulid/v2"

	"github.com/machiot/machiot/server/internal/audit"
	"github.com/machiot/machiot/server/internal/fwbuild"
	"github.com/machiot/machiot/server/internal/live"
	"github.com/machiot/machiot/server/internal/loops"
	"github.com/machiot/machiot/server/internal/ota"
	"github.com/machiot/machiot/server/internal/store"
)

// Stages, in order. Done and Failed are final.
const (
	Queued    = "queued"
	Building  = "building"
	Signing   = "signing"
	Flashing  = "flashing"
	Verifying = "verifying"
	Done      = "done"
	Failed    = "failed"
)

// VerifyWindow is how long a flashed device has to say hello on the new image.
const VerifyWindow = 2 * time.Minute

// DeployTimeout bounds a whole deploy from its creation: a hung build, a device that never comes
// online to flash, or a fwbuild that keeps failing all end here. It frees the device's deploys_active slot.
const DeployTimeout = 60 * time.Minute

// TickEvery is how often Run moves deploys on; Start also wakes it.
const TickEvery = 2 * time.Second

var (
	ErrOff        = errors.New("deploys need the firmware builder: set fwbuild.url (desktop mode runs one when Python 3 is installed)")
	ErrNoBuildKey = errors.New("deploys: no ota.build_key_file is configured")
	ErrBusy       = errors.New("deploys: the device already has a deploy in progress")
	ErrNotFound   = errors.New("deploys: device or deploy not found")
	ErrNoLoop     = errors.New("deploys: the device has no saved loop")
)

// Deploy is one build-and-flash of a device.
type Deploy struct {
	ID        string    `json:"id"`
	DeviceID  string    `json:"device_id"`
	Recipe    Recipe    `json:"recipe"`
	Loop      bool      `json:"loop"`
	Version   string    `json:"version"`
	Stage     string    `json:"stage"`
	LogTail   string    `json:"log_tail"`
	Error     string    `json:"error,omitempty"`
	CreatedBy string    `json:"created_by"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`

	orgID, loopCPP, sourceID, buildID, firmwareID, rolloutID string
}

const cols = `id, org_id, device_id, recipe::text, COALESCE(loop_cpp, ''), loop_cpp IS NOT NULL, source_id, version,
	stage, build_id, firmware_id, rollout_id, log_tail, error, created_by, created_at, updated_at`

func scan(row pgx.Row) (Deploy, error) {
	var d Deploy
	var recipe string
	if err := row.Scan(&d.ID, &d.orgID, &d.DeviceID, &recipe, &d.loopCPP, &d.Loop, &d.sourceID, &d.Version,
		&d.Stage, &d.buildID, &d.firmwareID, &d.rolloutID, &d.LogTail, &d.Error, &d.CreatedBy, &d.CreatedAt, &d.UpdatedAt); err != nil {
		return Deploy{}, err
	}
	return d, json.Unmarshal([]byte(recipe), &d.Recipe)
}

type Service struct {
	pool  *pgxpool.Pool
	fw    *ota.Service
	ro    *ota.Rollouts
	fb    *fwbuild.Client // nil: deploys are off
	base  string          // machiotd's version; images are <base>+<hash>
	kick  chan struct{}
	Live  *live.Hub  // set by the app; nil publishes nothing
	Audit *audit.Log // nil records nothing
}

func New(pool *pgxpool.Pool, fw *ota.Service, ro *ota.Rollouts, fb *fwbuild.Client, base string) *Service {
	return &Service{pool: pool, fw: fw, ro: ro, fb: fb, base: base, kick: make(chan struct{}, 1)}
}

// Factory builds board's standard recipe (the Firmware tab's default) as a full flash image for the
// USB flasher. It accepts the build key, so a device flashed from it takes deploys. It blocks until
// fwbuild is done; the first build downloads the toolchains and takes several minutes. The image is
// cached as dir/built-<version>-<board>.factory.bin, so a new machiotd or build key builds it again.
func (s *Service) Factory(ctx context.Context, board, dir string) (path, version string, err error) {
	if s.fb == nil {
		return "", "", ErrOff
	}
	if !s.fw.CanBuild() {
		return "", "", ErrNoBuildKey
	}
	r := Recipe{Board: board, Transport: "mqtt", Features: []string{"pins", "telem", "taskman", "i2c"}, Log: 1, AcceptBuildKey: true}
	if err := r.Check(false); err != nil {
		return "", "", err
	}
	pub := s.fw.BuildPublicPEM()
	if version, err = Version(s.base, r, "", pub); err != nil {
		return "", "", err
	}
	path = filepath.Join(dir, "built-"+version+"-"+board+".factory.bin")
	if _, err := os.Stat(path); err == nil {
		return path, version, nil
	}
	k := string(pub)
	id, err := s.fb.Start(ctx, fwbuild.Request{Recipe: mustJSON(r), Version: version, BuildKey: &k, Factory: true})
	if err != nil {
		return "", "", err
	}
	for {
		st, err := s.fb.Status(ctx, id)
		if err != nil {
			return "", "", err
		}
		switch st.State {
		case "done":
			img, err := s.fb.Image(ctx, id)
			if err == nil {
				err = os.MkdirAll(dir, 0o700)
			}
			if err == nil {
				err = os.WriteFile(path, img, 0o600)
			}
			return path, version, err
		case "failed":
			return "", "", fmt.Errorf("deploys: factory build failed: %s", st.LogTail)
		}
		select {
		case <-ctx.Done():
			return "", "", ctx.Err()
		case <-time.After(3 * time.Second):
		}
	}
}

// Start validates r against the device, compiles its stored loop when loop is set, and queues a
// deploy. The runner does the rest.
func (s *Service) Start(ctx context.Context, orgID, deviceID string, r Recipe, loop bool, by string) (Deploy, error) {
	if s.fb == nil {
		return Deploy{}, ErrOff
	}
	if !s.fw.CanBuild() {
		return Deploy{}, ErrNoBuildKey
	}
	var d Deploy
	err := store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		var board string
		err := tx.QueryRow(ctx, `SELECT board_profile FROM devices WHERE id = $1 AND org_id = $2 AND status = 'active'`,
			deviceID, orgID).Scan(&board)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if r.Board != board {
			return invalid("board must be the device's board, %s", board)
		}
		if err := r.Check(loop); err != nil {
			return err
		}
		var src, srcID *string
		if loop {
			c, err := loops.StoredSource(ctx, tx, orgID, deviceID)
			if errors.Is(err, loops.ErrNotFound) {
				return ErrNoLoop
			}
			if err != nil {
				return err // a graph that no longer compiles returns loops.Errors
			}
			if err := checkEmits(r, c); err != nil {
				return err
			}
			code, id := string(c.Source), fmt.Sprintf("%08x", c.SourceID)
			src, srcID = &code, &id
		}
		code := ""
		if src != nil {
			code = *src
		}
		v, err := Version(s.base, r, code, s.fw.BuildPublicPEM())
		if err != nil {
			return err
		}
		recipe, err := json.Marshal(r)
		if err != nil {
			return err
		}
		sid := ""
		if srcID != nil {
			sid = *srcID
		}
		d, err = scan(tx.QueryRow(ctx, `INSERT INTO deploys (id, org_id, device_id, recipe, loop_cpp, source_id, version, created_by)
			VALUES ($1, $2, $3, $4::jsonb, $5, $6, $7, $8) RETURNING `+cols,
			ulid.Make().String(), orgID, deviceID, string(recipe), src, sid, v, by))
		return err
	})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return Deploy{}, ErrBusy
	}
	if err != nil {
		return Deploy{}, fmt.Errorf("deploys: start: %w", err)
	}
	s.Audit.Record(ctx, audit.Event{OrgID: orgID, Kind: audit.DeployStarted, SubjectID: deviceID, Detail: d.Version})
	s.publish(d)
	select {
	case s.kick <- struct{}{}:
	default:
	}
	return d, nil
}

// Latest is the device's newest deploy.
func (s *Service) Latest(ctx context.Context, orgID, deviceID string) (Deploy, error) {
	var d Deploy
	err := store.InOrg(ctx, s.pool, orgID, func(tx pgx.Tx) error {
		var err error
		d, err = scan(tx.QueryRow(ctx, `SELECT `+cols+` FROM deploys WHERE device_id = $1 ORDER BY created_at DESC, id DESC LIMIT 1`, deviceID))
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Deploy{}, ErrNotFound
	}
	return d, err
}

// Run ticks every `every`, and at once after a Start.
func (s *Service) Run(ctx context.Context, every time.Duration, log *slog.Logger) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		if err := s.Tick(ctx); err != nil && ctx.Err() == nil {
			log.Warn("deploys: tick", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-s.kick:
		}
	}
}

// Tick moves every unfinished deploy one stage on where it can. fwbuild and the image store are
// called outside any transaction; each stage change is its own short one.
//
// ponytail: one machiotd instance. Two would both step a deploy (a duplicate build, a second
// rollout refused by ota_jobs_active). Take an advisory lock per deploy if machiotd scales out.
func (s *Service) Tick(ctx context.Context) error {
	var list []Deploy
	err := store.System(ctx, s.pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+cols+` FROM deploys WHERE stage NOT IN ('done', 'failed') ORDER BY created_at`)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Deploy, error) { return scan(r) })
		return err
	})
	if err != nil {
		return fmt.Errorf("deploys: tick: %w", err)
	}
	var errs []error
	for _, d := range list {
		var err error
		if time.Since(d.CreatedAt) > DeployTimeout {
			err = s.timeout(ctx, d)
		} else {
			err = s.step(ctx, d)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("deploy %s: %w", d.ID, err)) // retried next tick
		}
	}
	return errors.Join(errs...)
}

func (s *Service) step(ctx context.Context, d Deploy) error {
	switch d.Stage {
	case Queued:
		fw, err := s.fw.ByVersion(ctx, d.orgID, d.Recipe.Board, d.Version)
		if err == nil {
			return s.flash(ctx, d, fw.ID) // cached: skip building and signing
		}
		if !errors.Is(err, ota.ErrNotFound) {
			return err
		}
		req := fwbuild.Request{Recipe: mustJSON(d.Recipe), Version: d.Version}
		if d.Loop {
			req.LoopCPP = &d.loopCPP
		}
		if d.Recipe.AcceptBuildKey {
			k := string(s.fw.BuildPublicPEM())
			req.BuildKey = &k
		}
		id, err := s.fb.Start(ctx, req)
		var he *fwbuild.HTTPError
		if errors.As(err, &he) && he.Status == http.StatusBadRequest {
			return s.fail(ctx, d, "fwbuild refused the recipe: "+he.Msg)
		}
		if err != nil {
			return err
		}
		d.Stage, d.buildID = Building, id
	case Building:
		st, err := s.fb.Status(ctx, d.buildID)
		if lost(err) {
			return s.fail(ctx, d, "fwbuild lost the build (it restarted); deploy again")
		}
		if err != nil {
			return err
		}
		d.LogTail = st.LogTail
		switch st.State {
		case "failed":
			d.Stage, d.Error = Failed, "the build failed; see the log"
		case "done":
			d.Stage = Signing
		}
	case Signing:
		img, err := s.fb.Image(ctx, d.buildID)
		if lost(err) {
			return s.fail(ctx, d, "fwbuild lost the build (it restarted); deploy again")
		}
		if err != nil {
			return err
		}
		fw, err := s.fw.StoreBuilt(ctx, d.orgID, d.Recipe.Board, d.Version, mustJSON(d.Recipe), img)
		if errors.Is(err, ota.ErrExists) { // another deploy stored the same version first
			fw, err = s.fw.ByVersion(ctx, d.orgID, d.Recipe.Board, d.Version)
		}
		if errors.Is(err, ota.ErrTooLarge) || errors.Is(err, ota.ErrEmpty) {
			return s.fail(ctx, d, err.Error())
		}
		if err != nil {
			return err
		}
		return s.flash(ctx, d, fw.ID)
	case Flashing:
		var status, reason string
		err := store.InOrg(ctx, s.pool, d.orgID, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT status, reason FROM ota_jobs WHERE rollout_id = $1 AND device_id = $2`,
				d.rolloutID, d.DeviceID).Scan(&status, &reason)
		})
		if err != nil {
			return err
		}
		switch status {
		case "succeeded":
			d.Stage = Verifying
		case "rolled_back", "failed", "cancelled":
			return s.fail(ctx, d, "failed, still running the previous image: "+reason)
		default:
			return nil // queued or sent
		}
	case Verifying:
		var ok bool
		err := store.InOrg(ctx, s.pool, d.orgID, func(tx pgx.Tx) error {
			if err := tx.QueryRow(ctx, `SELECT d.fw_version = $2 AND ($3 = '' OR l.reported_id = $3)
				FROM devices d LEFT JOIN loops l ON l.device_id = d.id WHERE d.id = $1`,
				d.DeviceID, d.Version, d.sourceID).Scan(&ok); err != nil || !ok {
				return err
			}
			if d.Loop {
				return loops.MarkDeployed(ctx, tx, d.DeviceID, d.firmwareID, d.sourceID)
			}
			return nil
		})
		if err != nil {
			return err
		}
		switch {
		case ok:
			d.Stage = Done
		case time.Since(d.UpdatedAt) > VerifyWindow:
			return s.fail(ctx, d, fmt.Sprintf("the device did not report %s within %s", d.Version, VerifyWindow))
		default:
			return nil
		}
	}
	return s.save(ctx, d)
}

// flash starts the single-device rollout. A device that already runs the image
// (or has another update in progress) goes straight to verifying, which settles it either way.
func (s *Service) flash(ctx context.Context, d Deploy, firmwareID string) error {
	d.firmwareID = firmwareID
	ro, err := s.ro.Create(ctx, d.orgID, firmwareID, []string{d.DeviceID}, d.CreatedBy)
	switch {
	case errors.Is(err, ota.ErrNoDevices):
		d.Stage = Verifying
	case errors.Is(err, ota.ErrBadTarget):
		return s.fail(ctx, d, "the device is no longer an active device on this board")
	case err != nil:
		return err
	default:
		d.Stage, d.rolloutID = Flashing, ro.ID
	}
	return s.save(ctx, d)
}

func (s *Service) fail(ctx context.Context, d Deploy, why string) error {
	d.Stage, d.Error = Failed, why
	return s.save(ctx, d)
}

// timeout fails a deploy older than DeployTimeout. A flashing deploy's rollout is cancelled first
// (queued jobs only; a job already sent finishes on the device), as ota's Cancel does.
func (s *Service) timeout(ctx context.Context, d Deploy) error {
	if d.Stage == Flashing && d.rolloutID != "" {
		if _, err := s.ro.Cancel(ctx, d.orgID, d.rolloutID, "deploy timeout"); err != nil {
			return err
		}
	}
	return s.fail(ctx, d, "timeout")
}

// save writes d's moving parts and publishes a stage change.
func (s *Service) save(ctx context.Context, d Deploy) error {
	var was string
	err := store.InOrg(ctx, s.pool, d.orgID, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT stage FROM deploys WHERE id = $1`, d.ID).Scan(&was); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE deploys SET stage = $2, build_id = $3, firmware_id = $4, rollout_id = $5,
			log_tail = $6, error = $7, updated_at = CASE WHEN stage = $2 THEN updated_at ELSE now() END WHERE id = $1`,
			d.ID, d.Stage, d.buildID, d.firmwareID, d.rolloutID, d.LogTail, d.Error)
		return err
	})
	if err != nil {
		return err
	}
	if was != d.Stage {
		s.publish(d)
	}
	return nil
}

func (s *Service) publish(d Deploy) {
	s.Live.Publish(d.orgID, live.Event{Type: live.TypeDeploy, DeviceID: d.DeviceID,
		Data: live.Deploy{ID: d.ID, Stage: d.Stage, Version: d.Version, Error: d.Error}})
}

// lost: fwbuild keeps builds in memory, so a 404 means it restarted.
func lost(err error) bool {
	var he *fwbuild.HTTPError
	return errors.As(err, &he) && he.Status == http.StatusNotFound
}

func mustJSON(r Recipe) json.RawMessage {
	b, err := json.Marshal(r)
	if err != nil {
		panic(err) // a Recipe always marshals
	}
	return b
}
