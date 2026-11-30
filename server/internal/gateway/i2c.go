package gateway

import (
	"context"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/machiot/machiot/server/internal/alerts"
	"github.com/machiot/machiot/server/internal/devices"
	"github.com/machiot/machiot/server/internal/i2c"
	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/pins"
	"github.com/machiot/machiot/server/internal/telemetry"
)

// i2cSamples stores the decoded samples of one i2c message, sent at ts, at
// their own times. A sample that is not stored counts
// in machiotd_i2c_samples_dropped_total. Failed reads raise one i2c_read alert
// per chip.
func (g *Gateway) i2cSamples(ctx context.Context, d devices.Device, ts time.Time, body msg.I2CSamples) error {
	list, err := g.o.Pins.ListAttached(ctx, d.OrgID, d.ID)
	if err != nil {
		return err
	}
	chips := make(map[int]pins.Attached, len(list)) // j is the chip address (pins.streamJobs)
	for _, a := range list {
		chips[a.Addr] = a
	}
	drop := func(reason string) { g.stats.i2cDropped.WithLabelValues(reason).Inc() }
	var out []telemetry.Sample
	failed := map[int]int{}     // address → failed samples
	why := map[int]msg.Reason{} // address → the first failure's reason
	for _, x := range body.S {
		a, ok := chips[x.J]
		st := pins.Streamers[a.Driver]
		switch {
		case !ok:
			drop("unknown_chip")
		case st == nil:
			drop("not_streamer")
		case a.StreamMS == nil:
			drop("not_streaming")
		case x.E != "":
			drop("read_error")
			if failed[a.Addr] == 0 {
				why[a.Addr] = x.E
			}
			failed[a.Addr]++
		default:
			// ponytail: decoded at the range stored now, so samples read before
			// a range change (at most one batch, about 1 s) are mis-scaled. A
			// job version in j is the upgrade.
			vals, err := decode(st, a, x.R)
			if err != nil {
				drop("bad_sample")
				continue
			}
			out = append(out, telemetry.Sample{T: time.UnixMilli(x.T), Values: vals})
		}
	}
	if err := g.o.Telemetry.IngestAt(ctx, d.OrgID, d.ID, ts, out); err != nil {
		return err
	}
	for addr, n := range failed {
		a := alerts.Alert{DeviceID: d.ID, Kind: alerts.KindI2CRead, Subject: fmt.Sprintf("0x%02X", addr), Value: float64(n),
			Message: fmt.Sprintf("%s 0x%02X: %s", strings.ToUpper(chips[addr].Driver), addr, why[addr])}
		if err := g.o.Alerts.Raise(ctx, d.OrgID, a); err != nil {
			return err
		}
	}
	return nil
}

// decode turns a sample's hex reads into values with the chip's settings.
func decode(st i2c.Streamer, a pins.Attached, hexes []string) (map[string]float64, error) {
	reads := make([][]byte, len(hexes))
	for i, h := range hexes {
		b, err := hex.DecodeString(h)
		if err != nil {
			return nil, err
		}
		reads[i] = b
	}
	return st.Decode(a.Addr, i2c.Settings{Range: a.Range}, reads)
}
