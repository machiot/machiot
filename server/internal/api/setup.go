package api

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/machiot/machiot/server/internal/deploys"
	"github.com/machiot/machiot/server/internal/httpserver"
	"github.com/machiot/machiot/server/internal/progress"
)

func deviceSetup(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ca := ""
		if f := d.Cfg.Server.TLS.DeviceCAFile; f != "" {
			b, err := os.ReadFile(f)
			p, _ := pem.Decode(b)
			if err != nil || p == nil {
				d.Log.Error("device setup: read CA", "file", f, "err", err)
				httpserver.WriteError(w, http.StatusInternalServerError, "internal", "cannot read server.tls.device_ca_file")
				return
			}
			ca = base64.StdEncoding.EncodeToString(p.Bytes)
		}
		httpserver.WriteJSON(w, http.StatusOK, map[string]string{"server_url": d.Cfg.Server.PublicURL, "ca": ca})
	})
}

// ponytail: Windows (netsh) and Linux (nmcli) only, and 5 GHz-only networks
func wifiNetworks(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		names := []string{}
		if d.Cfg.Server.LocalAddr != "" {
			names = scanWifi(r.Context())
		}
		httpserver.WriteJSON(w, http.StatusOK, map[string][]string{"networks": names})
	})
}

func scanWifi(ctx context.Context) []string {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.CommandContext(ctx, "netsh", "wlan", "show", "networks")
	case "linux":
		cmd = exec.CommandContext(ctx, "nmcli", "-t", "-e", "no", "-f", "SSID", "dev", "wifi", "list")
	default:
		return []string{}
	}
	out, err := cmd.Output()
	if err != nil {
		return []string{}
	}
	return parseSSIDs(string(out), runtime.GOOS == "windows")
}

func parseSSIDs(out string, netsh bool) []string {
	names, seen := []string{}, map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		if netsh {
			k, v, ok := strings.Cut(line, " : ")
			if !ok || !strings.HasPrefix(strings.TrimSpace(k), "SSID ") {
				continue
			}
			line = v
		}
		line = strings.TrimSpace(line)
		if line != "" && !seen[line] {
			seen[line] = true
			names = append(names, line)
		}
	}
	return names
}

var factoryEnvs = map[string]string{"esp32-devkit": "esp32-standard", "esp8266-nodemcu": "esp8266-standard"}

const releasesURL = "https://api.github.com/repos/machiot/machiot/releases?per_page=30"

const maxFactoryImage = 8 << 20

var releaseClient = &http.Client{Timeout: 5 * time.Minute}

// ponytail: the image is trusted as GitHub serves it over HTTPS; the release
func factoryImage(d Deps) http.Handler {
	var builds singleflight.Group
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		env, ok := factoryEnvs[r.PathValue("board")]
		if !ok {
			httpserver.WriteError(w, http.StatusNotFound, "not_found", "no firmware image for this board")
			return
		}
		if progress.Running("builder") {
			httpserver.WriteError(w, http.StatusServiceUnavailable, "builder_installing",
				"the firmware builder is still installing; retry when it is done")
			return
		}
		dir := filepath.Join(d.Cfg.OTA.StorageDir, "factory")
		path, ver, err := "", "", error(deploys.ErrOff)
		if d.Deploys != nil {
			board := r.PathValue("board")
			ch := builds.DoChan(board, func() (any, error) {
				ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 20*time.Minute)
				defer cancel()
				progress.Start("firmware", "Building the firmware (about a minute)", 0)
				p, v, err := d.Deploys.Factory(ctx, board, dir)
				progress.Finish("firmware", nil)
				return [2]string{p, v}, err
			})
			select {
			case res := <-ch:
				pv, _ := res.Val.([2]string)
				path, ver, err = pv[0], pv[1], res.Err
			case <-r.Context().Done():
				return
			}
		}
		if errors.Is(err, deploys.ErrOff) || errors.Is(err, deploys.ErrNoBuildKey) || errors.Is(err, deploys.ErrDevVersion) {
			path, ver, err = fetchFactory(r.Context(), releasesURL, dir, env)
		} else if err != nil {
			d.Log.Warn("factory build", "board", r.PathValue("board"), "err", err)
			httpserver.WriteError(w, http.StatusBadGateway, "firmware_unavailable",
				"building the firmware failed; the server log has the build output")
			return
		}
		if err != nil {
			d.Log.Warn("factory image", "env", env, "err", err)
			httpserver.WriteError(w, http.StatusBadGateway, "firmware_unavailable",
				"cannot download the firmware from GitHub and none is cached; connect this computer to the internet and retry")
			return
		}
		f, err := os.Open(path)
		if err != nil {
			httpserver.WriteError(w, http.StatusInternalServerError, "internal", "cannot read the cached firmware")
			return
		}
		defer f.Close()
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("X-Firmware-Version", ver)
		http.ServeContent(w, r, "", time.Time{}, f)
	})
}

