package player_test

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// TestCopperGolem builds a copper golem from a pumpkin on a copper block: the block turns
// into a copper chest, and the golem carries what is in it to a chest near by.
func TestCopperGolem(t *testing.T) {
	t.Parallel()
	w, y := playertest.OpenLine(t, blockname.Stone, nil)
	w.HostIn.SetUpMobs()
	copper, ok1 := w.Blocks.Block(blockname.CopperBlock)
	pumpkin, ok2 := w.Blocks.Block(blockname.CarvedPumpkin)
	chest, ok3 := w.Blocks.Block(blockname.Chest)
	if !ok1 || !ok2 || !ok3 {
		t.Fatal("no blocks")
	}
	body, head, dest := cube.Pos{8, y + 1, 8}, cube.Pos{8, y + 2, 8}, cube.Pos{12, y + 1, 8}
	var fail string
	w.Run(func(r *world.Region) {
		r.SetBlock(body, 0, copper)
		r.SetBlock(head, 0, pumpkin)
		r.SetBlock(dest, 0, chest)
		w.HostIn.BuildGolem(r, head)
		b, _ := r.Block(body, 0)
		if name := w.Blocks.Name(b); name != blockname.CopperChest {
			fail = "the copper block became " + name
			return
		}
		c := w.Host.ChestAt(r, body)
		if c == nil {
			fail = "no chest block entity"
			return
		}
		c.Inventory(r).SetItem(3, player.ItemStack{Name: blockname.Cobblestone, Count: 40})
	})
	if fail != "" {
		t.Fatal(fail)
	}
	n, moved := 0, 0
	w.Wait(t, func(r *world.Region) bool {
		n++
		if c := w.Host.ChestAt(r, dest); c != nil {
			moved = 0
			for _, st := range c.Inventory(r).Items() {
				moved += int(st.Count)
			}
		}
		return moved >= 32 || n > 900
	})
	if moved < 32 {
		var left int
		w.Run(func(r *world.Region) {
			if c := w.Host.ChestAt(r, body); c != nil {
				left = int(c.Inventory(r).Item(3).Count)
			}
		})
		t.Fatalf("the golem moved %d items in %d ticks, %d left in the copper chest", moved, n, left)
	}
}
