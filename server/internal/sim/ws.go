package sim

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/coder/websocket"

	"github.com/machiot/machiot/server/internal/msg"
)

// startWS connects over the WebSocket binding (protocol §7.2) and keeps
// reconnecting until Close. It returns once the first connection is up.
func (s *Sim) startWS() error {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	first := make(chan error, 1)
	s.stop = func() { cancel(); <-done }
	go func() {
		defer close(done)
		backoff := time.Second
		for ctx.Err() == nil {
			up, err := s.wsSession(ctx, first)
			if ctx.Err() != nil {
				return
			}
			if up {
				backoff = time.Second
			}
			s.log.Warn("connection lost, reconnecting", "err", err, "in", backoff)
			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
			}
			backoff = min(2*backoff, 30*time.Second)
		}
	}()
	select {
	case err := <-first:
		if err != nil {
			s.stop()
			return err
		}
		return nil
	case <-time.After(10 * time.Second):
		s.stop()
		return errors.New("sim: connect timed out")
	}
}

// wsSession runs one connection until it ends. up reports whether it got
// past the handshake. The first call reports its dial result on first.
func (s *Sim) wsSession(ctx context.Context, first chan<- error) (up bool, err error) {
	dctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	c, _, err := websocket.Dial(dctx, s.o.URL, &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": {"Device " + s.o.DeviceID + ":" + s.o.Secret}},
	})
	cancel()
	select {
	case first <- err:
	default:
	}
	if err != nil {
		return false, err
	}
	defer c.Close(websocket.StatusNormalClosure, "")
	c.SetReadLimit(msg.DefaultMaxBytes)

	s.mu.Lock()
	s.pub = func(_ msg.Type, b []byte) {
		wctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		if err := c.Write(wctx, websocket.MessageText, b); err != nil {
			if ctx.Err() != nil { // a dropped link: the write raced its teardown
				s.log.Debug("send after link dropped", "err", err)
				return
			}
			s.log.Warn("send", "err", err)
		}
	}
	s.seq = 0
	s.sendLocked(s.hello())
	s.mu.Unlock()
	s.log.Info("connected", "url", s.o.URL)

	for {
		_, b, err := c.Read(ctx) // also answers the server's pings
		if err != nil {
			return true, err
		}
		s.onDownlink(b)
	}
}
