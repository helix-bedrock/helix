package player_test

import (
	"slices"
	"testing"

	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
)

// TestBundleUseDropsLastSlot uses a bundle in the air as BDS 1.26.70 does with a client
// driving it: each use throws out the stack in the last filled slot, so two uses empty a
// bundle of two stacks, last slot first, and a third does nothing. Creative is no different.
func TestBundleUseDropsLastSlot(t *testing.T) {
	t.Parallel()
	for _, creative := range []bool{false, true} {
		w := playertest.Open(t, player.Start{})
		p := w.Player
		*w.In.Flush = func() {}
		if creative {
			*w.In.GameMode = player.GameModeCreative
		}
		bundle := w.HostIn.WithStored(player.ItemStack{Name: itemname.Bundle, Count: 1}, []player.ItemStack{
			{Name: itemname.Stick, Count: 3}, {}, {Name: itemname.Emerald, Count: 16}, {},
		})
		w.Run(func(*world.Region) { p.Inventory().SetItem(p.HeldSlot(), bundle) })
		// left is what the bundle should hold after each use: the last filled slot goes first.
		left := [][]string{{itemname.Stick, "", "", ""}, {"", "", "", ""}, {"", "", "", ""}}
		for i, want := range left {
			var used bool
			w.Run(func(*world.Region) { used = w.HostIn.Systems().UseItem(p, p.Held()) })
			if used != (i < 2) {
				t.Errorf("creative %v: use %d reported %v", creative, i, used)
			}
			held := p.Held()
			for slot, name := range want {
				if got := held.Stored()[slot].Name; got != name {
					t.Errorf("creative %v: after use %d slot %d holds %q, want %q", creative, i, slot, got, name)
				}
			}
		}
		var dropped []player.ItemStack
		w.WaitTicks(t, 2) // an entity joins its region on the next tick
		w.Run(func(r *world.Region) {
			dropped = dropped[:0]
			for _, e := range r.AppendEntitiesIn(nil, -16, -16, 16, 16) {
				if it, ok := e.Owner().(*player.ItemActor); ok {
					dropped = append(dropped, it.Stack())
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
		held := p.Held()
		if held.Name != itemname.Bundle || slices.ContainsFunc(held.Stored(), func(s player.ItemStack) bool { return !s.Empty() }) || w.HostIn.StoredWeight(held) != 0 {
			t.Errorf("creative %v: bundle left %+v weight %d", creative, held.Stored(), w.HostIn.StoredWeight(held))
		}
	}
}
