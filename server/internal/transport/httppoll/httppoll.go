package httppoll

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/machiot/machiot/server/internal/devices"
	"github.com/machiot/machiot/server/internal/httpserver"
	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/transport"
)

const maxOutbox = 64

const maxPolls = 2

var (
	errEnded = errors.New("httppoll: session ended")
	errBusy  = errors.New("httppoll: too many polls")
)

type Options struct {
	Auth         transport.Authenticator
	Gateway      transport.Gateway
	Codec        msg.Codec
	MaxBytes     int
	MaxBatch     int
	MaxWait      time.Duration
	OfflineAfter time.Duration
	Fails        *httpserver.Limiter
	Log          *slog.Logger
}

type Server struct {
	o   Options
	log *slog.Logger

	mu     sync.Mutex
	byDev  map[string]*session
	closed bool
	wg     sync.WaitGroup
	stop   chan struct{}
	reaped chan struct{}
}

func New(o Options) *Server {
	if o.Log == nil {
		o.Log = slog.Default()
	}
	s := &Server{o: o, log: o.Log.With("transport", "httppoll"), byDev: map[string]*session{},
		stop: make(chan struct{}), reaped: make(chan struct{})}
	go s.reap()
	return s
}

func (s *Server) Routes() []httpserver.Route {
	return []httpserver.Route{
		{Method: http.MethodPost, Pattern: "/v1/device/messages", Handler: http.HandlerFunc(s.messages)},
		{Method: http.MethodGet, Pattern: "/v1/device/commands", Handler: http.HandlerFunc(s.commands)},
	}
}

func (s *Server) current(deviceID string) *session {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.byDev[deviceID]
}

func (s *Server) isClosed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}

func (s *Server) authenticate(w http.ResponseWriter, r *http.Request) (devices.Device, bool) {
	if s.isClosed() {
		httpserver.WriteError(w, http.StatusServiceUnavailable, "unavailable", "server is shutting down")
		return devices.Device{}, false
	}
	return transport.AuthenticateHTTP(w, r, s.check, s.o.Fails, s.log)
}

// ponytail: valid credentials with no session still cost one DB lookup and
func (s *Server) check(ctx context.Context, id, secret string) (devices.Device, error) {
	if ss := s.current(id); ss != nil && ss.matches(secret) {
		return ss.dev, nil
	}
	return s.o.Auth(ctx, id, secret)
}

func (s *Server) messages(w http.ResponseWriter, r *http.Request) {
	d, ok := s.authenticate(w, r)
	if !ok {
		return
	}
	limit, ok := maxParam(w, r)
	if !ok {
		return
	}
	var raw []json.RawMessage
	if !httpserver.DecodeJSON(w, r, &raw, int64(s.o.MaxBatch*(s.o.MaxBytes+1)+2)) {
		return
	}
	if len(raw) > s.o.MaxBatch {
		httpserver.WriteError(w, http.StatusBadRequest, "too_many_envelopes", "at most max_batch envelopes per request")
		return
	}
	ss := s.current(d.ID)
	for _, b := range raw {
		e, err := s.o.Codec.Decode(b)
		if err != nil {
			s.log.Info("dropped uplink", "device_id", d.ID, "err", err)
			continue
		}
		if e.T == msg.TypeHello {
			_, secret, _ := transport.DeviceCredentials(r)
			if ss = s.open(d, secret); ss == nil {
				httpserver.WriteError(w, http.StatusServiceUnavailable, "unavailable", "server is shutting down")
				return
			}
		}
		if ss == nil || !s.receive(ss, e) {
			break
		}
	}
	if ss == nil {
		httpserver.WriteError(w, http.StatusConflict, "hello_required", "start the session with a hello")
		return
	}
	ss.touch()
	if ss.isEnded() {
		httpserver.WriteError(w, http.StatusConflict, "session_closed", ss.closedReason())
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, s.encode(ss.drain(limit)))
}

