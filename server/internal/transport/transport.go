package transport

import (
	"context"
	"errors"

	"github.com/machiot/machiot/server/internal/devices"
	"github.com/machiot/machiot/server/internal/msg"
)

var ErrClosed = errors.New("transport: session closed")

var ErrFull = errors.New("transport: outbox full, message dropped")

type Session interface {
	Device() devices.Device
	Send(ctx context.Context, e msg.Envelope) error
	Close(reason string) error
}

type Gateway interface {
	Connect(ctx context.Context, s Session) error
	Receive(ctx context.Context, s Session, e msg.Envelope) error
	Disconnect(s Session, reason string)
}
