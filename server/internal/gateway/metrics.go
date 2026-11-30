package gateway

import (
	"github.com/prometheus/client_golang/prometheus"

	"github.com/machiot/machiot/server/internal/msg"
)

// stats are one Gateway's counters, so tests with several gateways never
// share counts. No label names a device or an organisation.
type stats struct {
	received   *prometheus.CounterVec // by type, within the rate limit
	dropped    *prometheus.CounterVec // by reason
	i2cDropped *prometheus.CounterVec // i2c samples, by reason
}

func newStats() stats {
	return stats{
		received: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "machiotd_device_messages_total", Help: "Device messages within the rate limit, by type.",
		}, []string{"type"}),
		dropped: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "machiotd_device_messages_dropped_total", Help: "Device messages dropped by the gateway, by reason (rate_limited, duplicate).",
		}, []string{"reason"}),
		i2cDropped: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "machiotd_i2c_samples_dropped_total", Help: "I2C stream samples not stored, by reason (unknown_chip, not_streamer, not_streaming, read_error, bad_sample).",
		}, []string{"reason"}),
	}
}

// typeLabel bounds the label values: a device chooses e.T, so unknown
// types share "other".
func typeLabel(t msg.Type) string {
	switch t {
	case msg.TypeHello, msg.TypeState, msg.TypeEvent, msg.TypeAck, msg.TypeTelem, msg.TypeStats, msg.TypeI2C:
		return string(t)
	}
	return "other"
}

// Collectors returns machiotd_devices_connected, machiotd_device_messages_total,
// machiotd_device_messages_dropped_total and machiotd_i2c_samples_dropped_total, in
// that order.
func (g *Gateway) Collectors() []prometheus.Collector {
	connected := prometheus.NewGaugeFunc(prometheus.GaugeOpts{
		Name: "machiotd_devices_connected", Help: "Devices with a current session, on every transport.",
	}, func() float64 {
		g.mu.Lock()
		defer g.mu.Unlock()
		return float64(len(g.conns))
	})
	return []prometheus.Collector{connected, g.stats.received, g.stats.dropped, g.stats.i2cDropped}
}
