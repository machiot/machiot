package cli

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/machiot/machiot"
	"github.com/machiot/machiot/server/internal/progress"
)

// The fwbuild that desktop mode runs; Close stops it.
var (
	builderMu sync.Mutex
	builder   *exec.Cmd
	stopped   bool
)

// pioVersion is what fwbuild/Dockerfile installs.
const pioVersion = "platformio==6.1.19"

// desktopBuilder runs fwbuild for loop deploys and the Firmware tab: the system's Python 3 (else a private
// one it downloads), PlatformIO in a venv under dataDir/fwbuild, and the firmware sources embedded in
// machiotd. Each step reports to the "builder" progress task for the dashboard. It sets
// the fwbuild and build key settings now and installs in the background, so serve starts at once; a
// deploy waits in Queued until the builder answers. A fwbuild.url the user set wins: nothing runs.
func desktopBuilder(dataDir string) error {
	if _, ok := os.LookupEnv("MACHIOT_FWBUILD_URL"); ok {
		return nil
	}
	dir := filepath.Join(dataDir, "fwbuild")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("desktop: %w", err)
	}
	tokenFile := filepath.Join(dir, "token")
	if _, err := loadSecret(tokenFile); err != nil {
		return err
	}
	key, pub := filepath.Join(dir, "build.pem"), filepath.Join(dir, "build.pub.pem")
	if err := buildKey(key, pub); err != nil {
		return fmt.Errorf("desktop: build key: %w", err)
	}
	port, err := freePort()
	if err != nil {
		return err
	}
	os.Setenv("MACHIOT_FWBUILD_URL", fmt.Sprintf("http://127.0.0.1:%d", port))
	os.Setenv("MACHIOT_FWBUILD_TOKEN_FILE", tokenFile)
	setDefaultEnv("MACHIOT_OTA_BUILD_KEY_FILE", key)
	// The release key slot: a configured ota.public_key_file, else the build key, so images built here
	// trust only this install. ponytail: release-signed OTA updates then need a USB flash of a release image.
	release := pub
	if f, ok := os.LookupEnv("MACHIOT_OTA_PUBLIC_KEY_FILE"); ok {
		release = f
	}
	progress.Start("builder", "Preparing the firmware builder", 0)
	go func() {
		err := runBuilder(dir, port, tokenFile, release)
		if err != nil {
			fmt.Fprintf(os.Stderr, "desktop: firmware builder: %v (log: %s)\n", err, filepath.Join(dir, "fwbuild.log"))
		}
		if progress.Running("builder") { // else it finished when fwbuild started
			progress.Finish("builder", err)
		}
	}()
	return nil
}

