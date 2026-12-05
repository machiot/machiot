package loopfmt

import (
	"errors"
	"testing"
)

func TestSetParam(t *testing.T) {
	m := New([]Node{n(OpParam, 0, 5, Pack16(0, 10)), n(OpConst, 0, 1, 0)})
	for _, c := range []struct {
		i  int
		v  int32
		ok bool
	}{
		{0, 10, true}, {0, 0, true}, {0, 11, false}, {0, -1, false}, {1, 0, false}, {-1, 0, false},
	} {
		err := m.SetParam(c.i, c.v)
		if (err == nil) != c.ok || (err != nil && !errors.Is(err, ErrRange)) {
			t.Errorf("SetParam(%d, %d) = %v", c.i, c.v, err)
		}
	}
	m.Scan(Inputs{})
	if got := m.Slot(0); got != 0 {
		t.Errorf("PARAM slot = %d, want the last accepted value 0", got)
	}
}

func TestSetRemoteRange(t *testing.T) {
	m := New([]Node{n(OpRemote, 0, 0, 0)})
	if err := m.SetRemote(0, 1, true); err != nil {
		t.Fatal(err)
	}
	for _, i := range []int{-1, 1} {
		if err := m.SetRemote(i, 1, true); !errors.Is(err, ErrRange) {
			t.Errorf("SetRemote(%d) = %v, want ErrRange", i, err)
		}
	}
}

// TestEveryOpHasACase runs each opcode after a source node and checks that
// Scan does not panic. Behaviour is checked by the scan vectors.
func TestEveryOpHasACase(t *testing.T) {
	for _, o := range Ops {
		if o.Code >= OpI2cRd { // ponytail: I2C VM cases land in Task 3; drop this skip then
			continue
		}
		src := Node{Op: OpConst, In: none}
		if o.Code == OpRemoteOk {
			src.Op = OpRemote
		}
		nd := Node{Op: o.Code, In: none}
		for k := range o.In {
			nd.In[k] = 0
		}
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("%s: %v", o.Name, r)
				}
			}()
			New([]Node{src, nd}).Scan(Inputs{})
		}()
	}
}
