package telemetry

import (
	"context"
	"time"

	"github.com/machiot/machiot/server/internal/live"
	"github.com/machiot/machiot/server/internal/msg"
)

// MaxStatsTasks is how many of a stats message's tasks are stored. The
// firmware's task table holds 16, so a device cannot fill its key cap with
// sys.task.* keys.
const MaxStatsTasks = 16

// IngestStats stores one stats message of deviceID, sent at ts, as sys.*
// telemetry and publishes it as live.TypeStats. A nil *Service stores
// nothing.
func (s *Service) IngestStats(ctx context.Context, orgID, deviceID string, ts time.Time, st msg.Stats) error {
	if s == nil {
		return nil
	}
	return s.put(ctx, orgID, deviceID, ts, statsValues(st), live.TypeStats)
}

// statsValues flattens st into sys.* keys (docs/firmware/task-manager.md).
func statsValues(st msg.Stats) map[string]float64 {
	v := map[string]float64{}
	for _, t := range st.Tasks[:min(len(st.Tasks), MaxStatsTasks)] {
		p := "sys.task." + t.N + "."
		if t.N == "" || !ValidKey(p+"ovr") { // the longest suffix is 3 characters
			continue
		}
		v[p+"c"], v[p+"avg"], v[p+"max"] = float64(t.C), float64(t.Avg), float64(t.Max)
		v[p+"ovr"], v[p+"jit"], v[p+"per"] = float64(t.Ovr), float64(t.Jit), float64(t.Per)
	}
	if l := st.Loop; l != nil {
		v["sys.loop.min"], v["sys.loop.avg"], v["sys.loop.max"], v["sys.loop.cpu"] = float64(l.Min), float64(l.Avg), float64(l.Max), float64(l.CPU)
		if l.CPU0 != nil {
			v["sys.loop.cpu0"] = float64(*l.CPU0)
		}
		if l.CPU1 != nil {
			v["sys.loop.cpu1"] = float64(*l.CPU1)
		}
	}
	if m := st.Mem; m != nil {
		v["sys.mem.free"], v["sys.mem.min"], v["sys.mem.blk"] = float64(m.Free), float64(m.Min), float64(m.Blk)
		if m.Stack > 0 { // ESP32 only; 0 means not sent
			v["sys.mem.stack"] = float64(m.Stack)
		}
	}
	if n := st.Net; n != nil {
		v["sys.net.rtt"], v["sys.net.clat"], v["sys.net.q"], v["sys.net.rc"] = float64(n.RTT), float64(n.CLat), float64(n.Q), float64(n.RC)
		if n.RSSI != 0 { // 0 means not sent
			v["sys.net.rssi"] = float64(n.RSSI)
		}
	}
	if h := st.Health; h != nil {
		v["sys.health.up"], v["sys.health.wdn"], v["sys.health.asr"] = float64(h.Up), float64(h.WDN), float64(h.ASR)
	}
	return v
}
