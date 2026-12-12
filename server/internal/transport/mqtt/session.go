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

type session struct {
	b      *Broker
	cl     *mochi.Client
	dev    devices.Device
	ctx    context.Context
	cancel context.CancelFunc
}

func (s *session) Device() devices.Device { return s.dev }

func (s *session) Send(_ context.Context, e msg.Envelope) error {
	s.b.mu.Lock()
	live := s.b.sessions[s.cl] == s
	s.b.mu.Unlock()
	if !live || s.cl.Closed() {
		return transport.ErrClosed
	}
	data, err := s.b.o.Codec.Encode(e)
	if err != nil {
		return fmt.Errorf("mqtt: send: %w", err)
	}
	return s.b.srv.Publish(DownTopic(s.dev.ID), data, false, 1)
}

func (s *session) Close(reason string) error {
	s.cancel()
	s.cl.Stop(errors.New(reason))
	return nil
}