func runBuilder(dir string, port uint32, tokenFile, release string) error {
	logFile, err := os.OpenFile(filepath.Join(dir, "fwbuild.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer logFile.Close()
	src := filepath.Join(dir, "src")
	if err := extract(src); err != nil {
		return err
	}
	venv := filepath.Join(dir, "venv")
	bin := filepath.Join(venv, "bin")
	if runtime.GOOS == "windows" {
		bin = filepath.Join(venv, "Scripts")
	}
	vpy := filepath.Join(bin, "python")
	env := append(os.Environ(),
		"PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"), // build.py runs pio by name
		"PYTHONUNBUFFERED=1",
		// Library examples nest deep and Windows paths stop at 260 characters: keep them out of the data dir.
		// ponytail: a very long user name can still exceed it; enable Windows long paths then.
		"PLATFORMIO_LIBDEPS_DIR="+filepath.Join(home(), ".platformio", "machiot-libdeps"),
	)
	if _, err := os.Stat(filepath.Join(bin, exe("pio"))); err != nil {
		py := findPython()
		if py == nil {
			if py, err = privatePython(dir); err != nil {
				return fmt.Errorf("python: %w", err)
			}
		}
		fmt.Fprintln(os.Stderr, "desktop: installing the firmware builder (PlatformIO)")
		progress.Update("builder", "Installing PlatformIO (one time, a minute or two)", 0, 0)
		if err := runLogged(logFile, append(py, "-m", "venv", venv)...); err != nil {
			return fmt.Errorf("python -m venv: %w", err)
		}
		if err := runLogged(logFile, vpy, "-m", "pip", "install", "--disable-pip-version-check", pioVersion); err != nil {
			return fmt.Errorf("pip install %s: %w", pioVersion, err)
		}
	}
	// The toolchains (about 1 GB) now rather than in the first build, with progress. Quick when installed.
	progress.Update("builder", "Checking the ESP32 and ESP8266 toolchains", 0, 0)
	pkg := exec.Command(filepath.Join(bin, exe("pio")), "pkg", "install", "-d", filepath.Join(src, "firmware"),
		"-e", "esp32-standard", "-e", "esp8266-standard")
	pkg.Env, pkg.Stderr = env, logFile
	if out, err := pkg.StdoutPipe(); err == nil && pkg.Start() == nil {
		pioProgress(io.TeeReader(out, logFile))
		if err := pkg.Wait(); err != nil { // offline, say: the first build tries again
			fmt.Fprintf(os.Stderr, "desktop: toolchain install: %v (log: %s)\n", err, logFile.Name())
		}
	}
	cmd := exec.Command(vpy, filepath.Join(src, "fwbuild", "server.py"))
	cmd.Env = append(env,
		"FWBUILD_TOKEN_FILE="+tokenFile,
		"FWBUILD_VERSION="+Version,
		"FWBUILD_HOST=127.0.0.1",
		"FWBUILD_PORT="+strconv.Itoa(int(port)),
		"IOT_OTA_PUBKEY="+release,
	)
	cmd.Stdout, cmd.Stderr = logFile, logFile
	builderMu.Lock()
	if stopped {
		builderMu.Unlock()
		return nil
	}
	if err := cmd.Start(); err != nil {
		builderMu.Unlock()
		return err
	}
	builder = cmd
	builderMu.Unlock()
	progress.Finish("builder", nil)
	fmt.Fprintln(os.Stderr, "desktop: firmware builder running")
	err = cmd.Wait()
	builderMu.Lock()
	defer builderMu.Unlock()
	if stopped {
		return nil
	}
	return fmt.Errorf("exited: %v", err) // ponytail: no restart; restart machiotd
}

// stopBuilder stops fwbuild, if desktopBuilder started one.
func stopBuilder() {
	builderMu.Lock()
	defer builderMu.Unlock()
	stopped = true
	if builder != nil && builder.Process != nil {
		_ = builder.Process.Kill()
	}
}

// extract writes the embedded sources to dir, over a previous copy: PlatformIO's .pio cache stays.
// ponytail: files a newer machiotd dropped stay behind; harmless unless a build globs them.
func extract(dir string) error {
	return fs.WalkDir(machiot.Sources, ".", func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		out := filepath.Join(dir, filepath.FromSlash(p))
		if e.IsDir() {
			return os.MkdirAll(out, 0o700)
		}
		b, err := machiot.Sources.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(out, b, 0o600)
	})
}

// buildKey creates the ECDSA P-256 build key (PKCS #8) and its public key once.
func buildKey(key, pub string) error {
	if _, err := os.Stat(key); err == nil {
		if _, err := os.Stat(pub); err == nil {
			return nil
		}
	}
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	der, err := x509.MarshalPKCS8PrivateKey(k)
	if err != nil {
		return err
	}
	pder, err := x509.MarshalPKIXPublicKey(&k.PublicKey)
	if err != nil {
		return err
	}
	if err := os.WriteFile(key, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0o600); err != nil {
		return err
	}
	return os.WriteFile(pub, pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pder}), 0o600)
}

var pyVersion = regexp.MustCompile(`Python 3\.(\d+)`)

// findPython returns the command of a Python 3.9+ on PATH. The Windows Store stub fails --version.
func findPython() []string {
	cands := [][]string{{"python3"}, {"python"}}
	if runtime.GOOS == "windows" {
		cands = [][]string{{"py", "-3"}, {"python"}, {"python3"}}
	}
	for _, c := range cands {
		out, err := exec.Command(c[0], append(c[1:], "--version")...).CombinedOutput()
		if m := pyVersion.FindSubmatch(out); err == nil && m != nil {
			if minor, _ := strconv.Atoi(string(m[1])); minor >= 9 {
				return c
			}
		}
	}
	return nil
}

// pioProgress reports PlatformIO's "Installing <package>" and "Downloading 0% 10% …" (its output when
// not on a terminal) to the builder task.
func pioProgress(r io.Reader) {
	sc := bufio.NewScanner(r)
	sc.Split(bufio.ScanWords)
	prev, phase := "", ""
	for sc.Scan() {
		w := sc.Text()
		switch {
		case prev == "Installing":
			progress.Update("builder", "Downloading "+w+" (one time; the toolchains are about 1 GB)", 0, 0)
		case w == "Downloading" || w == "Unpacking":
			phase = w
		case phase == "Downloading" && strings.HasSuffix(w, "%"):
			if n, err := strconv.Atoi(strings.TrimSuffix(w, "%")); err == nil {
				progress.Update("builder", "", int64(n), 100)
			}
		}
		prev = w
	}
}

func runLogged(log *os.File, args ...string) error {
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Stdout, cmd.Stderr = log, log
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return fmt.Errorf("exit %d", ee.ExitCode())
		}
		return err
	}
	return nil
}

func home() string {
	h, _ := os.UserHomeDir()
	return h
}

func exe(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}
