// Package i2c holds what the I²C chip drivers share.
// The drivers live in its sub-packages.
package i2c

import "github.com/machiot/machiot/server/internal/msg"

// Settings are an attached chip's stream settings.
type Settings struct {
	Range int // the ADS1115 PGA code, 0-5
}

// Streamer is a driver whose chip the board can read on a timer.
type Streamer interface {
	// Job is the ops of one sample.
	Job(addr int, s Settings) []msg.I2COp
	// Decode turns one sample's reads (one per r op, in op order) into
	// telemetry values by key.
	Decode(addr int, s Settings, reads [][]byte) (map[string]float64, error)
}