func (s *Server) commands(w http.ResponseWriter, r *http.Request) {
	d, ok := s.authenticate(w, r)
	if !ok {
		return
	}
	wait := min(30*time.Second, s.o.MaxWait)
	if q := r.URL.Query().Get("wait"); q != "" {
		n, err := strconv.Atoi(q)
		if err != nil || n < 0 || time.Duration(n)*time.Second > s.o.MaxWait {
			httpserver.WriteError(w, http.StatusBadRequest, "invalid_wait",
				"wait must be whole seconds from 0 to "+strconv.Itoa(int(s.o.MaxWait/time.Second)))
			return
		}
		wait = time.Duration(n) * time.Second
	}
	limit, ok := maxParam(w, r)
	if !ok {
		return
	}
	ss := s.current(d.ID)
	if ss == nil {
		httpserver.WriteError(w, http.StatusConflict, "hello_required", "start the session with a hello")
		return
	}
	out, err := ss.poll(r.Context(), wait, limit)
	switch {
	case errors.Is(err, errBusy):
		httpserver.WriteError(w, http.StatusTooManyRequests, "rate_limited", "at most 2 polls at a time per device")
	case errors.Is(err, errEnded) && s.isClosed():
		httpserver.WriteError(w, http.StatusServiceUnavailable, "unavailable", "server is shutting down")
	case errors.Is(err, errEnded):
		httpserver.WriteError(w, http.StatusConflict, "session_closed", ss.closedReason())
	case err != nil:
	default:
		httpserver.WriteJSON(w, http.StatusOK, s.encode(out))
	}
}

// maxParam reads the optional max query parameter: the most downlinks the device wants in one response, so a device
// with room for one message does not drop the rest. 0 means no limit.
func maxParam(w http.ResponseWriter, r *http.Request) (int, bool) {
	q := r.URL.Query().Get("max")
	if q == "" {
		return 0, true
	}
	n, err := strconv.Atoi(q)
	if err != nil || n < 1 || n > maxOutbox {
		httpserver.WriteError(w, http.StatusBadRequest, "invalid_max", "max must be a whole number from 1 to "+strconv.Itoa(maxOutbox))
		return 0, false
	}
	return n, true
}

func (s *Server) encode(es []msg.Envelope) []json.RawMessage {
	parts := make([]json.RawMessage, 0, len(es))
	for _, e := range es {
		b, err := s.o.Codec.Encode(e)
		if err != nil {
			s.log.Error("encode downlink", "type", e.T, "err", err)
			continue
		}
		parts = append(parts, b)
	}
	return parts
}

func (s *Server) open(d devices.Device, secret string) *session {
	ctx, cancel := context.WithCancel(context.Background())
	ss := &session{srv: s, dev: d, key: sha256.Sum256([]byte(secret)), ctx: ctx, cancel: cancel,
		wake: make(chan struct{}), last: time.Now()}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		cancel()
		return nil
	}
	s.wg.Add(1)
	s.mu.Unlock()
	if err := s.o.Gateway.Connect(ctx, ss); err != nil {
		s.unlink(ss, "refused: "+err.Error())
		s.wg.Done()
		return ss
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		s.end(ss, "server shutting down")
		return nil
	}
	old := s.byDev[d.ID]
	s.byDev[d.ID] = ss
	s.mu.Unlock()
	if old != nil {
		s.end(old, "replaced by a new hello")
	}
	return ss
}

func (s *Server) receive(ss *session, e msg.Envelope) bool {
	ss.recv.Lock()
	if ss.isEnded() {
		ss.recv.Unlock()
		return false
	}
	err := s.o.Gateway.Receive(ss.ctx, ss, e)
	ss.recv.Unlock()
	if err != nil {
		s.end(ss, "refused: "+err.Error())
		return false
	}
	return true
}

func (s *Server) end(ss *session, reason string) {
	if !s.unlink(ss, reason) {
		return
	}
	ss.recv.Lock()
	s.o.Gateway.Disconnect(ss, reason)
	ss.recv.Unlock()
	s.wg.Done()
}

func (s *Server) unlink(ss *session, reason string) bool {
	first := false
	ss.once.Do(func() {
		first = true
		ss.mu.Lock()
		ss.ended = true
		ss.why = reason
		ss.signalLocked()
		ss.mu.Unlock()
		ss.cancel()
		s.mu.Lock()
		if s.byDev[ss.dev.ID] == ss {
			delete(s.byDev, ss.dev.ID)
		}
		s.mu.Unlock()
	})
	return first
}

// ponytail: scans every session each OfflineAfter/3; fine for 10,000 devices.
func (s *Server) reap() {
	defer close(s.reaped)
	t := time.NewTicker(max(s.o.OfflineAfter/3, 10*time.Millisecond))
	defer t.Stop()
	for {
		select {
		case <-s.stop:
			return
		case now := <-t.C:
			for _, ss := range s.idle(now) {
				s.end(ss, "timed out")
			}
		}
	}
}

