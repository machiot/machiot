// Package msg defines the protocol envelope and codecs. See docs/protocol.md.
package msg

import (
	"encoding/json"
	"errors"
)

// Version is the protocol version this package implements.
const Version = 1

// DefaultMaxBytes is the maximum encoded envelope size (protocol §2).
const DefaultMaxBytes = 4096

// Type is a message type (protocol §3).
type Type string

const (
	TypeHello Type = "hello"
	TypeState Type = "state"
	TypeEvent Type = "event"
	TypeTelem Type = "telem"
	TypeStats Type = "stats"
	TypeCmd   Type = "cmd"
	TypeAck   Type = "ack"
	TypeI2C   Type = "i2c"
)

// Envelope is the transport-independent message wrapper (protocol §2).
type Envelope struct {
	V   int             `json:"v"`
	ID  string          `json:"id"`
	T   Type            `json:"t"`
	TS  int64           `json:"ts"`
	Seq uint64          `json:"seq"`
	Exp int64           `json:"exp,omitempty"`
	B   json.RawMessage `json:"b"`
}

var (
	// ErrTooLarge means the encoded envelope exceeds the size limit.
	ErrTooLarge = errors.New("envelope too large")
	// ErrMalformed means the envelope or a body is not valid.
	ErrMalformed = errors.New("malformed envelope")
)

// Codec converts envelopes to and from wire bytes.
type Codec interface {
	Encode(Envelope) ([]byte, error)
	Decode([]byte) (Envelope, error)
}
