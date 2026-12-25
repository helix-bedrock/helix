package player

import (
	"testing"

	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/mob/golem"
	"github.com/helix-bedrock/world/cube"
)

// TestShelfSignal checks each slot of a shelf has its own bit of the comparator signal.
func TestShelfSignal(t *testing.T) {
	t.Parallel()
	for signal := range int32(1 << shelfSlots) {
		sh := &Shelf{}
		for slot := range sh.items {
			if signal&(1<<slot) != 0 {
				sh.items[slot] = ItemStack{Name: itemname.Stick, Count: 1}
			}
		}
		if got := sh.ComparatorSignal(nil, cube.Pos{}); got != signal {
			t.Errorf("signal %d, want %d", got, signal)
		}
	}
}

// TestStatueSignal checks a copper golem statue gives one more than its pose.
func TestStatueSignal(t *testing.T) {
	t.Parallel()
	for pose, want := range map[int32]int32{-1: 1, 0: 1, golem.Poses - 1: golem.Poses, 100: comparatorTop + 1} {
		if got := (&GolemStatue{state: golem.Statue{Pose: pose}}).ComparatorSignal(nil, cube.Pos{}); got != want {
			t.Errorf("pose %d gives %d, want %d", pose, got, want)
		}
	}
}