func (s *Server) idle(now time.Time) []*session {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*session
	for _, ss := range s.byDev {
		ss.mu.Lock()
		if ss.busy == 0 && now.Sub(ss.last) > s.o.OfflineAfter {
			out = append(out, ss)
		}
		ss.mu.Unlock()
	}
	return out
}

func (s *Server) Close() {
	s.mu.Lock()
	first := !s.closed
	s.closed = true
	all := make([]*session, 0, len(s.byDev))
	for _, ss := range s.byDev {
		all = append(all, ss)
	}
	s.mu.Unlock()
	if first {
		close(s.stop)
		<-s.reaped
	}
	for _, ss := range all {
		go s.end(ss, "server shutting down")
	}
	s.wg.Wait()
}

func safeReason(why string) string {
	switch why {
	case "revoked", "timed out", "replaced by a new hello", "server shutting down":
		return why
	}
	if strings.HasPrefix(why, "refused") {
		return "refused"
	}
	return "closed"
}

type session struct {
	srv    *Server
	dev    devices.Device
	key    [32]byte
	ctx    context.Context
	cancel context.CancelFunc
	recv   sync.Mutex
	once   sync.Once

	mu    sync.Mutex
	out   []msg.Envelope
	wake  chan struct{}
	ended bool
	why   string
	last  time.Time
	busy  int
}

func (ss *session) Device() devices.Device { return ss.dev }

func (ss *session) Send(_ context.Context, e msg.Envelope) error {
	ss.mu.Lock()
	defer ss.mu.Unlock()
	if ss.ended {
		return transport.ErrClosed
	}
	if len(ss.out) >= maxOutbox {
		return transport.ErrFull
	}
	ss.out = append(ss.out, e)
	ss.signalLocked()
	return nil
}

func (ss *session) Close(reason string) error {
	go ss.srv.end(ss, reason)
	return nil
}

func (ss *session) matches(secret string) bool {
	h := sha256.Sum256([]byte(secret))
	return subtle.ConstantTimeCompare(h[:], ss.key[:]) == 1
}

func (ss *session) signalLocked() { close(ss.wake); ss.wake = make(chan struct{}) }

func (ss *session) isEnded() bool {
	ss.mu.Lock()
	defer ss.mu.Unlock()
	return ss.ended
}

func (ss *session) closedReason() string {
	ss.mu.Lock()
	defer ss.mu.Unlock()
	return safeReason(ss.why)
}

func (ss *session) touch() {
	ss.mu.Lock()
	defer ss.mu.Unlock()
	ss.last = time.Now()
}

func (ss *session) drain(limit int) []msg.Envelope {
	ss.mu.Lock()
	defer ss.mu.Unlock()
	return ss.takeLocked(limit)
}

// takeLocked removes and returns up to limit queued downlinks (all of them when limit is 0); the rest stay queued.
func (ss *session) takeLocked(limit int) []msg.Envelope {
	if limit <= 0 || limit >= len(ss.out) {
		out := ss.out
		ss.out = nil
		return out
	}
	out := append([]msg.Envelope(nil), ss.out[:limit]...)
	ss.out = append(ss.out[:0], ss.out[limit:]...)
	return out
}

func (ss *session) poll(ctx context.Context, wait time.Duration, limit int) ([]msg.Envelope, error) {
	ss.mu.Lock()
	if ss.busy >= maxPolls {
		ss.mu.Unlock()
		return nil, errBusy
	}
	ss.busy++
	ss.mu.Unlock()
	defer func() {
		ss.mu.Lock()
		ss.busy--
		ss.last = time.Now()
		ss.mu.Unlock()
	}()
	timer := time.NewTimer(wait)
	defer timer.Stop()
	for {
		ss.mu.Lock()
		if len(ss.out) > 0 {
			out := ss.takeLocked(limit)
			ss.mu.Unlock()
			return out, nil
		}
		if ss.ended {
			ss.mu.Unlock()
			return nil, errEnded
		}
		wake := ss.wake
		ss.mu.Unlock()
		select {
		case <-wake:
		case <-timer.C:
			return []msg.Envelope{}, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}
