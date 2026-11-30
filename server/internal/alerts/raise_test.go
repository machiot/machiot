package alerts

import "testing"

func TestRaiseOncePerOpenAlert(t *testing.T) {
	f := setup(t)
	for _, a := range []Alert{
		{DeviceID: f.dev.ID, Kind: KindLoopFault, Subject: "budget", Message: "x"},
		{DeviceID: f.dev.ID, Kind: KindLoopFault, Subject: "budget", Message: "x"},
		{DeviceID: f.dev.ID, Kind: KindLoopInvalid, Message: "y"},
	} {
		if err := f.s.Raise(ctx, f.dev.OrgID, a); err != nil {
			t.Fatal(err)
		}
	}
	if n := len(f.open(t)); n != 2 {
		t.Fatalf("%d open alerts, want 2 (one loop_fault, one loop_invalid)", n)
	}
	if err := (*Service)(nil).Raise(ctx, f.dev.OrgID, Alert{}); err != nil {
		t.Fatalf("nil service: %v", err)
	}
}
