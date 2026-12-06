package updater

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/machiot/machiot/server/internal/progress"
)

const (
	// ProgressID is the progress.Task ID used when downloading an update.
	ProgressID       = "update"
	maxDownloadBytes = 256 << 20 // 256 MiB guard for installers/archives
)

// State describes the current updater lifecycle state.
type State string

const (
	StateIdle        State = "idle"
	StateChecking    State = "checking"
	StateAvailable   State = "available"
	StateDownloading State = "downloading"
	StateDownloaded  State = "downloaded"
	StateInstalling  State = "installing"
	StateError       State = "error"
)

// Options configures the update service.
type Options struct {
	Enabled        bool
	Desktop        bool
	AutoDownload   bool
	CheckEvery     time.Duration
	Dir            string
	CurrentVersion string
	Platform       Platform
	Client         *http.Client
	Log            *slog.Logger
	Shutdown       func()
}

// Status is the JSON representation returned by the API and CLI.
type Status struct {
	Enabled        bool       `json:"enabled"`
	Desktop        bool       `json:"desktop"`
	AutoDownload   bool       `json:"auto_download"`
	CurrentVersion string     `json:"current_version"`
	State          State      `json:"state"`
	LatestVersion  string     `json:"latest_version,omitempty"`
	ReleaseURL     string     `json:"release_url,omitempty"`
	ReleaseNotes   string     `json:"release_notes,omitempty"`
	PublishedAt    *time.Time `json:"published_at,omitempty"`
	AssetName      string     `json:"asset_name,omitempty"`
	AssetKind      AssetKind  `json:"asset_kind,omitempty"`
	AssetSize      int64      `json:"asset_size,omitempty"`
	DownloadedPath string     `json:"downloaded_path,omitempty"`
	CanInstall     bool       `json:"can_install"`
	InstallCommand string     `json:"install_command,omitempty"`
	CheckedAt      *time.Time `json:"checked_at,omitempty"`
	Error          string     `json:"error,omitempty"`
}

// InstallResult describes the result of launching a downloaded update.
type InstallResult struct {
	Launched   bool   `json:"launched"`
	Restarting bool   `json:"restarting"`
	Path       string `json:"path"`
	Command    string `json:"command,omitempty"`
}

type prefsFile struct {
	AutoDownload bool `json:"auto_download"`
}

// Service manages release checks, installer downloads, and launching updates.
type Service struct {
	mu           sync.Mutex
	opts         Options
	autoDownload bool
	state        State
	release      *Release
	downloaded   string
	checkedAt    *time.Time
	lastErr      string
	checking     bool
	downloading  bool
	installing   bool
	bgCtx        context.Context
	bgCancel     context.CancelFunc
}

// New creates a Service from opts, loading any saved preferences from opts.Dir.
func New(opts Options) *Service {
	if opts.Platform.GOOS == "" {
		opts.Platform = CurrentPlatform()
	}
	if opts.Client == nil {
		opts.Client = http.DefaultClient
	}
	if opts.Log == nil {
		opts.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if opts.CheckEvery <= 0 {
		opts.CheckEvery = 6 * time.Hour
	}
	auto := opts.AutoDownload
	if opts.Dir != "" {
		if b, err := os.ReadFile(filepath.Join(opts.Dir, "prefs.json")); err == nil {
			var p prefsFile
			if json.Unmarshal(b, &p) == nil {
				auto = p.AutoDownload
			}
		}
	}
	bgCtx, bgCancel := context.WithCancel(context.Background())
	return &Service{
		opts:         opts,
		autoDownload: auto,
		state:        StateIdle,
		bgCtx:        bgCtx,
		bgCancel:     bgCancel,
	}
}

// Close cancels background downloads and waits for nothing blocking.
func (s *Service) Close() {
	s.bgCancel()
}

// startDelay lets startup tasks (Postgres/TLS) settle before the first check; tests shorten it.
var startDelay = 2 * time.Second

// StartLoop starts the initial and periodic GitHub release check when Enabled.
// The returned channel closes once the loop has stopped (at once when disabled).
func (s *Service) StartLoop(ctx context.Context) <-chan struct{} {
	done := make(chan struct{})
	if !s.opts.Enabled {
		close(done)
		return done
	}
	go func() {
		defer close(done)
		// Brief delay so startup tasks (Postgres/TLS) settle first.
		select {
		case <-time.After(startDelay):
		case <-ctx.Done():
			return
		}
		_, _ = s.Check(ctx)

		t := time.NewTicker(s.opts.CheckEvery)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				_, _ = s.Check(ctx)
			}
		}
	}()
	return done
}

