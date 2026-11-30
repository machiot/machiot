// Package loadtest drives commands at a running server and reports their
// latency together with the server's CPU and memory (docs/testing.md).
package loadtest

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// httpClient bounds each REST call so a stalled server cannot hang the run.
var httpClient = &http.Client{Timeout: 30 * time.Second}

type Options struct {
	Server     string
	Bearer     string
	Devices    []string
	Duration   time.Duration
	Rate       float64
	MetricsURL string
	Log        *slog.Logger
}

type Report struct {
	Devices, Connected    int
	Duration              time.Duration
	Sent, OK, NotOK, Lost int
	P50, P95, P99, Max    time.Duration
	CPU                   float64
	RSS                   float64
	RowsPerSec            float64 // -1 = not measured
}

// final is a command status that no longer changes.
func final(status string) bool {
	switch status {
	case "ok", "rejected", "error", "expired":
		return true
	}
	return false
}

type result struct {
	at     time.Time
	status string
}

// tracker joins POST replies with live events; either can come first.
type tracker struct {
	mu      sync.Mutex
	started map[string]time.Time
	done    map[string]result
	lat     []time.Duration
	ok, bad int
	active  bool // false once the run has stopped counting; later events are ignored
}

func (k *tracker) settle(id string) { // mu held
	t0, ok1 := k.started[id]
	r, ok2 := k.done[id]
	if !ok1 || !ok2 {
		return
	}
	delete(k.started, id)
	delete(k.done, id)
	if r.status == "ok" {
		k.ok++
		k.lat = append(k.lat, r.at.Sub(t0))
	} else {
		k.bad++
	}
}

func Run(ctx context.Context, o Options) (Report, error) {
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if len(o.Devices) == 0 || o.Rate <= 0 {
		return Report{}, fmt.Errorf("loadtest: need devices and a positive rate")
	}
	k := &tracker{started: map[string]time.Time{}, done: map[string]result{}, active: true}
	lctx, stopLive := context.WithCancel(ctx)
	defer stopLive()
	if err := k.listen(lctx, o); err != nil {
		return Report{}, err
	}
	smp := &sampler{url: o.MetricsURL, log: o.Log}
	smp.sample(ctx)
	sctx, stopSampling := context.WithCancel(ctx)
	go smp.every(sctx, 5*time.Second)

	r := Report{Devices: len(o.Devices)}
	t0 := time.Now()
	tick := time.NewTicker(time.Duration(float64(time.Second) / o.Rate))
	var wg sync.WaitGroup
	for i := 0; time.Since(t0) < o.Duration && ctx.Err() == nil; i++ {
		<-tick.C
		dev := o.Devices[i%len(o.Devices)]
		r.Sent++
		wg.Go(func() {
			start := time.Now()
			id, err := send(ctx, o, dev)
			if err != nil {
				o.Log.Warn("loadtest: send", "err", err)
				k.mu.Lock()
				k.bad++
				k.mu.Unlock()
				return
			}
			k.mu.Lock()
			k.started[id] = start
			k.settle(id)
			k.mu.Unlock()
		})
	}
	tick.Stop()
	wg.Wait()
	r.Duration = time.Since(t0)
	for end := time.Now().Add(15 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		k.mu.Lock()
		left := len(k.started)
		k.mu.Unlock()
		if left == 0 {
			break
		}
	}
	stopSampling()
	smp.sample(ctx)

	k.mu.Lock()
	defer k.mu.Unlock()
	k.active = false
	r.OK, r.NotOK, r.Lost = k.ok, k.bad, len(k.started)
	r.setLatencies(k.lat)
	r.Connected, r.CPU, r.RSS, r.RowsPerSec = smp.result()
	return r, nil
}

func send(ctx context.Context, o Options, dev string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, "POST", o.Server+"/api/v1/devices/"+dev+"/commands", strings.NewReader(`{"name":"ping"}`))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", o.Bearer)
	req.Header.Set("Content-Type", "application/json")
	res, err := httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<16))
	if res.StatusCode != http.StatusCreated {
		return "", fmt.Errorf("POST commands: %d %s", res.StatusCode, b)
	}
	var c struct{ ID string }
	if err := json.Unmarshal(b, &c); err != nil || c.ID == "" {
		return "", fmt.Errorf("POST commands reply %s: %v", b, err)
	}
	return c.ID, nil
}

