package player

import (
	"math"
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix/world"
)

// TestTakeWhileHopperPulls checks a take that names a stack as the client saw it before a hopper
// took from it, with the stack IDs running over their largest number: what is still there is
// given, more than that is refused, and the hopper's moves use up no IDs but for new stacks.
func TestTakeWhileHopperPulls(t *testing.T) {
	const stack = 64
	for _, start := range []int32{0, math.MaxInt32 - 1} {
		p, d := machineWorldOf(t, func(*Setup) {})
		freeze(d)
		p.s.stackIDs.StartAfter(start)
		at := cube.Pos{4, 3, 4}
		request := int32(1)
		var id int32
		take := func(c *Chest, r *world.Region, count byte) uint8 {
			request -= 2
			a := &protocol.TakeStackRequestAction{}
			a.Count, a.Source, a.Destination = count, slotInfo(containerLevelEntity, 0, id), slotInfo(containerCombined, 9, 0)
			p.window.open, p.window.inv, p.window.kind, p.window.pos = true, c.Inventory(r), c.Kind(), at
			p.window.openTicks, p.takeCredits = takeOpenTicks, takeCreditMax
			return p.stackRequest(protocol.ItemStackRequest{RequestID: request, Actions: []protocol.StackRequestAction{a}}).Status
		}
		onRegion(d, func(r *world.Region) {
			setNamed(t, p, r, at, blockname.Chest, nil)
			setNamed(t, p, r, at.Side(cube.FaceDown), blockname.Hopper, nil)
			c := p.s.ChestAt(r, at)
			c.Inventory(r).SetItem(0, ItemStack{Name: itemname.Emerald, Count: stack})
			c.Inventory(r).SetItem(1, ItemStack{Name: itemname.Diamond, Count: stack})
			id = c.Inventory(r).Item(0).NetID
		})
		before := p.s.stackIDs.Last()
		waitTicks(t, d, 80)
		onRegion(d, func(r *world.Region) {
			c := p.s.ChestAt(r, at)
			left := c.Inventory(r).Item(0)
			if left.Count >= stack-2 || left.NetID != id {
				t.Fatalf("from %d: %d left with ID %d, was %d with %d", start, left.Count, left.NetID, stack, id)
			}
			if spent := p.s.stackIDs.Last() - before; spent != 1 {
				t.Errorf("from %d: %d IDs spent on %d items moved into one slot", start, spent, stack-left.Count)
			}
			if s := take(c, r, stack); s == protocol.ItemStackResponseStatusOK {
				t.Errorf("from %d: %d taken of %d", start, stack, left.Count)
			}
			if s := take(c, r, left.Count); s != protocol.ItemStackResponseStatusOK || p.inventory.main[9].Count != left.Count {
				t.Errorf("from %d: take of the %d left: status %d, holds %d", start, left.Count, s, p.inventory.main[9].Count)
			}
			if below := c.Inventory(r).Item(1); below.NetID <= 0 {
				t.Errorf("from %d: ID %d", start, below.NetID)
			}
		})
	}
}