// Status returns a snapshot of the current update state.
func (s *Service) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.statusLocked()
}

func (s *Service) statusLocked() Status {
	st := Status{
		Enabled:        s.opts.Enabled,
		Desktop:        s.opts.Desktop,
		AutoDownload:   s.autoDownload,
		CurrentVersion: s.opts.CurrentVersion,
		State:          s.state,
		CheckedAt:      s.checkedAt,
		Error:          s.lastErr,
	}
	if st.CurrentVersion == "" {
		st.CurrentVersion = "dev"
	}
	if s.release != nil {
		st.LatestVersion = s.release.Version
		st.ReleaseURL = s.release.HTMLURL
		st.ReleaseNotes = s.release.Notes
		if !s.release.PublishedAt.IsZero() {
			t := s.release.PublishedAt
			st.PublishedAt = &t
		}
		st.AssetName = s.release.Asset.Name
		st.AssetKind = s.release.AssetKind
		st.AssetSize = s.release.Asset.Size
	}
	if s.downloaded != "" {
		st.DownloadedPath = s.downloaded
		st.CanInstall = s.opts.Desktop && s.release != nil && s.release.AssetKind == AssetInstaller &&
			(s.opts.Platform.GOOS == "windows" || s.opts.Platform.GOOS == "darwin")
		if !st.CanInstall {
			st.InstallCommand = installHint(s.downloaded, st.AssetKind, s.opts.Platform.GOOS)
		}
	}
	return st
}

func installHint(path string, kind AssetKind, goos string) string {
	switch {
	case goos == "linux" && strings.HasSuffix(path, ".deb"):
		return fmt.Sprintf("sudo apt install %q", path)
	case goos == "linux" && strings.HasSuffix(path, ".rpm"):
		return fmt.Sprintf("sudo dnf install %q", path)
	case kind == AssetArchive:
		return fmt.Sprintf("Extract %s and replace the machiotd binary.", filepath.Base(path))
	default:
		return fmt.Sprintf("Run %s", path)
	}
}

// SetAutoDownload updates and persists the auto-download preference.
// Enabling it when an update is already available starts downloading at once.
func (s *Service) SetAutoDownload(auto bool) (Status, error) {
	if s.opts.Dir != "" {
		if err := os.MkdirAll(s.opts.Dir, 0o755); err != nil {
			return Status{}, err
		}
		b, _ := json.Marshal(prefsFile{AutoDownload: auto})
		if err := os.WriteFile(filepath.Join(s.opts.Dir, "prefs.json"), b, 0o600); err != nil {
			return Status{}, err
		}
	}
	s.mu.Lock()
	s.autoDownload = auto
	shouldDownload := auto && s.state == StateAvailable && !s.downloading
	s.mu.Unlock()
	if shouldDownload {
		s.StartDownload()
	}
	return s.Status(), nil
}

// Check queries GitHub releases for the latest version.
// If a newer release is found and AutoDownload is enabled, it starts downloading
// in the background.
func (s *Service) Check(ctx context.Context) (Status, error) {
	s.mu.Lock()
	if s.checking || s.downloading || s.installing {
		st := s.statusLocked()
		s.mu.Unlock()
		return st, nil
	}
	prevState := s.state
	s.checking = true
	s.lastErr = ""
	if s.state == StateIdle || s.state == StateError {
		s.state = StateChecking
	}
	s.mu.Unlock()

	rel, err := FetchLatestRelease(ctx, s.opts.Client, s.opts.Platform, time.Now())

	now := time.Now().UTC()
	s.mu.Lock()
	s.checking = false
	s.checkedAt = &now
	if err != nil {
		s.lastErr = err.Error()
		if prevState == StateDownloaded && s.downloaded != "" {
			s.state = StateDownloaded
		} else {
			s.state = StateError
		}
		st := s.statusLocked()
		s.mu.Unlock()
		s.opts.Log.Warn("update check failed", "err", err)
		return st, err
	}

	s.release = rel
	newer := IsNewer(s.opts.CurrentVersion, rel.Version)
	if !newer {
		s.state = StateIdle
		s.downloaded = ""
		st := s.statusLocked()
		s.mu.Unlock()
		return st, nil
	}

	// Check if this release's installer/archive is already cached on disk.
	if s.opts.Dir != "" {
		candidate := filepath.Join(s.opts.Dir, rel.Asset.Name)
		if cachedAssetOK(candidate, rel.Asset) {
			s.downloaded = candidate
			s.state = StateDownloaded
			st := s.statusLocked()
			s.mu.Unlock()
			return st, nil
		}
	}

	s.downloaded = ""
	s.state = StateAvailable
	auto := s.autoDownload
	s.mu.Unlock()

	s.opts.Log.Info("new machiot release available", "current", s.opts.CurrentVersion, "latest", rel.Version, "asset", rel.Asset.Name)
	if auto {
		s.StartDownload()
	}
	return s.Status(), nil
}

