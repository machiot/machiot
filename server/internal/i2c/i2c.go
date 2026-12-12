package i2c

import "github.com/machiot/machiot/server/internal/msg"

type Settings struct {
	Range int
}

type Streamer interface {
	Job(addr int, s Settings) []msg.I2COp
	Decode(addr int, s Settings, reads [][]byte) (map[string]float64, error)
}
