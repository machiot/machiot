package msg

import (
	"encoding/hex"
	"errors"
	"fmt"
)

const (
	I2CAddrMin = 0x08
	I2CAddrMax = 0x77
	I2CMaxOps  = 16
	I2CMaxXfer = 255
	I2CMaxRead = 512
)

type I2COp struct {
	W *string `json:"w,omitempty"`
	R *int    `json:"r,omitempty"`
	D *int    `json:"d,omitempty"`
}

func (o *I2COp) UnmarshalJSON(raw []byte) error {
	type plain I2COp
	return StrictUnmarshal(raw, (*plain)(o))
}

type I2CXfer struct {
	A   *int    `json:"a"`
	Ops []I2COp `json:"ops"`
}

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

const (
	I2CMaxJobs          = 4
	I2CEveryMin         = 100
	I2CEveryMax         = 60000
	I2CMaxJobRead       = 16
	I2CMaxJobWait       = 50
	I2CJobWriteBytes    = 128
	I2CMaxRunsPerSec    = 10
	I2CMaxSamples       = 16
	I2CBatchAgeMs       = 1000
	I2CEnvelopeOverhead = 128
)

const (
	ReasonTooManyJobs Reason = "too_many_jobs"
	ReasonBadPeriod   Reason = "bad_period"
	ReasonBadOp       Reason = "bad_op"
	ReasonTooManyOps  Reason = "too_many_ops"
	ReasonReadTooBig  Reason = "read_too_big"
	ReasonWaitTooLong Reason = "wait_too_long"
	ReasonRateTooHigh Reason = "rate_too_high"
)

type I2CJob struct {
	J     int     `json:"j"`
	A     int     `json:"a"`
	Every int     `json:"every"`
	Ops   []I2COp `json:"ops"`
}

func (j *I2CJob) UnmarshalJSON(raw []byte) error {
	type plain I2CJob
	return StrictUnmarshal(raw, (*plain)(j))
}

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

type I2CSample struct {
	J int      `json:"j"`
	T int64    `json:"t"`
	R []string `json:"r,omitempty"`
	E Reason   `json:"e,omitempty"`
}

func (s *I2CSample) UnmarshalJSON(raw []byte) error {
	type plain I2CSample
	return StrictUnmarshal(raw, (*plain)(s))
}

type I2CSamples struct {
	S []I2CSample `json:"s"`
}
