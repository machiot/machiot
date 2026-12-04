package api

import (
	"context"
	"encoding/base64"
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

	"github.com/machiot/machiot/server/internal/deploys"
	"github.com/machiot/machiot/server/internal/httpserver"
	"github.com/machiot/machiot/server/internal/progress"
)

// deviceSetup tells the dashboard's USB flasher what to give a device in
// serial setup: the server URL and, for a private CA, the CA (base64 DER,
// the firmware's "CA certificate" prompt). An empty ca keeps the built-in one.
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

// wifiNetworks lists the Wi-Fi networks this computer sees, for the USB
// flasher's Wi-Fi name field. Only in desktop mode (server.local_addr set): a
// remote server's neighbours mean nothing to the browser. A failed scan (no
// adapter, Wi-Fi off) is an empty list; the field stays free text.
// ponytail: Windows (netsh) and Linux (nmcli) only, and 5 GHz-only networks
// are listed too; system_profiler on macOS and a band filter if users ask.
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

// parseSSIDs reads netsh's "SSID 1 : name" lines, or nmcli's one name per line,
// dropping hidden (empty) and repeated names.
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

// factoryEnvs maps a board to the firmware env whose full flash image the dashboard flashes.
var factoryEnvs = map[string]string{"esp32-devkit": "esp32-standard", "esp8266-nodemcu": "esp8266-standard"}

// releasesURL lists the GitHub releases; a variable so tests can point it at a fake.
var releasesURL = "https://api.github.com/repos/machiot/machiot/releases?per_page=30"

const maxFactoryImage = 8 << 20

// factoryImage serves the board's full flash image (offset 0) from the latest
// firmware release, downloaded once into ota.storage_dir/factory. Offline,
// it serves the newest cached one. X-Firmware-Version names the version.
// ponytail: the image is trusted as GitHub serves it over HTTPS; the release
// signs only the app images, sign factory images too if that matters.
func factoryImage(d Deps) http.Handler {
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
		// A built image accepts the build key, so the device takes deploys; a release image from GitHub
		// trusts only the release key and would refuse them.
		path, ver, err := "", "", error(deploys.ErrOff)
		if d.Deploys != nil {
			progress.Start("firmware", "Building the firmware (about a minute)", 0)
			path, ver, err = d.Deploys.Factory(r.Context(), r.PathValue("board"), dir)
			progress.Finish("firmware", nil) // a failure is reported in the response
		}
		if errors.Is(err, deploys.ErrOff) || errors.Is(err, deploys.ErrNoBuildKey) || errors.Is(err, deploys.ErrDevVersion) {
			path, ver, err = fetchFactory(r.Context(), dir, env)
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

// desktopStatus serves GET /api/v1/desktop/status, without sign-in but only on the loopback
// listener: desktop mode's downloads and installs, for progress bars. Elsewhere it is 404.
func desktopStatus(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !httpserver.Local(r, d.Cfg.Server.LocalAddr) {
			http.NotFound(w, r)
			return
		}
		httpserver.WriteJSON(w, http.StatusOK, map[string]any{"ready": true, "tasks": progress.Snapshot()})
	})
}

// fetchFactory returns the cached path and version of env's factory image,
// downloading the latest release's when it is not cached yet.
func fetchFactory(ctx context.Context, dir, env string) (path, ver string, err error) {
	suffix := "-" + env + ".factory.bin"
	ver, url, err := latestFactory(ctx, suffix)
	if err == nil {
		path = filepath.Join(dir, "iot-firmware-"+ver+suffix)
		if _, statErr := os.Stat(path); statErr == nil {
			return path, ver, nil
		}
		if err = download(ctx, url, dir, path); err == nil {
			return path, ver, nil
		}
	}
	// Offline (or GitHub down): the newest image already here.
	cached, _ := filepath.Glob(filepath.Join(dir, "iot-firmware-*"+suffix))
	if len(cached) == 0 {
		return "", "", err
	}
	sort.Slice(cached, func(i, j int) bool { return modTime(cached[i]).After(modTime(cached[j])) })
	name := filepath.Base(cached[0])
	return cached[0], strings.TrimSuffix(strings.TrimPrefix(name, "iot-firmware-"), suffix), nil
}

// latestFactory finds the newest published firmware release with an asset ending in suffix.
func latestFactory(ctx context.Context, suffix string) (ver, url string, err error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, releasesURL, nil)
	req.Header.Set("Accept", "application/vnd.github+json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("releases: http %d", res.StatusCode)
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
		return "", "", fmt.Errorf("releases: %w", err)
	}
	for _, rel := range releases { // GitHub lists the newest first
		v, ok := strings.CutPrefix(rel.Tag, "firmware/v")
		if !ok || rel.Draft || rel.Prerelease {
			continue
		}
		for _, a := range rel.Assets {
			if a.Name == "iot-firmware-"+v+suffix {
				return v, a.URL, nil
			}
		}
	}
	return "", "", errors.New("no firmware release has a " + suffix + " image")
}

func download(ctx context.Context, url, dir, path string) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	res, err := http.DefaultClient.Do(req)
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
	defer os.Remove(tmp.Name()) // no-op after the rename
	progress.Start("firmware", "Downloading the firmware", res.ContentLength)
	n, err := io.Copy(tmp, io.LimitReader(progress.Reader("firmware", res.Body), maxFactoryImage+1))
	progress.Finish("firmware", err)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil && n > maxFactoryImage {
		err = errors.New("download: image larger than 8 MiB")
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