// listen follows the live WebSocket until ctx ends, redialling if the
// server drops a slow subscriber. Results missed while it was away count as
// Lost.
func (k *tracker) listen(ctx context.Context, o Options) error {
	url := "ws" + strings.TrimPrefix(o.Server, "http") + "/api/v1/live"
	dial := func() (*websocket.Conn, error) {
		c, _, err := websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {o.Bearer}}})
		return c, err
	}
	c, err := dial()
	if err != nil {
		return fmt.Errorf("loadtest: live: %w", err)
	}
	go func() {
		for ctx.Err() == nil {
			_, b, err := c.Read(ctx)
			if err != nil {
				if ctx.Err() != nil {
					break
				}
				o.Log.Warn("loadtest: live dropped, redialling", "err", err)
				time.Sleep(time.Second)
				if c, err = dial(); err != nil {
					o.Log.Error("loadtest: live redial failed; results from now on count as lost", "err", err)
					return
				}
				continue
			}
			var e struct {
				Type string
				Data struct{ ID, Status string }
			}
			if json.Unmarshal(b, &e) != nil || e.Type != "command" || !final(e.Data.Status) {
				continue
			}
			k.mu.Lock()
			if k.active { // ponytail: results kept only while the run counts; foreign runs' commands would otherwise pile up
				k.done[e.Data.ID] = result{time.Now(), e.Data.Status}
				k.settle(e.Data.ID)
			}
			k.mu.Unlock()
		}
		c.Close(websocket.StatusNormalClosure, "")
	}()
	return nil
}

// setLatencies sets the nearest-rank percentiles of ds (which it sorts).
func (r *Report) setLatencies(ds []time.Duration) {
	if len(ds) == 0 {
		return
	}
	slices.Sort(ds)
	at := func(pct int) time.Duration { return ds[max(0, (len(ds)*pct+99)/100-1)] }
	r.P50, r.P95, r.P99, r.Max = at(50), at(95), at(99), ds[len(ds)-1]
}

func (r Report) Markdown() string {
	ms := func(d time.Duration) string { return d.Round(time.Millisecond).String() }
	metric := func(v float64, f string) string {
		if v < 0 {
			return "not measured"
		}
		return fmt.Sprintf(f, v)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# Load test report\n\n| | |\n|---|---|\n")
	fmt.Fprintf(&b, "| Devices | %d (peak connected: %s) |\n", r.Devices, metric(float64(r.Connected), "%.0f"))
	fmt.Fprintf(&b, "| Duration | %s |\n", r.Duration.Round(time.Second))
	fmt.Fprintf(&b, "| Commands | %d sent, %d ok, %d not ok, %d without a result |\n", r.Sent, r.OK, r.NotOK, r.Lost)
	fmt.Fprintf(&b, "| Command latency (REST to ack) | p50 %s, p95 %s, p99 %s, max %s |\n", ms(r.P50), ms(r.P95), ms(r.P99), ms(r.Max))
	fmt.Fprintf(&b, "| Server CPU | %s |\n", metric(r.CPU, "%.2f cores on average"))
	fmt.Fprintf(&b, "| Server memory | %s |\n", metric(r.RSS/(1<<20), "%.0f MiB peak RSS"))
	fmt.Fprintf(&b, "| Telemetry ingested | %s |\n", metric(r.RowsPerSec, "%.0f values/s"))
	return b.String()
}

func Scrape(ctx context.Context, url string) (map[string]float64, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	res, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("scrape %s: %s", url, res.Status)
	}
	m := map[string]float64{}
	sc := bufio.NewScanner(res.Body)
	for sc.Scan() {
		line := sc.Text()
		i := strings.LastIndexByte(line, ' ')
		if line == "" || line[0] == '#' || i < 0 {
			continue
		}
		if v, err := strconv.ParseFloat(line[i+1:], 64); err == nil {
			m[line[:i]] = v
		}
	}
	return m, sc.Err()
}

// sampler keeps the first and last CPU reading and the peaks.
type sampler struct {
	url          string
	log          *slog.Logger
	mu           sync.Mutex
	n            int
	cpu0, cpu1   float64
	rows0, rows1 float64
	t0, t1       time.Time
	rss, conn    float64
}

func (s *sampler) sample(ctx context.Context) {
	if s.url == "" {
		return
	}
	m, err := Scrape(ctx, s.url)
	if err != nil {
		s.log.Warn("loadtest: scrape", "err", err)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now, cpu := time.Now(), m["process_cpu_seconds_total"]
	rows := m["machiotd_telemetry_rows_total"]
	if s.n == 0 {
		s.cpu0, s.rows0, s.t0 = cpu, rows, now
	}
	s.n++
	s.cpu1, s.rows1, s.t1 = cpu, rows, now
	s.rss = max(s.rss, m["process_resident_memory_bytes"])
	s.conn = max(s.conn, m["machiotd_devices_connected"])
}

func (s *sampler) every(ctx context.Context, d time.Duration) {
	t := time.NewTicker(d)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.sample(ctx)
		}
	}
}

func (s *sampler) result() (connected int, cpu, rss, rows float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.n < 2 {
		return -1, -1, -1, -1
	}
	secs := s.t1.Sub(s.t0).Seconds()
	return int(s.conn), (s.cpu1 - s.cpu0) / secs, s.rss, (s.rows1 - s.rows0) / secs
}
