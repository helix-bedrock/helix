package player_test

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/block/copper"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// TestCopperChestAges changes a copper chest's stage and wax: the block's name follows and
// the chest keeps its items.
func TestCopperChestAges(t *testing.T) {
	t.Parallel()
	w, y := playertest.OpenLine(t, blockname.Stone, nil)
	blocks := w.Blocks
	chest, ok := blocks.Block(blockname.CopperChest)
	if !ok {
		t.Fatal("no copper chest")
	}
	at := cube.Pos{8, y + 1, 8}
	var fail string
	w.Run(func(r *world.Region) {
		r.SetBlock(at, 0, chest)
		c := w.Host.ChestAt(r, at)
		if c == nil {
			fail = "no chest"
			return
		}
		c.Inventory(r).SetItem(0, player.ItemStack{Name: itemname.Stick, Count: 5})
		for _, step := range []struct {
			to   copper.Info
			name string
		}{
			{copper.Info{Family: "copper_chest", Stage: 1}, blockname.ExposedCopperChest},
			{copper.Info{Family: "copper_chest", Stage: 1, Waxed: true}, blockname.WaxedExposedCopperChest},
			{copper.Info{Family: "copper_chest"}, blockname.CopperChest},
		} {
			b, _ := r.Block(at, 0)
			if !w.Host.SetCopper(r, at, b, step.to) {
				fail = "no change to " + step.name
				return
			}
			b, _ = r.Block(at, 0)
			if blocks.Name(b) != step.name {
				fail = "became " + blocks.Name(b) + ", want " + step.name
				return
			}
			if c := w.Host.ChestAt(r, at); c == nil || c.Inventory(r).Item(0).Count != 5 {
				fail = "the chest lost its items as " + step.name
				return
			}
		}
		full, _ := blocks.Block(blockname.CopperBlock)
		if in, ok := w.HostIn.Coppers().Of(full); !ok || in.Family != "copper" || in.Stage != 0 || in.Waxed {
			fail = "the copper block is not read as fresh copper"
		}
		if name := w.HostIn.Coppers().Name(copper.Info{Family: "copper", Waxed: true}); name != blockname.WaxedCopper {
			fail = "waxed copper is named " + name
		}
		if _, ok := w.HostIn.Coppers().Of(blocks.Air()); ok {
			fail = "air is copper"
		}
	})
	if fail != "" {
		t.Fatal(fail)
	}
}
