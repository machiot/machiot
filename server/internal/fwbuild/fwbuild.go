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

const maxImage = 8 << 20

var ErrOff = errors.New("fwbuild: not configured (set fwbuild.url)")

type MismatchError struct{ Server, Builder string }

func (e *MismatchError) Error() string {
	return fmt.Sprintf("fwbuild: version %s does not match machiotd %s; deploy both from the same release", e.Builder, e.Server)
}

type HTTPError struct {
	Status int
	Msg    string
}

func (e *HTTPError) Error() string { return fmt.Sprintf("fwbuild: %d %s", e.Status, e.Msg) }

type Request struct {
	Recipe   json.RawMessage `json:"recipe"`
	LoopCPP  *string         `json:"loop_cpp"`
	Version  string          `json:"version"`
	BuildKey *string         `json:"build_key"`
	Factory  bool            `json:"factory,omitempty"`
}

type Status struct {
	State   string `json:"state"`
	LogTail string `json:"log_tail"`
}

type Client struct {
	url, token, want string
	http             *http.Client

	mu sync.Mutex
	ok bool
}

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

func (c *Client) Status(ctx context.Context, id string) (Status, error) {
	var s Status
	if c == nil {
		return s, ErrOff
	}
	return s, c.json(ctx, http.MethodGet, "/builds/"+id, nil, &s)
}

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
