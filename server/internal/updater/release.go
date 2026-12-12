package updater

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

var ReleasesURL = "https://api.github.com/repos/machiot/machiot/releases?per_page=100"

const (
	maxReleaseResponse   = 4 << 20
	installerGraceWindow = 15 * time.Minute
)

type AssetKind string

const (
	AssetInstaller AssetKind = "installer"
	AssetArchive   AssetKind = "archive"
)

type Asset struct {
	Name   string `json:"name"`
	URL    string `json:"browser_download_url"`
	Size   int64  `json:"size"`
	Digest string `json:"digest"`
}

type Release struct {
	Version     string
	Tag         string
	HTMLURL     string
	Notes       string
	PublishedAt time.Time
	Asset       Asset
	AssetKind   AssetKind
	ChecksumURL string
}

type githubRelease struct {
	Tag         string    `json:"tag_name"`
	HTMLURL     string    `json:"html_url"`
	Body        string    `json:"body"`
	Draft       bool      `json:"draft"`
	Prerelease  bool      `json:"prerelease"`
	PublishedAt time.Time `json:"published_at"`
	Assets      []Asset   `json:"assets"`
}

type Platform struct {
	GOOS   string
	GOARCH string
	Linux  string
}

func CurrentPlatform() Platform {
	p := Platform{GOOS: runtime.GOOS, GOARCH: runtime.GOARCH}
	if runtime.GOOS == "linux" {
		p.Linux = detectLinuxPkg()
	}
	return p
}

func detectLinuxPkg() string {
	if _, err := os.Stat("/etc/debian_version"); err == nil {
		return "deb"
	}
	if _, err := os.Stat("/etc/redhat-release"); err == nil {
		return "rpm"
	}
	if _, err := exec.LookPath("dpkg"); err == nil {
		return "deb"
	}
	if _, err := exec.LookPath("rpm"); err == nil {
		return "rpm"
	}
	return ""
}

func FetchLatestRelease(ctx context.Context, client *http.Client, plat Platform, now time.Time) (*Release, error) {
	if client == nil {
		client = http.DefaultClient
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ReleasesURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "machiotd-updater")

	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("github releases: http %d", res.StatusCode)
	}

	var list []githubRelease
	if err := json.NewDecoder(io.LimitReader(res.Body, maxReleaseResponse)).Decode(&list); err != nil {
		return nil, fmt.Errorf("github releases: %w", err)
	}

	var best *Release
	var bestSV Semver
	for _, raw := range list {
		if raw.Draft || raw.Prerelease {
			continue
		}
		if !strings.HasPrefix(raw.Tag, "v") {
			continue
		}
		ver := strings.TrimPrefix(raw.Tag, "v")
		sv, ok := ParseVersion(ver)
		if !ok || sv.Pre != "" {
			continue
		}
		asset, kind, ok := selectAsset(raw.Assets, ver, plat, raw.PublishedAt, now)
		if !ok {
			continue
		}
		if best == nil || sv.Compare(bestSV) > 0 {
			bestSV = sv
			best = &Release{
				Version:     ver,
				Tag:         raw.Tag,
				HTMLURL:     raw.HTMLURL,
				Notes:       raw.Body,
				PublishedAt: raw.PublishedAt,
				Asset:       asset,
				AssetKind:   kind,
				ChecksumURL: findAssetURL(raw.Assets, "checksums.txt"),
			}
		}
	}
	if best == nil {
		return nil, errors.New("no matching server release found")
	}
	return best, nil
}

func findAssetURL(assets []Asset, name string) string {
	for _, a := range assets {
		if a.Name == name {
			return a.URL
		}
	}
	return ""
}

func selectAsset(assets []Asset, ver string, plat Platform, publishedAt, now time.Time) (Asset, AssetKind, bool) {
	byName := make(map[string]Asset, len(assets))
	for _, a := range assets {
		byName[a.Name] = a
	}

	var installers, archives []string
	switch plat.GOOS {
	case "windows":
		installers = []string{fmt.Sprintf("machiot-%s-windows-setup.exe", ver)}
		archives = []string{fmt.Sprintf("machiot_%s_windows_%s.zip", ver, plat.GOARCH)}
	case "darwin":
		installers = []string{fmt.Sprintf("machiot-%s-macos.pkg", ver)}
		archives = []string{fmt.Sprintf("machiot_%s_darwin_%s.tar.gz", ver, plat.GOARCH)}
	case "linux":
		switch plat.Linux {
		case "deb":
			installers = []string{fmt.Sprintf("machiot_%s_%s.deb", ver, plat.GOARCH)}
		case "rpm":
			installers = []string{fmt.Sprintf("machiot_%s_%s.rpm", ver, plat.GOARCH)}
			if plat.GOARCH == "amd64" {
				installers = append(installers, fmt.Sprintf("machiot_%s_x86_64.rpm", ver))
			} else if plat.GOARCH == "arm64" {
				installers = append(installers, fmt.Sprintf("machiot_%s_aarch64.rpm", ver))
			}
		}
		archives = []string{fmt.Sprintf("machiot_%s_linux_%s.tar.gz", ver, plat.GOARCH)}
	default:
		archives = []string{fmt.Sprintf("machiot_%s_%s_%s.tar.gz", ver, plat.GOOS, plat.GOARCH)}
	}

	for _, name := range installers {
		if a, ok := byName[name]; ok {
			return a, AssetInstaller, true
		}
	}
	if (plat.GOOS == "windows" || plat.GOOS == "darwin") && !publishedAt.IsZero() && now.Sub(publishedAt) < installerGraceWindow {
		return Asset{}, "", false
	}
	for _, name := range archives {
		if a, ok := byName[name]; ok {
			return a, AssetArchive, true
		}
	}
	return Asset{}, "", false
}
