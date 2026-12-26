package container_test

import (
	"testing"

	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/game/container"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/internal/regtest"
)

// nextMove is how many ticks after now the hopper moves.
func nextMove(h *container.Hopper, now int64) int {
	for n := 1; ; n++ {
		if h.Due(now + int64(n)) {
			return n
		}
	}
}

// TestHopperWaits checks how many ticks a hopper lets pass in each case.
func TestHopperWaits(t *testing.T) {
	t.Parallel()
	var h container.Hopper
	if !h.Due(1) || h.Due(1) {
		t.Error("a new hopper moves once in its first tick")
	}
	h.Wait(4)
	if n := nextMove(&h, 1); n != 4 {
		t.Errorf("moved after %d ticks, want 4", n)
	}
	// It ticked at 5: given its first item in that tick it waits the ticks, before its tick one more.
	h.WaitFirst(5, 3)
	if n := nextMove(&h, 5); n != 3 {
		t.Errorf("first item after its tick: %d ticks, want 3", n)
	}
	h.WaitFirst(9, 3)
	if h.Due(9); nextMove(&h, 9) != 3 {
		t.Error("first item before its tick: not one tick more")
	}
	h.Wait(5)
	h.WaitIfReady(2)
	if n := nextMove(&h, 12); n != 5 {
		t.Errorf("a waiting hopper moved after %d ticks, want 5", n)
	}
	h.WaitIfReady(2)
	saved := map[string]any{}
	h.Save(saved)
	var back container.Hopper
	if back.Load(saved); len(saved) != 0 || nextMove(&back, 0) != 2 {
		t.Errorf("saved %v", saved)
	}
}

// TestSlotsEmptyFull checks slots that hold nothing, something and full stacks.
func TestSlotsEmptyFull(t *testing.T) {
	t.Parallel()
	reg := regtest.Vanilla(t)
	full := []item.Stack{some(itemname.Coal, 64), some(itemname.LavaBucket, 1)}
	for i, c := range []struct {
		slots       []item.Stack
		empty, full bool
	}{{make([]item.Stack, 2), true, false}, {full, false, true}, {[]item.Stack{full[0], some(itemname.Coal, 63)}, false, false}, {[]item.Stack{full[0], {}}, false, false}} {
		if e, f := container.SlotsEmpty(c.slots), container.SlotsFull(reg, c.slots); e != c.empty || f != c.full {
			t.Errorf("case %d: empty %v, full %v", i, e, f)
		}
	}
}
