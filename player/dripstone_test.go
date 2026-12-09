package player

import "testing"

// TestStalagmiteTip checks the blocks a landing counts as a stalagmite's tip: a
// standing tip of pointed dripstone or of an icicle, nothing else.
func TestStalagmiteTip(t *testing.T) {
	s := testPlayer(t).s
	for _, c := range []struct {
		name      string
		hanging   uint8
		thickness string
		want      bool
	}{
		{nameDripstone, 0, "tip", true},
		{nameIcicle, 0, "tip", true},
		{nameIcicle, 1, "tip", false},
		{nameIcicle, 0, "frustum", false},
		{nameDripstone, 0, "base", false},
	} {
		states := map[string]any{"hanging": c.hanging, "dripstone_thickness": c.thickness}
		if c.name == nameIcicle {
			states["attached_bit"] = uint8(0)
		}
		b, ok := s.reg.Blocks.StateID(c.name, states)
		if !ok {
			t.Fatalf("no state %s %v", c.name, states)
		}
		if got := s.isStalagmiteTip(b); got != c.want {
			t.Errorf("%s hanging=%d %s: got %v, want %v", c.name, c.hanging, c.thickness, got, c.want)
		}
	}
}
