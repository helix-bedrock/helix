package player

import (
	"testing"

	"github.com/helix-bedrock/helix/block/copper"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// TestCopperChestAges changes a copper chest's stage and wax: the block's name follows and
// the chest keeps its items.
func TestCopperChestAges(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, "minecraft:stone", nil)
	blocks := p.s.reg.Blocks
	chest, ok := blocks.Block("minecraft:copper_chest")
	if !ok || p.s.coppers == nil {
		t.Skip("no copper chest")
	}
	at := cube.Pos{8, y + 1, 8}
	var fail string
	onRegion(d, func(r *world.Region) {
		r.SetBlock(at, 0, chest)
		c := p.s.chestAt(r, at)
		if c == nil {
			fail = "no chest"
			return
		}
		c.Inventory(r).SetItem(0, ItemStack{Name: "minecraft:stick", Count: 5})
		for _, step := range []struct {
			to   copper.Info
			name string
		}{
			{copper.Info{Family: "copper_chest", Stage: 1}, "minecraft:exposed_copper_chest"},
			{copper.Info{Family: "copper_chest", Stage: 1, Waxed: true}, "minecraft:waxed_exposed_copper_chest"},
			{copper.Info{Family: "copper_chest"}, "minecraft:copper_chest"},
		} {
			b, _ := r.Block(at, 0)
			if !p.s.SetCopper(r, at, b, step.to) {
				fail = "no change to " + step.name
				return
			}
			b, _ = r.Block(at, 0)
			if blocks.Name(b) != step.name {
				fail = "became " + blocks.Name(b) + ", want " + step.name
				return
			}
			if c := p.s.chestAt(r, at); c == nil || c.Inventory(r).Item(0).Count != 5 {
				fail = "the chest lost its items as " + step.name
				return
			}
		}
		full, _ := blocks.Block("minecraft:copper_block")
		if in, ok := p.s.coppers.Of(full); !ok || in.Family != "copper" || in.Stage != 0 || in.Waxed {
			fail = "the copper block is not read as fresh copper"
		}
		if name := p.s.coppers.Name(copper.Info{Family: "copper", Waxed: true}); name != "minecraft:waxed_copper" {
			fail = "waxed copper is named " + name
		}
		if _, ok := p.s.coppers.Of(blocks.Air()); ok {
			fail = "air is copper"
		}
	})
	if fail != "" {
		t.Fatal(fail)
	}
}