func desktopStatus(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !httpserver.Local(r, d.Cfg.Server.LocalAddr) {
			http.NotFound(w, r)
			return
		}
		httpserver.WriteJSON(w, http.StatusOK, map[string]any{"ready": true, "tasks": progress.Snapshot()})
	})
}

func fetchFactory(ctx context.Context, releases, dir, env string) (path, ver string, err error) {
	suffix := "-" + env + ".factory.bin"
	ver, url, sumsURL, err := latestFactory(ctx, releases, suffix)
	if err == nil {
		path = filepath.Join(dir, "iot-firmware-"+ver+suffix)
		if _, statErr := os.Stat(path); statErr == nil {
			return path, ver, nil
		}
		var sum [sha256.Size]byte
		if sum, err = releaseSum(ctx, sumsURL, filepath.Base(path)); err == nil {
			if err = download(ctx, url, dir, path, sum); err == nil {
				return path, ver, nil
			}
		}
	}
	cached, _ := filepath.Glob(filepath.Join(dir, "iot-firmware-*"+suffix))
	if len(cached) == 0 {
		return "", "", err
	}
	sort.Slice(cached, func(i, j int) bool { return modTime(cached[i]).After(modTime(cached[j])) })
	name := filepath.Base(cached[0])
	return cached[0], strings.TrimSuffix(strings.TrimPrefix(name, "iot-firmware-"), suffix), nil
}

func latestFactory(ctx context.Context, listURL, suffix string) (ver, url, sumsURL string, err error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, listURL, nil)
	req.Header.Set("Accept", "application/vnd.github+json")
	res, err := releaseClient.Do(req)
	if err != nil {
		return "", "", "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", "", "", fmt.Errorf("releases: http %d", res.StatusCode)
	}
	var releases []struct {
		Tag        string `json:"tag_name"`
		Draft      bool   `json:"draft"`
		Prerelease bool   `json:"prerelease"`
		Assets     []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&releases); err != nil {
		return "", "", "", fmt.Errorf("releases: %w", err)
	}
	for _, rel := range releases {
		v, ok := strings.CutPrefix(rel.Tag, "firmware/v")
		if !ok || rel.Draft || rel.Prerelease {
			continue
		}
		url, sumsURL = "", ""
		for _, a := range rel.Assets {
			switch a.Name {
			case "iot-firmware-" + v + suffix:
				url = a.URL
			case "checksums.txt":
				sumsURL = a.URL
			}
		}
		if url != "" && sumsURL != "" {
			return v, url, sumsURL, nil
		}
	}
	return "", "", "", errors.New("no firmware release has a " + suffix + " image with checksums")
}

// ponytail: the checksums come from the same release over HTTPS, so they catch
func releaseSum(ctx context.Context, url, name string) (sum [sha256.Size]byte, err error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	res, err := releaseClient.Do(req)
	if err != nil {
		return sum, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return sum, fmt.Errorf("checksums: http %d", res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return sum, fmt.Errorf("checksums: %w", err)
	}
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == name {
			h, err := hex.DecodeString(f[0])
			if err != nil || len(h) != sha256.Size {
				return sum, fmt.Errorf("checksums: bad entry for %s", name)
			}
			return [sha256.Size]byte(h), nil
		}
	}
	return sum, fmt.Errorf("checksums: no entry for %s", name)
}

func download(ctx context.Context, url, dir, path string, want [sha256.Size]byte) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	res, err := releaseClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("download: http %d", res.StatusCode)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "download-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	progress.Start("firmware", "Downloading the firmware", res.ContentLength)
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(progress.Reader("firmware", res.Body), maxFactoryImage+1))
	progress.Finish("firmware", err)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil && n > maxFactoryImage {
		err = errors.New("download: image larger than 8 MiB")
	}
	if err == nil && [sha256.Size]byte(h.Sum(nil)) != want {
		err = errors.New("download: image does not match the release's checksums.txt")
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func modTime(p string) time.Time {
	fi, err := os.Stat(p)
	if err != nil {
		return time.Time{}
	}
	return fi.ModTime()
}
