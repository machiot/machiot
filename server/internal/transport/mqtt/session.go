package mqtt

import (
	"context"
	"errors"
	"fmt"

	mochi "github.com/mochi-mqtt/server/v2"

	"github.com/machiot/machiot/server/internal/devices"
	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/transport"
)

// session is one device connection (transport.Session).
type session struct {
	b      *Broker
	cl     *mochi.Client
	dev    devices.Device
	ctx    context.Context // ends with the connection
	cancel context.CancelFunc
}

func (s *session) Device() devices.Device { return s.dev }

// Send publishes e at QoS 1 on the device's down topic. A device that has not
// subscribed yet misses it; commands are re-sent from Postgres on reconnect.
func (s *session) Send(_ context.Context, e msg.Envelope) error {
	s.b.mu.Lock()
	live := s.b.sessions[s.cl] == s
	s.b.mu.Unlock()
	if !live || s.cl.Closed() { // not live: gone, or replaced by a newer connection
		return transport.ErrClosed
	}
	data, err := s.b.o.Codec.Encode(e)
	if err != nil {
		return fmt.Errorf("mqtt: send: %w", err)
	}
	return s.b.srv.Publish(DownTopic(s.dev.ID), data, false, 1)
}

func (s *session) Close(reason string) error {
	s.cancel() // frees a Receive blocked on the session context
	s.cl.Stop(errors.New(reason))
	return nil
}
