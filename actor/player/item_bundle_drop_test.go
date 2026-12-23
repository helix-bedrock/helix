package player

import (
	"math/rand/v2"
	"testing"
	"time"

	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/world"
)

// TestBundleUseDropsLastSlot uses a bundle in the air as BDS 1.26.70 does with a client
// driving it: each use throws out the stack in the last filled slot, so two uses empty a
// bundle of two stacks, last slot first, and a third does nothing. Creative is no different.
func TestBundleUseDropsLastSlot(t *testing.T) {
	t.Parallel()
	for _, creative := range []bool{false, true} {
		p, d := apiWorld(t, func(*Setup) {})
		p.rng = rand.New(rand.NewPCG(1, 2))
		p.flush = func() {}
		if creative {
			p.gameMode = GameModeCreative
		}
		reg := p.s.reg
		bundle := ItemStack{Name: itemname.Bundle, Count: 1}.withStored(reg, []ItemStack{
			{Name: itemname.Stick, Count: 3}, {}, {Name: itemname.Emerald, Count: 16}, {},
		})
		p.inventory.main[p.inventory.held] = bundle
		// left is what the bundle should hold after each use: the last filled slot goes first.
		left := [][]string{{itemname.Stick, "", "", ""}, {"", "", "", ""}, {"", "", "", ""}}
		for i, want := range left {
			var used bool
			runIn(t, d, func(*world.Region) { used = vanillaUseItem(p, p.inventory.Held()) })
			if used != (i < 2) {
				t.Errorf("creative %v: use %d reported %v", creative, i, used)
			}
			held := p.inventory.Held()
			for slot, name := range want {
				if got := held.stored[slot].Name; got != name {
					t.Errorf("creative %v: after use %d slot %d holds %q, want %q", creative, i, slot, got, name)
				}
			}
		}
		var dropped []ItemStack
		// An entity joins its region on the next tick; the region has run by now.
		time.Sleep(100 * time.Millisecond)
		runIn(t, d, func(r *world.Region) {
			dropped = dropped[:0]
			for _, e := range r.AppendEntitiesIn(nil, -16, -16, 16, 16) {
				if it, ok := e.Owner().(*ItemActor); ok {
					dropped = append(dropped, it.stack)
				}
			}
		})
		if len(dropped) != 2 {
			t.Fatalf("creative %v: dropped %+v, want the emeralds then the sticks", creative, dropped)
		}
		names := map[string]uint8{}
		for _, s := range dropped {
			names[s.Name] = s.Count
		}
		if names[itemname.Emerald] != 16 || names[itemname.Stick] != 3 {
			t.Errorf("creative %v: dropped %+v", creative, dropped)
		}
		held := p.inventory.Held()
		if held.Name != itemname.Bundle || !held.storedEmpty() || held.storedWeight != 0 {
			t.Errorf("creative %v: bundle left %+v weight %d", creative, held.stored, held.storedWeight)
		}
	}
}
