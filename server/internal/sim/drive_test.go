package sim

import (
	"testing"
	"time"
)

func TestParseDrive(t *testing.T) {
	got, err := ParseDrive("4=2s,5=500ms")
	if err != nil || len(got) != 2 || got[4] != 2*time.Second || got[5] != 500*time.Millisecond {
		t.Fatalf("got %v, %v", got, err)
	}
	if got, err := ParseDrive(""); err != nil || len(got) != 0 {
		t.Fatalf("empty: %v, %v", got, err)
	}
	for _, bad := range []string{"4", "x=1s", "4=fast", "4=0s", "-1=1s"} {
		if _, err := ParseDrive(bad); err == nil {
			t.Errorf("%q parsed", bad)
		}
	}
}
