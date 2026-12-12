package devicemodel

import (
	"encoding/hex"
	"encoding/json"
	"slices"
	"sort"
	"strings"

	"github.com/machiot/machiot/server/internal/msg"
)

func (d *Device) SetChip(addr int, data []byte) { d.chips[addr] = data }

func (d *Device) I2C() *msg.I2CBus {
	if d.i2c == nil {
		return nil
	}
	b := *d.i2c
	return &b
}

func (d *Device) busUp() bool { return d.prof.I2C != nil && d.i2c != nil && d.i2c.Err == "" }

func (d *Device) onBus(p int) bool { return d.busUp() && (p == d.i2c.SDA || p == d.i2c.SCL) }

type job struct {
	msg.I2CJob
	last int64
	ran  bool
}

func (d *Device) applyI2C(want *msg.I2CBus) {
	d.jobs = nil
	if want == nil {
		d.i2c = nil
		return
	}
	b := msg.I2CBus{SDA: want.SDA, SCL: want.SCL, HZ: want.HZ}
	switch {
	case !d.prof.HasCap("i2c"):
		b.Err = msg.ReasonUnsupported
	case !d.prof.I2C.Allows(b.SDA, b.SCL, b.HZ):
		b.Err = msg.ReasonInvalid
	default:
		delete(d.pins, b.SDA)
		delete(d.pins, b.SCL)
		b.JobsErr = msg.CheckJobs(want.Jobs, d.prof.I2C.MaxXfer)
		if b.JobsErr == "" {
			for _, j := range want.Jobs {
				d.jobs = append(d.jobs, job{I2CJob: j})
			}
		}
	}
	d.i2c = &b
}

func cmdI2CScan(d *Device, raw json.RawMessage) (json.RawMessage, msg.Reason) {
	if !d.busUp() {
		return nil, msg.ReasonUnsupported
	}
	if _, ok := args[struct{}](raw); !ok {
		return nil, msg.ReasonInvalid
	}
	found := []int{}
	for a := range d.chips {
		if a >= msg.I2CAddrMin && a <= msg.I2CAddrMax {
			found = append(found, a)
		}
	}
	sort.Ints(found)
	return mustJSON(map[string][]int{"found": found}), ""
}

func cmdI2CXfer(d *Device, raw json.RawMessage) (json.RawMessage, msg.Reason) {
	if !d.busUp() {
		return nil, msg.ReasonUnsupported
	}
	a, ok := args[msg.I2CXfer](raw)
	if !ok || a.Check(d.prof.I2C.MaxXfer) != nil {
		return nil, msg.ReasonInvalid
	}
	r, ok := d.reads(*a.A, a.Ops)
	if !ok {
		return mustJSON(map[string]int{"op": 0}), msg.ReasonNack
	}
	return mustJSON(map[string][]string{"r": r}), ""
}

func (d *Device) reads(a int, ops []msg.I2COp) ([]string, bool) {
	chip, ok := d.chips[a]
	if !ok {
		return nil, false
	}
	r := []string{}
	for _, op := range ops {
		if op.R == nil {
			continue
		}
		buf := make([]byte, *op.R)
		copy(buf, chip)
		r = append(r, strings.ToUpper(hex.EncodeToString(buf)))
	}
	return r, true
}

// their samples are dropped. ponytail: d ops take no time here; the firmware
func (d *Device) Tick(now int64, connected bool) []msg.I2CSamples {
	var out []msg.I2CSamples
	for i := range d.jobs {
		j := &d.jobs[i]
		if j.ran && now-j.last < int64(j.Every) {
			continue
		}
		j.ran, j.last = true, now
		out = d.push(d.runJob(j.I2CJob, now), out)
	}
	if !connected {
		d.buf = nil
		return nil
	}
	if len(d.buf) > 0 && now-d.buf[0].T >= msg.I2CBatchAgeMs {
		out = d.flush(out)
	}
	return out
}

func (d *Device) runJob(j msg.I2CJob, now int64) msg.I2CSample {
	r, ok := d.reads(j.A, j.Ops)
	if !ok {
		return msg.I2CSample{J: j.J, T: now, E: msg.ReasonNack}
	}
	return msg.I2CSample{J: j.J, T: now, R: r}
}

func (d *Device) push(s msg.I2CSample, out []msg.I2CSamples) []msg.I2CSamples {
	if len(d.buf) > 0 && d.batchBytes(append(slices.Clone(d.buf), s)) > d.maxEnvelope() {
		out = d.flush(out)
	}
	d.buf = append(d.buf, s)
	if len(d.buf) == msg.I2CMaxSamples {
		out = d.flush(out)
	}
	return out
}

func (d *Device) flush(out []msg.I2CSamples) []msg.I2CSamples {
	out = append(out, msg.I2CSamples{S: d.buf})
	d.buf = nil
	return out
}

func (d *Device) batchBytes(s []msg.I2CSample) int {
	return len(mustJSON(msg.I2CSamples{S: s})) + msg.I2CEnvelopeOverhead
}

func (d *Device) maxEnvelope() int {
	if m := d.prof.Limits.MaxEnvelope; m > 0 {
		return m
	}
	return msg.DefaultMaxBytes
}
