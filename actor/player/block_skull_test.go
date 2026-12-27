package player

import (
	"testing"

	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"
)

// TestSkullMouth checks the skull block entity against BDS: the old Rot and MouthMoving
// keys load, the powered flag follows the circuit strength (none keeps it), only a flip is
// reported, and the mouth counts powered ticks only, never going back.
func TestSkullMouth(t *testing.T) {
	s := (&Host{}).putOn(&Server{})
	e := s.loadSkull(map[string]any{skullTypeTag: uint8(5), skullOldRotTag: uint8(4), skullOldMouthTag: uint8(1), skullAnimTag: uint8(0)})
	if e.rotation != 90 || !e.animating || e.skullType != 5 {
		t.Fatalf("loaded %+v, want rotation 90, animating, type 5", *e)
	}
	e = s.loadSkull(map[string]any{nbtkey.Rotation: float32(45), skullMouthTag: int32(7)})
	if e.rotation != 45 || e.animating || e.mouthTicks != 7 {
		t.Fatalf("loaded %+v, want rotation 45, still, 7 mouth ticks", *e)
	}
	steps := []struct {
		strength  int32
		flipped   bool
		animating bool
		ticks     int32
	}{
		{0, false, false, 7},
		{-1, false, false, 7},
		{3, true, true, 8},
		{15, false, true, 9},
		{-1, false, true, 10},
		{0, true, false, 10},
		{1, true, true, 11},
	}
	for i, st := range steps {
		if got := e.power(st.strength); got != st.flipped || e.animating != st.animating || e.mouthTicks != st.ticks {
			t.Fatalf("step %d (strength %d): flipped %v animating %v ticks %d, want %v %v %d",
				i, st.strength, got, e.animating, e.mouthTicks, st.flipped, st.animating, st.ticks)
		}
	}
	saved := e.SaveData(cube.Pos{1, 2, 3})
	if saved[skullAnimTag] != uint8(1) || saved[skullMouthTag] != int32(11) || saved[nbtkey.ID] != nbtkey.BlockEntitySkull {
		t.Fatalf("saved %v", saved)
	}
}
