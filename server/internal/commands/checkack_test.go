package commands

import (
	"errors"
	"testing"

	"github.com/machiot/machiot/server/internal/msg"
)

func TestCheckAckI2CReasons(t *testing.T) {
	for _, r := range []msg.Reason{msg.ReasonNack, msg.ReasonBusError} {
		a := msg.Ack{Ref: "x", S: msg.StatusError, R: r, D: []byte(`{"op":0}`)}
		if err := checkAck(a); err != nil {
			t.Errorf("checkAck(error/%s) = %v, want nil", r, err)
		}
	}
	if err := checkAck(msg.Ack{Ref: "x", S: msg.StatusError, R: "jammed"}); err == nil {
		t.Error("checkAck accepted an unknown reason")
	}
}

// nack and bus_error are error reasons (protocol §3.8): with any other status
// the ack is malformed.
func TestCheckAckI2CReasonsNeedError(t *testing.T) {
	for _, s := range []msg.Status{msg.StatusRejected, msg.StatusOK, msg.StatusExpired} {
		for _, r := range []msg.Reason{msg.ReasonNack, msg.ReasonBusError} {
			if err := checkAck(msg.Ack{Ref: "x", S: s, R: r}); !errors.Is(err, ErrInvalid) {
				t.Errorf("checkAck(%s/%s) = %v, want ErrInvalid", s, r, err)
			}
		}
	}
	// The rejection reasons still pass with error as well as rejected.
	for _, s := range []msg.Status{msg.StatusRejected, msg.StatusError} {
		if err := checkAck(msg.Ack{Ref: "x", S: s, R: msg.ReasonInvalid}); err != nil {
			t.Errorf("checkAck(%s/invalid) = %v, want nil", s, err)
		}
	}
}

// A device resends a duplicate ack from its dedupe ring without d once the
// detail buffer has moved on (16b ruling). It must still be a valid ack.
func TestCheckAckWithoutData(t *testing.T) {
	for _, a := range []msg.Ack{
		{Ref: "x", S: msg.StatusOK},
		{Ref: "x", S: msg.StatusError, R: msg.ReasonNack},
		{Ref: "x", S: msg.StatusError, R: msg.ReasonBusError},
	} {
		if err := checkAck(a); err != nil {
			t.Errorf("checkAck(%s/%s, no d) = %v, want nil", a.S, a.R, err)
		}
	}
}

// The loop reasons (protocol §3.8): storage is an error.
func TestCheckAckLoopReasons(t *testing.T) {
	for _, a := range []msg.Ack{
		{Ref: "x", S: msg.StatusError, R: msg.ReasonStorage},
	} {
		if err := checkAck(a); err != nil {
			t.Errorf("checkAck(%s/%s) = %v, want nil", a.S, a.R, err)
		}
	}
	for _, a := range []msg.Ack{
		{Ref: "x", S: msg.StatusRejected, R: msg.ReasonStorage},
		{Ref: "x", S: msg.StatusOK, R: msg.ReasonStorage},
	} {
		if err := checkAck(a); !errors.Is(err, ErrInvalid) {
			t.Errorf("checkAck(%s/%s) = %v, want ErrInvalid", a.S, a.R, err)
		}
	}
}
