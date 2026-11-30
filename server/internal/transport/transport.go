// Package transport is the contract between device transports and the gateway
// (docs/extending/adding-a-transport.md). Each transport adapter implements
// Session; the gateway implements Gateway.
package transport

import (
	"context"
	"errors"

	"github.com/machiot/machiot/server/internal/devices"
	"github.com/machiot/machiot/server/internal/msg"
)

// ErrClosed is returned by Send once the connection is gone.
var ErrClosed = errors.New("transport: session closed")

// Session is one authenticated device connection.
type Session interface {
	// Device is the device as authenticated when it connected.
	Device() devices.Device
	// Send encodes e and delivers it downlink.
	Send(ctx context.Context, e msg.Envelope) error
	// Close drops the connection (for example on revocation). The adapter then
	// calls Gateway.Disconnect for this session.
	Close(reason string) error
}

// Gateway receives device traffic from the transports.
//
// For one Session the adapter calls Connect once, then Receive serially, one
// envelope at a time, then Disconnect exactly once if Connect returned nil.
// Sessions run concurrently. When a device reconnects, its new session's
// Connect may come before or after the old session's Disconnect.
type Gateway interface {
	// Connect registers s. An error closes the connection; Disconnect is not called.
	Connect(ctx context.Context, s Session) error
	// Receive handles one uplink envelope. An error closes the connection.
	Receive(ctx context.Context, s Session, e msg.Envelope) error
	// Disconnect reports that s is gone: a clean disconnect, a lost link
	// (the cases MQTT Last Will covers), Close, or server shutdown.
	Disconnect(s Session, reason string)
}
