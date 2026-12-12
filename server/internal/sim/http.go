package sim

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/machiot/machiot/server/internal/msg"
)

var httpClient = &http.Client{Timeout: 45 * time.Second, Transport: fleetTransport()}

func fleetTransport() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.MaxIdleConnsPerHost = 4096
	return t
}

type httpLink struct {
	s     *Sim
	ctx   context.Context
	up    chan []byte
	need  chan struct{}
	hello chan struct{}
	first error

	gen      atomic.Uint64
	answered atomic.Uint64
}

var (
	errNoSession   = errors.New("sim: session needs a hello")
	errInvalidWait = errors.New("sim: server rejected the poll wait")
)

func (s *Sim) startHTTP() error {
	ctx, cancel := context.WithCancel(context.Background())
	l := &httpLink{s: s, ctx: ctx, up: make(chan []byte, 256), need: make(chan struct{}, 1), hello: make(chan struct{})}
	done := make(chan struct{}, 2)
	s.mu.Lock()
	s.pub = func(_ msg.Type, b []byte) {
		select {
		case l.up <- b:
		default:
			s.log.Warn("uplink queue full, dropped")
		}
	}
	s.mu.Unlock()
	s.stop = func() { cancel(); <-done; <-done }
	l.rehello()
	go func() { l.send(); done <- struct{}{} }()
	go func() { l.poll(); done <- struct{}{} }()
	select {
	case <-l.hello:
		if l.first != nil {
			s.stop()
			return l.first
		}
		return nil
	case <-time.After(10 * time.Second):
		s.stop()
		return errors.New("sim: connect timed out")
	}
}

func (l *httpLink) rehello() {
	l.s.mu.Lock()
	defer l.s.mu.Unlock()
	for len(l.up) > 0 {
		<-l.up
	}
	l.s.seq = 0
	l.gen.Add(1)
	l.s.sendLocked(l.s.hello())
}

func (l *httpLink) send() {
	backoff := time.Second
	for {
		var batch [][]byte
		select {
		case <-l.ctx.Done():
			return
		case <-l.need:
			l.rehello()
			continue
		case b := <-l.up:
			batch = append(batch, b)
		}
		for len(batch) < 16 && len(l.up) > 0 {
			batch = append(batch, <-l.up)
		}
		body := append([]byte("["), bytes.Join(batch, []byte(","))...)
		g := l.gen.Load()
		down, err := l.do("POST", "/messages", append(body, ']'))
		l.report(err)
		switch {
		case errors.Is(err, errNoSession):
			l.rehello()
		case err != nil:
			l.s.log.Warn("send failed, retrying", "err", err, "in", backoff)
			if !l.sleep(backoff) {
				return
			}
			backoff = min(2*backoff, 30*time.Second)
			l.rehello()
		default:
			backoff = time.Second
			l.answered.Store(g)
			l.deliver(down)
		}
	}
}

func (l *httpLink) poll() {
	select {
	case <-l.hello:
	case <-l.ctx.Done():
		return
	}
	backoff := time.Second
	wait := 30
	for l.ctx.Err() == nil {
		g := l.gen.Load()
		if l.answered.Load() != g {
			l.sleep(10 * time.Millisecond)
			continue
		}
		down, err := l.do("GET", fmt.Sprintf("/commands?wait=%d", wait), nil)
		switch {
		case l.ctx.Err() != nil:
			return
		case errors.Is(err, errInvalidWait) && wait > 1:
			wait = max(wait/2, 1)
		case errors.Is(err, errNoSession):
			if l.gen.Load() == g {
				select {
				case l.need <- struct{}{}:
				default:
				}
			}
			l.sleep(time.Second)
		case err != nil:
			l.s.log.Warn("poll failed, retrying", "err", err, "in", backoff)
			l.sleep(backoff)
			backoff = min(2*backoff, 30*time.Second)
		default:
			backoff = time.Second
			l.deliver(down)
		}
	}
}

func (l *httpLink) report(err error) {
	select {
	case <-l.hello:
	default:
		l.first = err
		close(l.hello)
	}
}

func (l *httpLink) deliver(down []json.RawMessage) {
	for _, b := range down {
		l.s.onDownlink(b)
	}
}

func (l *httpLink) sleep(d time.Duration) bool {
	select {
	case <-l.ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

func (l *httpLink) do(method, path string, body []byte) ([]json.RawMessage, error) {
	req, err := http.NewRequestWithContext(l.ctx, method, l.s.o.URL+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Device "+l.s.o.DeviceID+":"+l.s.o.Secret)
	req.Header.Set("Content-Type", "application/json")
	res, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode == http.StatusConflict {
		return nil, errNoSession
	}
	var apiErr struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(b, &apiErr)
	if res.StatusCode == http.StatusBadRequest && apiErr.Code == "invalid_wait" {
		return nil, errInvalidWait
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("sim: %s %s: %d %s", method, path, res.StatusCode, b)
	}
	var down []json.RawMessage
	return down, json.Unmarshal(b, &down)
}
