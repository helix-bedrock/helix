package player

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// TestCopperGolem builds a copper golem from a pumpkin on a copper block: the block turns
// into a copper chest, and the golem carries what is in it to a chest near by.
func TestCopperGolem(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, "minecraft:stone", nil)
	p.s.setUpMobs()
	blocks := p.s.reg.Blocks
	copper, ok1 := blocks.Block("minecraft:copper_block")
	pumpkin, ok2 := blocks.Block(blockname.CarvedPumpkin)
	chest, ok3 := blocks.Block("minecraft:chest")
	if !ok1 || !ok2 || !ok3 {
		t.Fatal("no blocks")
	}
	body, head, dest := cube.Pos{8, y + 1, 8}, cube.Pos{8, y + 2, 8}, cube.Pos{12, y + 1, 8}
	var fail string
	onRegion(d, func(r *world.Region) {
		r.SetBlock(body, 0, copper)
		r.SetBlock(head, 0, pumpkin)
		r.SetBlock(dest, 0, chest)
		p.s.buildGolem(r, head)
		b, _ := r.Block(body, 0)
		if name := blocks.Name(b); name != "minecraft:copper_chest" {
			fail = "the copper block became " + name
			return
		}
		c := p.s.chestAt(r, body)
		if c == nil {
			fail = "no chest block entity"
			return
		}
		c.Inventory(r).SetItem(3, ItemStack{Name: "minecraft:cobblestone", Count: 40})
	})
	if fail != "" {
		t.Fatal(fail)
	}
	n, moved := 0, 0
	waitRegion(t, d, func(r *world.Region) bool {
		n++
		if c := p.s.chestAt(r, dest); c != nil {
			moved = 0
			for _, st := range c.Inventory(r).Items() {
				moved += int(st.Count)
			}
		}
		return moved >= 32 || n > 900
	})
	if moved < 32 {
		var left int
		onRegion(d, func(r *world.Region) {
			if c := p.s.chestAt(r, body); c != nil {
				left = int(c.Inventory(r).Item(3).Count)
			}
		})
		t.Fatalf("the golem moved %d items in %d ticks, %d left in the copper chest", moved, n, left)
	}
}