// StartDownload triggers an asynchronous download of the currently available release.
func (s *Service) StartDownload() bool {
	s.mu.Lock()
	// A running check may replace s.release; let it finish first.
	if s.downloading || s.checking || s.installing || s.release == nil {
		s.mu.Unlock()
		return false
	}
	if s.downloaded != "" && cachedAssetOK(s.downloaded, s.release.Asset) {
		s.state = StateDownloaded
		s.mu.Unlock()
		return false
	}
	rel := *s.release
	s.downloading = true
	s.lastErr = ""
	s.state = StateDownloading
	s.mu.Unlock()

	go func() {
		_, err := s.downloadRelease(s.bgCtx, &rel)
		if err != nil {
			s.opts.Log.Warn("update download failed", "version", rel.Version, "err", err)
		}
	}()
	return true
}

// Download checks for the latest release if needed and downloads it synchronously.
func (s *Service) Download(ctx context.Context) (Status, error) {
	s.mu.Lock()
	rel := s.release
	s.mu.Unlock()
	if rel == nil {
		if _, err := s.Check(ctx); err != nil {
			return s.Status(), err
		}
		s.mu.Lock()
		rel = s.release
		s.mu.Unlock()
		if rel == nil {
			return s.Status(), errors.New("no release available")
		}
	}
	if !IsNewer(s.opts.CurrentVersion, rel.Version) && s.opts.CurrentVersion != "dev" && s.opts.CurrentVersion != "" {
		return s.Status(), nil
	}
	s.mu.Lock()
	if s.downloading || s.checking {
		s.mu.Unlock()
		return s.Status(), errors.New("a check or download is already in progress")
	}
	s.downloading = true
	s.lastErr = ""
	s.state = StateDownloading
	s.mu.Unlock()

	return s.downloadRelease(ctx, rel)
}

func (s *Service) downloadRelease(ctx context.Context, rel *Release) (Status, error) {
	defer func() {
		s.mu.Lock()
		s.downloading = false
		s.mu.Unlock()
	}()

	dir := s.opts.Dir
	if dir == "" {
		var err error
		dir, err = os.MkdirTemp("", "machiot-update-*")
		if err != nil {
			s.setDownloadError(err)
			return s.Status(), err
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		s.setDownloadError(err)
		return s.Status(), err
	}
	dest := filepath.Join(dir, rel.Asset.Name)
	if cachedAssetOK(dest, rel.Asset) {
		s.mu.Lock()
		s.downloaded = dest
		s.state = StateDownloaded
		st := s.statusLocked()
		s.mu.Unlock()
		return st, nil
	}

	// The installer runs elevated: never accept bytes we cannot verify.
	expectedSHA, err := s.expectedSHA256(ctx, rel)
	if err == nil && expectedSHA == "" {
		err = errors.New("release publishes no checksum for it")
	}
	if err != nil {
		err = fmt.Errorf("verify %s: %w", rel.Asset.Name, err)
		s.setDownloadError(err)
		return s.Status(), err
	}

	dlCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(dlCtx, http.MethodGet, rel.Asset.URL, nil)
	if err != nil {
		s.setDownloadError(err)
		return s.Status(), err
	}
	req.Header.Set("User-Agent", "machiotd-updater")
	res, err := s.opts.Client.Do(req)
	if err != nil {
		s.setDownloadError(err)
		return s.Status(), err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		err = fmt.Errorf("download: http %d", res.StatusCode)
		s.setDownloadError(err)
		return s.Status(), err
	}

	tmp, err := os.CreateTemp(dir, "update-*")
	if err != nil {
		s.setDownloadError(err)
		return s.Status(), err
	}
	defer os.Remove(tmp.Name()) // no-op once renamed

	progress.Start(ProgressID, fmt.Sprintf("Downloading Machiot v%s", rel.Version), res.ContentLength)
	h := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(progress.Reader(ProgressID, res.Body), maxDownloadBytes+1))
	closeErr := tmp.Close()
	if copyErr == nil {
		copyErr = closeErr
	}
	if copyErr == nil && n > maxDownloadBytes {
		copyErr = fmt.Errorf("download exceeds %d MiB limit", maxDownloadBytes>>20)
	}
	if copyErr == nil && expectedSHA != "" {
		got := hex.EncodeToString(h.Sum(nil))
		if !strings.EqualFold(got, expectedSHA) {
			copyErr = fmt.Errorf("checksum mismatch: got %s, want %s", got, expectedSHA)
		}
	}
	progress.Finish(ProgressID, copyErr)
	if copyErr != nil {
		s.setDownloadError(copyErr)
		return s.Status(), copyErr
	}
	if err := os.Rename(tmp.Name(), dest); err != nil {
		s.setDownloadError(err)
		return s.Status(), err
	}

	s.mu.Lock()
	s.downloaded = dest
	s.state = StateDownloaded
	s.lastErr = ""
	st := s.statusLocked()
	s.mu.Unlock()
	s.opts.Log.Info("downloaded machiot update", "version", rel.Version, "path", dest)
	return st, nil
}

