// Package fwbuild is machiotd's client for the fwbuild service, which turns a recipe and a
// generated loop into a firmware image. The deploy pipeline is its caller.
package fwbuild

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"go.uber.org/fx"

	"github.com/machiot/machiot/server/internal/config"
)

// maxImage bounds a downloaded image: the largest flash partition is well under it.
const maxImage = 8 << 20

// ErrOff means fwbuild.url is empty.
var ErrOff = errors.New("fwbuild: not configured (set fwbuild.url)")

// MismatchError means fwbuild was built from another version than machiotd; builds are refused.
type MismatchError struct{ Server, Builder string }

func (e *MismatchError) Error() string {
	return fmt.Sprintf("fwbuild: version %s does not match machiotd %s; deploy both from the same release", e.Builder, e.Server)
}

// HTTPError is a non-2xx answer; Msg is fwbuild's error text (a 400 explains a bad recipe).
type HTTPError struct {
	Status int
	Msg    string
}

func (e *HTTPError) Error() string { return fmt.Sprintf("fwbuild: %d %s", e.Status, e.Msg) }

// Request is one build. LoopCPP is nil for a direct (pins) build.
type Request struct {
	Recipe  json.RawMessage `json:"recipe"`
	LoopCPP *string         `json:"loop_cpp"`
	Version string          `json:"version"`
	// BuildKey is the PEM public key the image embeds next to the release key; nil when the
	// recipe's accept_build_key is false.
	BuildKey *string `json:"build_key"`
	// Factory asks for the full flash image for offset 0 (the USB flasher) instead of the OTA app.
	Factory bool `json:"factory,omitempty"`
}

// Status is a build's state: queued, building, done or failed.
type Status struct {
	State   string `json:"state"`
	LogTail string `json:"log_tail"`
}

// Client talks to fwbuild. A nil *Client is valid and answers ErrOff.
type Client struct {
	url, token, want string
	http             *http.Client

	mu sync.Mutex
	ok bool // the versions matched once; a mismatch is checked again on the next call
}

// New returns nil when fwbuild.url is empty.
func New(cfg config.Config) *Client {
	if cfg.FWBuild.URL == "" {
		return nil
	}
	return &Client{
		url:   strings.TrimRight(cfg.FWBuild.URL, "/"),
		token: cfg.FWBuild.Token,
		want:  cfg.Version,
		http:  &http.Client{Timeout: 30 * time.Second},
	}
}

// Ready checks that fwbuild runs the same version as machiotd.
func (c *Client) Ready(ctx context.Context) error {
	if c == nil {
		return ErrOff
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ok {
		return nil
	}
	var v struct {
		Version string `json:"version"`
	}
	if err := c.json(ctx, http.MethodGet, "/version", nil, &v); err != nil {
		return err
	}
	if v.Version != c.want {
		return &MismatchError{Server: c.want, Builder: v.Version}
	}
	c.ok = true
	return nil
}

// Start queues a build and returns its id.
func (c *Client) Start(ctx context.Context, r Request) (string, error) {
	if err := c.Ready(ctx); err != nil {
		return "", err
	}
	var out struct {
		ID string `json:"id"`
	}
	if err := c.json(ctx, http.MethodPost, "/builds", r, &out); err != nil {
		return "", err
	}
	return out.ID, nil
}

// Status reports a build.
func (c *Client) Status(ctx context.Context, id string) (Status, error) {
	var s Status
	if c == nil {
		return s, ErrOff
	}
	return s, c.json(ctx, http.MethodGet, "/builds/"+id, nil, &s)
}

// Image downloads a finished build's firmware.bin.
func (c *Client) Image(ctx context.Context, id string) ([]byte, error) {
	if c == nil {
		return nil, ErrOff
	}
	resp, err := c.do(ctx, http.MethodGet, "/builds/"+id+"/image", nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	return io.ReadAll(io.LimitReader(resp.Body, maxImage))
}

func (c *Client) json(ctx context.Context, method, path string, in, out any) error {
	resp, err := c.do(ctx, method, path, in)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(out)
}

func (c *Client) do(ctx context.Context, method, path string, in any) (*http.Response, error) {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.url+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fwbuild: %w", err)
	}
	if resp.StatusCode/100 != 2 {
		defer resp.Body.Close()
		var e struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&e)
		return nil, &HTTPError{Status: resp.StatusCode, Msg: e.Error}
	}
	return resp, nil
}

// Module provides *Client (nil when off) and logs the version handshake at start.
// It does not block start-up: fwbuild may come up after machiotd, and Start checks again.
var Module = fx.Module("fwbuild",
	fx.Provide(New),
	fx.Invoke(func(lc fx.Lifecycle, c *Client, l *slog.Logger) {
		if c == nil {
			return
		}
		lc.Append(fx.StartHook(func() {
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				if err := c.Ready(ctx); err != nil {
					l.Warn("fwbuild not ready; loop deploys will fail until it is", "err", err)
				}
			}()
		}))
	}),
)
