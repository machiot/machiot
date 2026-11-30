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

// httpClient bounds each request: a poll waits at most 30 s on the server.
// The idle pool is sized for a fleet of devices sharing one server.
var httpClient = &http.Client{Timeout: 45 * time.Second, Transport: fleetTransport()}

func fleetTransport() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.MaxIdleConnsPerHost = 4096
	return t
}

// httpLink is the HTTP polling binding (protocol §7.3). Uplinks are queued
// by pub and posted by one sender; one poller long-polls for downlinks.
type httpLink struct {
	s     *Sim
	ctx   context.Context
	up    chan []byte
	need  chan struct{} // poller saw 409: the sender starts a new session
	hello chan struct{} // closed after the first POST answers
	first error         // that POST's error, if any

	// gen counts hellos queued by rehello; answered is the gen of the last
	// POST that succeeded. The poller waits while they differ (a hello is in
	// flight), and treats a 409 as a lost session only if gen is unchanged
	// since its poll began: a hello of ours replaced the session otherwise.
	gen      atomic.Uint64
	answered atomic.Uint64
}

var (
	errNoSession   = errors.New("sim: session needs a hello")
	errInvalidWait = errors.New("sim: server rejected the poll wait")
)

// startHTTP posts the hello and then runs the sender and the poller until
// Close. It returns once the first POST is answered.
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

// rehello starts a new session: drop what is queued, then send hello first.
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
			l.rehello() // the batch is lost; start over as a device would after link loss
		default:
			backoff = time.Second
			l.answered.Store(g)
			l.deliver(down)
		}
	}
}

func (l *httpLink) poll() {
	select { // poll only once a session exists
	case <-l.hello:
	case <-l.ctx.Done():
		return
	}
	backoff := time.Second
	wait := 30 // seconds; halved while the server's max_wait is smaller
	for l.ctx.Err() == nil {
		g := l.gen.Load()
		if l.answered.Load() != g { // a hello is in flight; let it land first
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
			if l.gen.Load() == g { // no hello since this poll began: the server closed it
				select { // the sender owns hello; wake it once, then retry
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

// report records the first POST's result for startHTTP. Only the sender calls it.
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
