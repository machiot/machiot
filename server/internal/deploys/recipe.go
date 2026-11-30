// Package deploys builds a recipe (and a device's stored loop) into a signed image and flashes it
// with a single-device rollout.
package deploys

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"

	"github.com/machiot/machiot/profiles"
	"github.com/machiot/machiot/server/internal/loops"
)

// Recipe is what to build. Its JSON is the canonical form the version hash covers:
// struct field order, features sorted by Check.
type Recipe struct {
	Board          string   `json:"board"`
	Transport      string   `json:"transport"`
	Features       []string `json:"features"`
	Log            int      `json:"log"`
	AcceptBuildKey bool     `json:"accept_build_key"`
}

var (
	transports = []string{"mqtt", "ws", "http"}
	features   = []string{"pins", "telem", "taskman", "i2c"}
	// ErrDevVersion: a dev machiotd (version "dev") has no release base to hash against.
	ErrDevVersion = errors.New("deploys: this machiotd is a dev build; deploys need a release version")
	semverRE      = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$`)
)

// MaxVersion is kMaxVer in firmware/lib/IotCore/include/iot_config.h.
const MaxVersion = 31

// InvalidError is a recipe the server will not build; the API answers 400 invalid_recipe.
type InvalidError struct{ Msg string }

func (e *InvalidError) Error() string { return "invalid recipe: " + e.Msg }

func invalid(format string, a ...any) error { return &InvalidError{fmt.Sprintf(format, a...)} }

// Check validates r and sorts its features. loop is whether the build carries a loop.
func (r *Recipe) Check(loop bool) error {
	if p, err := profiles.Load(r.Board); err != nil || !p.HasCap("ota") {
		return invalid("board %q is unknown or has no ota", r.Board)
	}
	if !slices.Contains(transports, r.Transport) {
		return invalid("transport must be one of %v", transports)
	}
	if r.Features == nil {
		r.Features = []string{}
	}
	seen := map[string]bool{}
	for _, f := range r.Features {
		if !slices.Contains(features, f) {
			return invalid("unknown feature %q; features are %v", f, features)
		}
		if seen[f] {
			return invalid("features must be distinct: %q twice", f)
		}
		seen[f] = true
	}
	slices.Sort(r.Features)
	if r.Log != 0 && r.Log != 1 {
		return invalid("log must be 0 or 1")
	}
	if loop && seen["pins"] {
		return invalid("pins and a loop cannot share a build: the loop owns the pins")
	}
	return nil
}

// checkEmits refuses a loop that emits telemetry into a build with telem off. It reads the loop
// graph's EMIT_TELEM nodes (Compiled.Emits), not the generated C++.
func checkEmits(r Recipe, c loops.Compiled) error {
	if slices.Contains(r.Features, "telem") {
		return nil
	}
	for _, e := range c.Emits {
		if e.Telem {
			return invalid("the loop emits telemetry (node %s) but the recipe has telem off", e.Node)
		}
	}
	return nil
}

// Version is <base>+<first 8 hex of SHA-256(recipe JSON, loop_cpp, base, build key)>.
// The build key is always hashed, even when the recipe rejects it: a rotated key rebuilds every
// cached image, and no key configured hashes as an empty part.
func Version(base string, r Recipe, loopCPP string, buildPub []byte) (string, error) {
	if !semverRE.MatchString(base) {
		return "", ErrDevVersion
	}
	raw, err := json.Marshal(r)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	for _, part := range [][]byte{raw, []byte(loopCPP), []byte(base), buildPub} {
		h.Write(part)
		h.Write([]byte{0})
	}
	v := base + "+" + hex.EncodeToString(h.Sum(nil))[:8]
	if len(v) > MaxVersion {
		return "", invalid("version %s is over %d characters; shorten the release version", v, MaxVersion)
	}
	return v, nil
}
