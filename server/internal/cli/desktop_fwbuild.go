package cli

import (
	"bufio"
	"context"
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
	"time"

	"github.com/machiot/machiot"
	"github.com/machiot/machiot/server/internal/progress"
)

const pioVersion = "platformio==6.1.19"

func (d *Desktop) startBuilder(ctx context.Context, dataDir string) error {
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
	port, err := d.freePort()
	if err != nil {
		return err
	}
	os.Setenv("MACHIOT_FWBUILD_URL", fmt.Sprintf("http://127.0.0.1:%d", port))
	os.Setenv("MACHIOT_FWBUILD_TOKEN_FILE", tokenFile)
	setDefaultEnv("MACHIOT_OTA_BUILD_KEY_FILE", key)
	// trust only this install. ponytail: release-signed OTA updates then need a USB flash of a release image.
	release := pub
	if f, ok := os.LookupEnv("MACHIOT_OTA_PUBLIC_KEY_FILE"); ok {
		release = f
	}
	progress.Start("builder", "Preparing the firmware builder", 0)
	go func() {
		err := d.runBuilder(ctx, dir, port, tokenFile, release)
		if err != nil {
			fmt.Fprintf(os.Stderr, "desktop: firmware builder: %v (log: %s)\n", err, filepath.Join(dir, "fwbuild.log"))
		}
		if progress.Running("builder") {
			progress.Finish("builder", err)
		}
	}()
	return nil
}

func (d *Desktop) runBuilder(ctx context.Context, dir string, port uint32, tokenFile, release string) error {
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
		"PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"),
		"PYTHONUNBUFFERED=1",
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
	progress.Update("builder", "Checking the ESP32 and ESP8266 toolchains", 0, 0)
	pkg := exec.Command(filepath.Join(bin, exe("pio")), "pkg", "install", "-d", filepath.Join(src, "firmware"),
		"-e", "esp32-standard", "-e", "esp8266-standard")
	pkg.Env, pkg.Stderr = env, logFile
	if out, err := pkg.StdoutPipe(); err == nil && pkg.Start() == nil {
		pioProgress(io.TeeReader(out, logFile))
		if err := pkg.Wait(); err != nil {
			fmt.Fprintf(os.Stderr, "desktop: toolchain install: %v (log: %s)\n", err, logFile.Name())
		}
	}
	env = append(env,
		"FWBUILD_TOKEN_FILE="+tokenFile,
		"FWBUILD_VERSION="+Version,
		"FWBUILD_HOST=127.0.0.1",
		"FWBUILD_PORT="+strconv.Itoa(int(port)),
		"IOT_OTA_PUBKEY="+release,
		"FWBUILD_EXIT_ON_EOF=1",
	)
	for quick := 0; quick < 5; {
		cmd := exec.Command(vpy, filepath.Join(src, "fwbuild", "server.py"))
		cmd.Env, cmd.Stdout, cmd.Stderr = env, logFile, logFile
		stdin, err := cmd.StdinPipe()
		if err != nil {
			return err
		}
		d.mu.Lock()
		if d.stopped {
			d.mu.Unlock()
			return nil
		}
		if err := cmd.Start(); err != nil {
			d.mu.Unlock()
			return err
		}
		d.builder, d.builderStdin = cmd, stdin
		d.mu.Unlock()
		if progress.Running("builder") {
			progress.Finish("builder", nil)
		}
		fmt.Fprintln(os.Stderr, "desktop: firmware builder running")
		began := time.Now()
		err = cmd.Wait()
		d.mu.Lock()
		done := d.stopped
		d.mu.Unlock()
		if done || ctx.Err() != nil {
			return nil
		}
		fmt.Fprintf(os.Stderr, "desktop: firmware builder exited (%v); restarting\n", err)
		if time.Since(began) < time.Minute {
			quick++
		} else {
			quick = 0
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(2 * time.Second):
		}
	}
	return errors.New("exited five times in a row; restart machiotd")
}

func (d *Desktop) stopBuilder() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.stopped = true
	if d.builder != nil && d.builder.Process != nil {
		killTree(d.builder.Process)
	}
}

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
