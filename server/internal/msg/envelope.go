package msg

import (
	"encoding/json"
	"errors"
)

const Version = 1

const DefaultMaxBytes = 4096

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
	ErrTooLarge  = errors.New("envelope too large")
	ErrMalformed = errors.New("malformed envelope")
)

type Codec interface {
	Encode(Envelope) ([]byte, error)
	Decode([]byte) (Envelope, error)
}
