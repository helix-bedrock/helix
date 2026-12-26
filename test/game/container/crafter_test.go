package container_test

import (
	"testing"

	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/game/container"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/world/cube"
)

// TestCrafterSpreads fills a crafter with a slot turned off one item at a time.
func TestCrafterSpreads(t *testing.T) {
	t.Parallel()
	reg := regtest.Vanilla(t)
	var c container.Crafter
	c.Toggle(1)
	slots := make([]item.Stack, container.CrafterSize)
	iron := some(itemname.IronIngot, 1)
	put := func() bool {
		for i := range slots {
			if c.Takes(reg, slots, i, iron) {
				slots[i], _ = container.AddOne(slots[i], iron, iron.MaxStack(reg))
				return true
			}
		}
		return false
	}
	for range container.CrafterSize {
		if !put() {
			t.Fatal("no room")
		}
	}
	for i, want := range []uint8{2, 0, 1, 1, 1, 1, 1, 1, 1} {
		if slots[i].Count != want {
			t.Errorf("slot %d holds %d, want %d", i, slots[i].Count, want)
		}
	}
	n := container.CrafterSize
	for put() {
		n++
	}
	if want := 64 * (container.CrafterSize - 1); n != want {
		t.Errorf("it took %d, want %d", n, want)
	}
	if c.Takes(reg, make([]item.Stack, container.CrafterSize), 1, iron) {
		t.Error("the slot turned off takes an item")
	}
}

// TestCrafterSignal checks the comparator's reading and that the slots turned off are saved.
func TestCrafterSignal(t *testing.T) {
	t.Parallel()
	slots := make([]item.Stack, container.CrafterSize)
	slots[0], slots[4] = some(itemname.Coal, 1), some(itemname.Coal, 64)
	var c container.Crafter
	c.Toggle(8)
	if got := c.Signal(slots); got != 3 {
		t.Errorf("signal %d, want 3", got)
	}
	saved := map[string]any{}
	c.Save(saved)
	var back container.Crafter
	if back.Load(saved); back != c || !back.SlotOff(8) || back.SlotOff(0) || len(saved) != 0 {
		t.Errorf("loaded %b, left %v", back, saved)
	}
	c.Toggle(8)
	for i := range container.CrafterSize {
		c.Toggle(i)
	}
	if got := c.Signal(slots); got != container.CrafterSize {
		t.Errorf("all off: signal %d", got)
	}
}

// TestCrafterOrientation checks that every orientation faces where it says.
func TestCrafterOrientation(t *testing.T) {
	t.Parallel()
	for _, side := range []cube.Face{cube.FaceNorth, cube.FaceSouth, cube.FaceWest, cube.FaceEast} {
		for tilt, want := range map[container.CrafterTilt]cube.Face{container.CrafterLevel: side, container.CrafterDown: cube.FaceDown, container.CrafterUp: cube.FaceUp} {
			if got := container.CrafterFront(container.CrafterOrientation(side, tilt)); got != want {
				t.Errorf("%v tilted %d faces %v", side, tilt, got)
			}
		}
	}
	if got := container.CrafterOrientation(cube.FaceEast, container.CrafterDown); got != statename.ValueDownEast {
		t.Errorf("down to the east is %q", got)
	}
	if got := container.CrafterFront(""); got != cube.FaceDown {
		t.Errorf("no orientation faces %v", got)
	}
}
