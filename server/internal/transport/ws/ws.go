package ws

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/machiot/machiot/server/internal/devices"
	"github.com/machiot/machiot/server/internal/httpserver"
	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/transport"
)

type Options struct {
	Auth     transport.Authenticator
	Gateway  transport.Gateway
	Codec    msg.Codec
	MaxBytes int
	Fails    *httpserver.Limiter
	Ping     time.Duration
	Log      *slog.Logger
}

type Server struct {
	o   Options
	log *slog.Logger

	mu     sync.Mutex
	conns  map[*session]struct{}
	byDev  map[string]*session
	wg     sync.WaitGroup
	closed bool
}

func New(o Options) *Server {
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.Ping <= 0 {
		o.Ping = 30 * time.Second
	}
	return &Server{o: o, log: o.Log.With("transport", "ws"), conns: map[*session]struct{}{}, byDev: map[string]*session{}}
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	d, ok := transport.AuthenticateHTTP(w, r, s.o.Auth, s.o.Fails, s.log)
	if !ok {
		return
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		httpserver.WriteError(w, http.StatusServiceUnavailable, "unavailable", "server is shutting down")
		return
	}
	s.wg.Add(1)
	s.mu.Unlock()
	defer s.wg.Done()
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	c.SetReadLimit(int64(s.o.MaxBytes))
	ss := &session{dev: d, c: c, codec: s.o.Codec}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		ss.closeSoon(websocket.StatusGoingAway, "server shutting down")
		return
	}
	s.conns[ss] = struct{}{}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.conns, ss)
		if s.byDev[ss.dev.ID] == ss {
			delete(s.byDev, ss.dev.ID)
		}
		s.mu.Unlock()
	}()
	s.serve(r.Context(), ss)
}

func (s *Server) Close() {
	s.mu.Lock()
	s.closed = true
	for ss := range s.conns {
		if ss.closeWhy() != "" {
			continue
		}
		ss.setWhy("server shutting down")
		ss.closeSoon(websocket.StatusGoingAway, "server shutting down")
	}
	s.mu.Unlock()
	s.wg.Wait()
}

func (s *Server) serve(ctx context.Context, ss *session) {
	defer ss.c.CloseNow()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	log := s.log.With("device_id", ss.dev.ID)
	s.mu.Lock()
	err := s.o.Gateway.Connect(ctx, ss)
	if err == nil {
		s.replaceLocked(ss)
	}
	s.mu.Unlock()
	if err != nil {
		ss.c.Close(websocket.StatusPolicyViolation, "refused")
		return
	}
	reason := "closed"
	defer func() { ss.markClosed(); s.o.Gateway.Disconnect(ss, reason) }()
	go s.keepAlive(ctx, ss)
	for {
		typ, b, err := ss.c.Read(ctx)
		if err != nil {
			reason = closeReason(err)
			if why := ss.closeWhy(); why != "" {
				reason = why
			}
			return
		}
		if typ != websocket.MessageText {
			reason = "binary message"
			ss.c.Close(websocket.StatusUnsupportedData, "envelopes are text messages")
			return
		}
		e, err := s.o.Codec.Decode(b)
		if err != nil {
			log.Info("dropped uplink", "err", err)
			continue
		}
		if err := s.o.Gateway.Receive(ctx, ss, e); err != nil {
			reason = "refused: " + err.Error()
			ss.c.Close(websocket.StatusPolicyViolation, "refused")
			return
		}
	}
}

func (s *Server) replaceLocked(ss *session) {
	old := s.byDev[ss.dev.ID]
	s.byDev[ss.dev.ID] = ss
	if old != nil {
		const why = "replaced by a new connection"
		old.setWhy(why)
		old.closeSoon(websocket.StatusPolicyViolation, why)
	}
}

func (s *Server) keepAlive(ctx context.Context, ss *session) {
	t := time.NewTicker(s.o.Ping)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		pctx, cancel := context.WithTimeout(ctx, 2*s.o.Ping)
		err := ss.c.Ping(pctx)
		cancel()
		if err != nil {
			if ctx.Err() == nil {
				ss.setWhy("no pong")
				ss.c.CloseNow()
			}
			return
		}
	}
}

func closeReason(err error) string {
	if st := websocket.CloseStatus(err); st != -1 {
		return fmt.Sprintf("closed by device (%d)", st)
	}
	return "connection lost"
}

type session struct {
	dev   devices.Device
	c     *websocket.Conn
	codec msg.Codec

	mu     sync.Mutex
	closed bool
	why    string
}

func (ss *session) Device() devices.Device { return ss.dev }

func (ss *session) Send(ctx context.Context, e msg.Envelope) error {
	if ss.isClosed() {
		return transport.ErrClosed
	}
	b, err := ss.codec.Encode(e)
	if err != nil {
		return fmt.Errorf("ws: encode: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := ss.c.Write(ctx, websocket.MessageText, b); err != nil {
		return errors.Join(transport.ErrClosed, err)
	}
	return nil
}

func (ss *session) Close(reason string) error {
	ss.setWhy(reason)
	ss.closeSoon(websocket.StatusPolicyViolation, reason)
	return nil
}

func (ss *session) setWhy(reason string) {
	ss.mu.Lock()
	if ss.why == "" {
		ss.why = reason
	}
	ss.mu.Unlock()
}

func (ss *session) closeSoon(code websocket.StatusCode, reason string) {
	go ss.c.Close(code, reason)
	time.AfterFunc(time.Second, func() { ss.c.CloseNow() })
}

func (ss *session) markClosed() { ss.mu.Lock(); ss.closed = true; ss.mu.Unlock() }
func (ss *session) isClosed() bool {
	ss.mu.Lock()
	defer ss.mu.Unlock()
	return ss.closed
}
func (ss *session) closeWhy() string {
	ss.mu.Lock()
	defer ss.mu.Unlock()
	return ss.why
}
