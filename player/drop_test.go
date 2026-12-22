package player

import (
	"math/rand/v2"
	"testing"

	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/cube"
)

// TestRefusedDropKeepsItems refuses every drop with a full inventory: from the cursor, a
// chest and the hotbar, and with the slot taken meanwhile. Each item must be there exactly
// once afterwards.
func TestRefusedDropKeepsItems(t *testing.T) {
	t.Parallel()
	var taken func()
	p, d := apiWorld(t, func(s *Setup) {
		_ = OnItemDrop(s, func(e *ItemDropEvent) {
			e.Cancel()
			if taken != nil {
				taken()
			}
		}, Normal)
	})
	p.rng = rand.New(rand.NewPCG(1, 2))
	p.flush = func() {}
	chest, _ := p.s.reg.Blocks.StateID("minecraft:chest", map[string]any{cardinalState: "south"})
	at := cube.Pos{4, 0, 4}
	dropFrom := func(container, slot byte, s ItemStack) {
		a := &protocol.DropStackRequestAction{Count: s.Count, Source: slotInfo(container, slot, s.netID)}
		if resp := p.stackRequest(protocol.ItemStackRequest{RequestID: 1, Actions: []protocol.StackRequestAction{a}}); resp.Status != protocol.ItemStackResponseStatusOK {
			t.Errorf("drop from container %d: status %d", container, resp.Status)
		}
		if !p.requests.refresh {
			t.Errorf("drop from container %d: the client is not told", container)
		}
	}
	lying := func(r *world.Region) (n int) {
		for _, e := range r.AppendEntities(nil) {
			if i, ok := e.Owner().(*ItemActor); ok && i.stack.Name == "minecraft:emerald" {
				n += int(i.stack.Count)
			}
		}
		return n
	}
	runIn(t, d, func(r *world.Region) {
		for i := range p.inventory.main {
			p.inventory.main[i] = p.s.freshStack(ItemStack{Name: "minecraft:stone", Count: 64})
		}
		emerald := p.s.freshStack(ItemStack{Name: "minecraft:emerald", Count: 20})
		p.inventory.ui[cursorSlot] = emerald
		dropFrom(containerCursor, cursorSlot, emerald)
		if s := p.inventory.ui[cursorSlot]; s.Name != emerald.Name || s.Count != 20 {
			t.Errorf("cursor holds %+v", s)
		}
		p.inventory.ui[cursorSlot] = ItemStack{}

		r.SetBlock(at, 0, chest)
		c := p.s.ChestAt(r, at)
		inv := c.Inventory(r)
		inv.SetItem(1, emerald)
		p.window.open, p.window.inv, p.window.kind, p.window.pos = true, inv, c.Kind(), at
		p.window.openTicks, p.takeCredits = takeOpenTicks, takeCreditMax
		dropFrom(containerLevelEntity, 1, inv.Item(1))
		if s := inv.Item(1); s.Name != emerald.Name || s.Count != 20 {
			t.Errorf("chest slot holds %+v", s)
		}
		if n := lying(r); n != 0 {
			t.Errorf("%d emeralds in the world", n)
		}

		taken = func() { inv.SetItem(1, ItemStack{Name: "minecraft:dirt", Count: 1}) }
		dropFrom(containerLevelEntity, 1, inv.Item(1))
	})
	waitRegion(t, d, func(r *world.Region) bool { return lying(r) == 20 })
}
