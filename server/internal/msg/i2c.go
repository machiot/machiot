package msg

import (
	"encoding/hex"
	"errors"
	"fmt"
)

// I²C limits (protocol §4), checked by the server and the device.
const (
	I2CAddrMin = 0x08
	I2CAddrMax = 0x77
	I2CMaxOps  = 16
	I2CMaxXfer = 255 // bytes per op on any board; a profile's max_xfer is 1-255
	I2CMaxRead = 512 // read bytes per command, so the ack fits a 2048-byte envelope
)

// I2COp is one i2c.xfer or job step: exactly one of W (hex bytes), R (byte
// count) or, in jobs only, D (a wait in ms).
type I2COp struct {
	W *string `json:"w,omitempty"`
	R *int    `json:"r,omitempty"`
	D *int    `json:"d,omitempty"`
}

// UnmarshalJSON decodes with case-sensitive keys (protocol §2).
func (o *I2COp) UnmarshalJSON(raw []byte) error {
	type plain I2COp
	return StrictUnmarshal(raw, (*plain)(o))
}

// I2CXfer is the arguments of i2c.xfer.
type I2CXfer struct {
	A   *int    `json:"a"`
	Ops []I2COp `json:"ops"`
}

// Check applies the protocol §4 rules for a board whose ops carry at most
// maxXfer bytes. The error names the rule and, for an op, its index.
func (x I2CXfer) Check(maxXfer int) error {
	if x.A == nil || *x.A < I2CAddrMin || *x.A > I2CAddrMax {
		return errors.New("address a must be 8-119 (0x08-0x77)")
	}
	if len(x.Ops) < 1 || len(x.Ops) > I2CMaxOps {
		return fmt.Errorf("ops must hold 1-%d steps", I2CMaxOps)
	}
	read := 0
	for i, op := range x.Ops {
		switch {
		case op.D != nil:
			return fmt.Errorf("op %d: d is only valid in jobs", i)
		case (op.W == nil) == (op.R == nil):
			return fmt.Errorf("op %d needs exactly one of w and r", i)
		case op.W != nil:
			if b, err := hex.DecodeString(*op.W); err != nil || len(b) < 1 || len(b) > maxXfer {
				return fmt.Errorf("op %d: w must be 1-%d bytes as hex", i, maxXfer)
			}
		case *op.R < 1 || *op.R > maxXfer:
			return fmt.Errorf("op %d: r must be 1-%d", i, maxXfer)
		default:
			read += *op.R
		}
	}
	if read > I2CMaxRead {
		return fmt.Errorf("ops read %d bytes, more than %d", read, I2CMaxRead)
	}
	return nil
}

// I²C job limits (protocol §3.2), checked by the server and the device.
const (
	I2CMaxJobs          = 4
	I2CEveryMin         = 100   // ms
	I2CEveryMax         = 60000 // ms
	I2CMaxJobRead       = 16    // read bytes per job
	I2CMaxJobWait       = 50    // ms of d per job
	I2CJobWriteBytes    = 128   // decoded w bytes of all jobs together (the device's shared pool)
	I2CMaxRunsPerSec    = 10    // job runs per board
	I2CMaxSamples       = 16    // samples per i2c message (protocol §3.9)
	I2CBatchAgeMs       = 1000  // an i2c message goes out when its oldest sample is this old
	I2CEnvelopeOverhead = 128   // bytes counted for the envelope around an i2c body
)

// Why a device refused desired.i2c.jobs, reported as jobs_err (protocol §3.2).
const (
	ReasonTooManyJobs Reason = "too_many_jobs"
	ReasonBadPeriod   Reason = "bad_period"
	ReasonBadOp       Reason = "bad_op"
	ReasonTooManyOps  Reason = "too_many_ops"
	ReasonReadTooBig  Reason = "read_too_big"
	ReasonWaitTooLong Reason = "wait_too_long"
	ReasonRateTooHigh Reason = "rate_too_high"
)

// I2CJob is a read job the device runs every Every ms against address A
// (protocol §3.2). J is the job id the samples carry.
type I2CJob struct {
	J     int     `json:"j"`
	A     int     `json:"a"`
	Every int     `json:"every"`
	Ops   []I2COp `json:"ops"`
}

// UnmarshalJSON decodes with case-sensitive keys (protocol §2).
func (j *I2CJob) UnmarshalJSON(raw []byte) error {
	type plain I2CJob
	return StrictUnmarshal(raw, (*plain)(j))
}

// CheckJobs applies the job limits for a board whose ops carry at most maxXfer
// bytes. It returns "" when the list passes, else the first broken rule (a w op past the shared write pool is bad_op at that op): the
// job count, then each job in order, then the total rate. The rate is summed
// in milli-runs per second in integers, so every implementation agrees.
func CheckJobs(jobs []I2CJob, maxXfer int) Reason {
	if len(jobs) > I2CMaxJobs {
		return ReasonTooManyJobs
	}
	rate, used := 0, 0
	for _, j := range jobs {
		if r := j.check(maxXfer, &used); r != "" {
			return r
		}
		rate += 1_000_000 / j.Every
	}
	if rate > I2CMaxRunsPerSec*1000 {
		return ReasonRateTooHigh
	}
	return ""
}

// check tests one job: j and a, every, the op count, each op in order (an op's
// own d over 50 or r over 16 fails there), then the total waits and reads.
func (j I2CJob) check(maxXfer int, used *int) Reason {
	switch {
	case j.J < 0 || j.J > 255, j.A < I2CAddrMin || j.A > I2CAddrMax:
		return ReasonBadOp
	case j.Every < I2CEveryMin || j.Every > I2CEveryMax:
		return ReasonBadPeriod
	case len(j.Ops) > I2CMaxOps:
		return ReasonTooManyOps
	case len(j.Ops) == 0:
		return ReasonBadOp
	}
	read, wait := 0, 0
	for _, op := range j.Ops {
		n := 0
		for _, set := range []bool{op.W != nil, op.R != nil, op.D != nil} {
			if set {
				n++
			}
		}
		switch {
		case n != 1:
			return ReasonBadOp
		case op.W != nil:
			b, err := hex.DecodeString(*op.W)
			if err != nil || len(b) < 1 || len(b) > maxXfer || *used+len(b) > I2CJobWriteBytes {
				return ReasonBadOp
			}
			*used += len(b)
		case op.R != nil:
			if *op.R < 1 {
				return ReasonBadOp
			}
			if *op.R > I2CMaxJobRead {
				return ReasonReadTooBig
			}
			read += *op.R
		default:
			if *op.D < 1 {
				return ReasonBadOp
			}
			if *op.D > I2CMaxJobWait {
				return ReasonWaitTooLong
			}
			wait += *op.D
		}
	}
	if wait > I2CMaxJobWait {
		return ReasonWaitTooLong
	}
	if read > I2CMaxJobRead {
		return ReasonReadTooBig
	}
	return ""
}

// I2CSample is one job run in an i2c message (protocol §3.9): R holds one
// uppercase hex string per read op (absent if the job reads nothing), or E
// says why the run failed (nack or bus_error).
type I2CSample struct {
	J int      `json:"j"`
	T int64    `json:"t"` // Unix ms
	R []string `json:"r,omitempty"`
	E Reason   `json:"e,omitempty"`
}

// UnmarshalJSON decodes with case-sensitive keys (protocol §2).
func (s *I2CSample) UnmarshalJSON(raw []byte) error {
	type plain I2CSample
	return StrictUnmarshal(raw, (*plain)(s))
}

// I2CSamples is the body of an i2c message: samples in time order.
type I2CSamples struct {
	S []I2CSample `json:"s"`
}