func (s *Service) setDownloadError(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state = StateError
	s.lastErr = err.Error()
}

func (s *Service) expectedSHA256(ctx context.Context, rel *Release) (string, error) {
	if hexSum, ok := strings.CutPrefix(rel.Asset.Digest, "sha256:"); ok && len(hexSum) == 64 {
		return hexSum, nil
	}
	if rel.ChecksumURL == "" {
		return "", nil
	}
	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, rel.ChecksumURL, nil)
	if err != nil {
		return "", err
	}
	res, err := s.opts.Client.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("checksums: http %d", res.StatusCode)
	}
	sc := bufio.NewScanner(io.LimitReader(res.Body, 256<<10))
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) == 2 && fields[1] == rel.Asset.Name && len(fields[0]) == 64 {
			return fields[0], nil
		}
	}
	return "", sc.Err()
}

func cachedAssetOK(path string, a Asset) bool {
	fi, err := os.Stat(path)
	if err != nil || fi.IsDir() || fi.Size() == 0 {
		return false
	}
	if a.Size > 0 && fi.Size() != a.Size {
		return false
	}
	if hexSum, ok := strings.CutPrefix(a.Digest, "sha256:"); ok && len(hexSum) == 64 {
		f, err := os.Open(path)
		if err != nil {
			return false
		}
		defer f.Close()
		h := sha256.New()
		if _, err := io.Copy(h, f); err != nil {
			return false
		}
		return strings.EqualFold(hex.EncodeToString(h.Sum(nil)), hexSum)
	}
	return true
}

// Install launches the downloaded installer and, on Windows, triggers a graceful
// shutdown so the installer can replace machiotd.exe.
func (s *Service) Install() (InstallResult, error) {
	s.mu.Lock()
	if s.downloaded == "" || s.release == nil {
		s.mu.Unlock()
		return InstallResult{}, errors.New("no downloaded update is ready")
	}
	path := s.downloaded
	kind := s.release.AssetKind
	s.mu.Unlock()

	if _, err := os.Stat(path); err != nil {
		return InstallResult{}, fmt.Errorf("downloaded file missing: %w", err)
	}
	launched, hint, err := launchInstaller(path, kind)
	if err != nil {
		return InstallResult{}, err
	}
	// launched is only true for the Windows setup and the macOS .pkg; both
	// replace machiotd on disk, so stop the old one either way.
	restarting := launched && s.opts.Shutdown != nil
	if restarting {
		s.mu.Lock()
		s.installing = true
		s.state = StateInstalling
		s.mu.Unlock()
		go func() {
			time.Sleep(250 * time.Millisecond)
			s.opts.Shutdown()
		}()
	}
	return InstallResult{
		Launched:   launched,
		Restarting: restarting,
		Path:       path,
		Command:    hint,
	}, nil
}
