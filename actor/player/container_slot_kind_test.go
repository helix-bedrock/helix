package player

import (
	"testing"

	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/cube"
)

// plainSlotNames are the containers a client can name a plain slot of an open window by.
var plainSlotNames = []byte{containerLevelEntity, protocol.ContainerCrafterLevelEntity, protocol.ContainerShulkerBox, protocol.ContainerBarrel}

// TestSlotRulesFollowWindow names the slots of open containers by each container ID: the
// rules must be those of the open window, whatever the name.
func TestSlotRulesFollowWindow(t *testing.T) {
	t.Parallel()
	p, d := apiWorld(t, func(*Setup) {})
	p.flush = func() {}
	at := cube.Pos{4, 0, 4}
	const ok = protocol.ItemStackResponseStatusOK
	open := func(r *world.Region, name string) *Chest {
		setNamed(t, p, r, at, name, nil)
		c := p.s.chestAt(r, at)
		p.window.open, p.window.inv, p.window.kind, p.window.pos = true, c.Inventory(r), c.Kind(), at
		return c
	}
	move := func(from, to protocol.StackRequestSlotInfo) uint8 {
		a := &protocol.PlaceStackRequestAction{}
		a.Count, a.Source, a.Destination = 1, from, to
		return p.stackRequest(protocol.ItemStackRequest{RequestID: 1, Actions: []protocol.StackRequestAction{a}}).Status
	}
	runIn(t, d, func(r *world.Region) {
		iron := p.s.freshStack(ItemStack{Name: "minecraft:iron_ingot", Count: 8})
		c := open(r, "minecraft:crafter")
		c.crafter.Toggle(1)
		for _, name := range plainSlotNames {
			p.inventory.ui[cursorSlot] = iron
			if s := move(slotInfo(containerCursor, cursorSlot, iron.NetID), slotInfo(name, 1, 0)); s == ok || !c.items[1].Empty() {
				t.Errorf("crafter slot turned off, named by container %d: status %d", name, s)
			}
		}
		if s := move(slotInfo(containerCursor, cursorSlot, iron.NetID), slotInfo(protocol.ContainerCrafterLevelEntity, 0, 0)); s != ok {
			t.Errorf("crafter slot that is on: status %d", s)
		}
		for _, block := range []string{"minecraft:chest", "minecraft:barrel"} {
			c = open(r, block)
			for _, name := range plainSlotNames {
				c.Inventory(r).SetItem(0, iron)
				take := func() uint8 {
					p.inventory.ui[cursorSlot] = ItemStack{}
					return move(slotInfo(name, 0, c.items[0].NetID), slotInfo(containerCursor, cursorSlot, 0))
				}
				p.window.openTicks, p.takeCredits = 0, takeCreditMax
				if s := take(); s == ok {
					t.Errorf("%s slot named by container %d: taken as the window opened", block, name)
				}
				p.window.openTicks = takeOpenTicks
				if s := take(); (s == ok) != (name != protocol.ContainerBarrel || block == "minecraft:barrel") {
					t.Errorf("%s slot named by container %d: status %d", block, name, s)
				}
			}
		}
	})
}
