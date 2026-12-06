// Package ws is the WebSocket device transport (protocol §7.2): one text
// message per envelope, authenticated by an Authorization: Device header.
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

// Options configures the adapter.
type Options struct {
	Auth     transport.Authenticator
	Gateway  transport.Gateway
	Codec    msg.Codec
	MaxBytes int                 // largest message read; larger ones close the connection (1009)
	Fails    *httpserver.Limiter // failed authentications per client IP; nil = unlimited
	Ping     time.Duration       // ping interval; 0 = 30 s
	Log      *slog.Logger
}

// Server accepts device WebSocket connections. It is an http.Handler.
type Server struct {
	o   Options
	log *slog.Logger

	mu     sync.Mutex
	conns  map[*session]struct{}
	byDev  map[string]*session // device ID -> its newest connection
	wg     sync.WaitGroup      // one per ServeHTTP that got past the closed check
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
	// Devices send no Origin header, so the default same-origin check never
	// refuses them; it still refuses a browser page on another site.
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return // Accept has written the reply
	}
	c.SetReadLimit(int64(s.o.MaxBytes))
	ss := &session{dev: d, c: c, codec: s.o.Codec}
	s.mu.Lock()
	if s.closed { // Close began while the upgrade was in flight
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

// Close ends every connection with 1001 and waits until each one's Disconnect
// has returned. Later upgrades are refused with 503. It is idempotent. The
// HTTP server does not track upgraded connections, so the module calls this
// on stop.
func (s *Server) Close() {
	s.mu.Lock()
	s.closed = true
	for ss := range s.conns {
		if ss.closeWhy() != "" {
			continue // already closing (replaced, revoked) with its own code
		}
		ss.setWhy("server shutting down")
		ss.closeSoon(websocket.StatusGoingAway, "server shutting down")
	}
	s.mu.Unlock()
	s.wg.Wait()
}

// serve runs one connection until it ends.
func (s *Server) serve(ctx context.Context, ss *session) {
	defer ss.c.CloseNow()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	log := s.log.With("device_id", ss.dev.ID)
	// Connect and the byDev swap share one lock so the gateway and this map
	// agree on which connection is newest.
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
			if why := ss.closeWhy(); why != "" { // Close asked for this end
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

// replaceLocked makes ss the device's connection and closes the one it
// replaces, which would otherwise stay open until its next uplink. Caller holds s.mu.
func (s *Server) replaceLocked(ss *session) {
	old := s.byDev[ss.dev.ID]
	s.byDev[ss.dev.ID] = ss
	if old != nil {
		const why = "replaced by a new connection"
		old.setWhy(why)
		old.closeSoon(websocket.StatusPolicyViolation, why)
	}
}

// keepAlive pings the device every Ping interval. A ping not answered within
// two intervals ends the connection, with reason "no pong".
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
			if ctx.Err() == nil { // serve has not finished, so the device is at fault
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

// session is one connected device. coder/websocket allows concurrent
// writes, so Send needs no lock of its own.
type session struct {
	dev   devices.Device
	c     *websocket.Conn
	codec msg.Codec

	mu     sync.Mutex
	closed bool
	why    string // reason given to Close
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
		return errors.Join(transport.ErrClosed, err) // a failed write ends the connection
	}
	return nil
}

// Close ends the connection with 1008 and reason (for example "revoked"). It
// returns at once; the serve loop then calls Gateway.Disconnect with reason.
func (ss *session) Close(reason string) error {
	ss.setWhy(reason)
	ss.closeSoon(websocket.StatusPolicyViolation, reason)
	return nil
}

// setWhy records the reason for the close. The first reason wins, so a
// shutdown or revoke is not overwritten by a later "no pong".
func (ss *session) setWhy(reason string) {
	ss.mu.Lock()
	if ss.why == "" {
		ss.why = reason
	}
	ss.mu.Unlock()
}

// closeSoon starts the close handshake in the background and hard-closes the
// socket after a second, so a peer that never answers cannot hold the caller.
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
