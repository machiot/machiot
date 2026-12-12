package sim

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/machiot/machiot/profiles"
)

func LoadFleet(path string) ([]Creds, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var cs []Creds
	if err := json.Unmarshal(b, &cs); err != nil {
		return nil, fmt.Errorf("sim: %s: %w", path, err)
	}
	return cs, nil
}

func SaveFleet(path string, cs []Creds) error {
	b, err := json.MarshalIndent(cs, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o600)
}

func GrowFleet(ctx context.Context, server, bearer, board, fw string, have []Creds, n int) ([]Creds, error) {
	out := append([]Creds(nil), have...)
	var mu sync.Mutex
	var first error
	var wg sync.WaitGroup
	sem := make(chan struct{}, 16)
	for range n - len(have) {
		mu.Lock()
		stop := first != nil
		mu.Unlock()
		if stop || ctx.Err() != nil {
			break
		}
		sem <- struct{}{}
		wg.Go(func() {
			defer func() { <-sem }()
			c, err := provisionOne(ctx, server, bearer, board, fw)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				first = cmp.Or(first, err)
				return
			}
			out = append(out, c)
		})
	}
	wg.Wait()
	return out, cmp.Or(first, ctx.Err())
}

func provisionOne(ctx context.Context, server, bearer, board, fw string) (Creds, error) {
	body, _ := json.Marshal(map[string]string{"board": board})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(server, "/")+"/api/v1/provisioning-tokens", bytes.NewReader(body))
	if err != nil {
		return Creds{}, err
	}
	req.Header.Set("Authorization", bearer)
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return Creds{}, fmt.Errorf("provisioning token: %w", err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<16))
	if res.StatusCode != http.StatusCreated {
		return Creds{}, fmt.Errorf("provisioning token: %s: %s", res.Status, bytes.TrimSpace(b))
	}
	var tok struct{ Token string }
	if err := json.Unmarshal(b, &tok); err != nil || tok.Token == "" {
		return Creds{}, errors.New("provisioning token: response has no token")
	}
	return Provision(ctx, server, tok.Token, board, fw)
}

type FleetOptions struct {
	Transports     []string
	URLs           map[string]string
	FW             string
	Chaos          Chaos
	TelemetryEvery time.Duration
	StatsEvery     time.Duration
	OTARollbacks   int
	Parallel       int
	Log            *slog.Logger
}

type Fleet struct {
	Sims   []*Sim
	Failed int
}

func StartFleet(cs []Creds, o FleetOptions) *Fleet {
	if len(o.Transports) == 0 {
		o.Transports = []string{"mqtt"}
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	f := &Fleet{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, cmp.Or(o.Parallel, 64))
	profs := map[string]profiles.Profile{}
	for i, c := range cs {
		tr := o.Transports[i%len(o.Transports)]
		url := cmp.Or(o.URLs[tr], c.Endpoints[tr])
		prof, ok := profs[c.Board]
		if !ok {
			p, err := profiles.Load(c.Board)
			if err != nil {
				o.Log.Error("fleet: board profile", "board", c.Board, "err", err)
				f.Failed++
				continue
			}
			prof, profs[c.Board] = p, p
		}
		sem <- struct{}{}
		wg.Go(func() {
			defer func() { <-sem }()
			s, err := Start(Options{URL: url, DeviceID: c.DeviceID, Secret: c.Secret, Profile: prof, FW: o.FW, Chaos: o.Chaos,
				TelemetryEvery: o.TelemetryEvery, StatsEvery: o.StatsEvery, OTARollback: i < o.OTARollbacks,
				Log: o.Log.With("device_id", c.DeviceID, "transport", tr)})
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				o.Log.Warn("fleet: connect failed", "device_id", c.DeviceID, "transport", tr, "err", err)
				f.Failed++
				return
			}
			f.Sims = append(f.Sims, s)
		})
	}
	wg.Wait()
	return f
}

func (f *Fleet) Close() {
	var wg sync.WaitGroup
	for _, s := range f.Sims {
		wg.Go(s.Close)
	}
	wg.Wait()
}
