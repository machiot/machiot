package cli

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/machiot/machiot/server/internal/progress"
)

// Standalone CPython builds (github.com/astral-sh/python-build-standalone), pinned with their SHA-256.
const pythonRelease = "20261201"

var pythonBuilds = map[string][2]string{
	"windows/amd64": {"x86_64-pc-windows-msvc", "952f83b16f7e8023bac5e1c48dba9e4c1b9a14d63341eb5433c05869093acb97"},
	"windows/arm64": {"aarch64-pc-windows-msvc", "78595db52b1583c4be3491581ec4116a0973e3ec22a8f216b6675fbac544fdfd"},
	"darwin/amd64":  {"x86_64-apple-darwin", "67787e702e1deee0e5b718668371b122ae3df669298890c47a5a1b03874b1607"},
	"darwin/arm64":  {"aarch64-apple-darwin", "36a3944fac60849b70a557f7b3ae6bbe71ffd8776a903b836e9517067de83f65"},
	"linux/amd64":   {"x86_64-unknown-linux-gnu", "9c494efad4224aa6f6ed2e0083ff26abd2a743c6698451fd99758974b453a617"},
	"linux/arm64":   {"aarch64-unknown-linux-gnu", "75e8448caee1ad84d8ed3b923e7f48046da746b5f944acc9ff0834b5d27d4f67"},
}

// privatePython returns the command of a Python under dir/python, downloading and checking it once
// (about 30 MB), for computers without Python 3.9+.
func privatePython(dir string) ([]string, error) {
	py := filepath.Join(dir, "python", "bin", "python3")
	if runtime.GOOS == "windows" {
		py = filepath.Join(dir, "python", "python.exe")
	}
	if _, err := os.Stat(py); err == nil {
		return []string{py}, nil
	}
	b, ok := pythonBuilds[runtime.GOOS+"/"+runtime.GOARCH]
	if !ok {
		return nil, fmt.Errorf("no Python download for %s/%s; install Python 3.9 or newer and restart", runtime.GOOS, runtime.GOARCH)
	}
	url := fmt.Sprintf("https://github.com/astral-sh/python-build-standalone/releases/download/%s/cpython-3.12.16%%2B%s-%s-install_only_stripped.tar.gz",
		pythonRelease, pythonRelease, b[0])
	fmt.Fprintln(os.Stderr, "desktop: downloading Python for the firmware builder")
	progress.Update("builder", "Downloading Python (one time, about 30 MB)", 0, 0)
	res, err := http.Get(url)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download: http %d", res.StatusCode)
	}
	progress.Update("builder", "", 0, res.ContentLength)
	tmp, err := os.CreateTemp(dir, "python-*.tar.gz")
	if err != nil {
		return nil, err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(tmp, h), progress.Reader("builder", res.Body)); err != nil {
		return nil, err
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != b[1] {
		return nil, fmt.Errorf("download: sha256 %s, want %s", got, b[1])
	}
	progress.Update("builder", "Unpacking Python", 0, 0)
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	staging := filepath.Join(dir, "python.partial")
	os.RemoveAll(staging)
	if err := untar(tmp, staging); err != nil {
		return nil, err
	}
	if err := os.Rename(filepath.Join(staging, "python"), filepath.Join(dir, "python")); err != nil {
		return nil, err
	}
	os.RemoveAll(staging)
	return []string{py}, nil
}

// untar unpacks a .tar.gz into dir, refusing paths that leave it.
func untar(r io.Reader, dir string) error {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return err
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		name := filepath.FromSlash(strings.TrimPrefix(h.Name, "./"))
		if !filepath.IsLocal(name) {
			return fmt.Errorf("untar: bad path %q", h.Name)
		}
		out := filepath.Join(dir, name)
		switch h.Typeflag {
		case tar.TypeDir:
			err = os.MkdirAll(out, 0o755)
		case tar.TypeReg:
			err = writeFile(out, tr, h.FileInfo().Mode().Perm())
		case tar.TypeSymlink: // bin/python3 -> python3.12; a link out of dir is never followed by untar itself
			if err = os.MkdirAll(filepath.Dir(out), 0o755); err == nil {
				err = os.Symlink(h.Linkname, out)
			}
		}
		if err != nil {
			return err
		}
	}
}

func writeFile(path string, r io.Reader, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode|0o200)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, r); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
