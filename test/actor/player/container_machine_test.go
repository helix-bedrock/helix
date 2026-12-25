package player_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// hopperTicks is longer than a hopper waits between two moves, with some to spare.
const hopperTicks = 12

func TestHopperMovesChestToChest(t *testing.T) {
	t.Parallel()
	w := playertest.Open(t, player.Start{Machines: true})
	top, mid, low := cube.Pos{1, 70, 1}, cube.Pos{1, 69, 1}, cube.Pos{1, 68, 1}
	w.Run(func(r *world.Region) {
		w.Set(t, r, top, blockname.Chest, nil)
		w.Set(t, r, mid, blockname.Hopper, map[string]any{statename.FacingDirection: int32(0)})
		w.Set(t, r, low, blockname.Chest, nil)
		if !w.Host.ChestAt(r, top).Inventory(r).SetItem(3, player.ItemStack{Name: itemname.Emerald, Count: 2}) {
			t.Fatal("no slot")
		}
	})
	w.Wait(t, func(r *world.Region) bool {
		c := w.Host.ChestAt(r, low)
		return c != nil && c.Inventory(r).Item(0).Count == 2 && w.Host.ChestAt(r, top).Inventory(r).Item(3).Empty()
	})
}

func TestHopperCollectsItemsAbove(t *testing.T) {
	t.Parallel()
	w := playertest.Open(t, player.Start{Machines: true})
	at := cube.Pos{1, 69, 1}
	var c *player.Chest
	w.Run(func(r *world.Region) {
		w.Set(t, r, at, blockname.Hopper, nil)
		c = w.Host.ChestAt(r, at)
	})
	// One with a name tag, as -testcmds gives every dropped item, is still just an item.
	i := w.Drop(player.ItemStack{Name: itemname.Emerald, Count: 3}, mgl32.Vec3{1.5, 70, 1.5}, mgl32.Vec3{})
	w.Run(func(*world.Region) { i.SetView(func(*player.Player, *player.ItemView) {}) })
	w.Wait(t, func(r *world.Region) bool { return c.Inventory(r).Item(0).Count == 3 })
}

// An item on a slab or stair above a hopper is in reach of it.
func TestHopperCollectsOnPartBlockAbove(t *testing.T) {
	t.Parallel()
	for _, name := range []string{blockname.SmoothStoneSlab, blockname.OakStairs} {
		t.Run(name, func(t *testing.T) {
			w := playertest.Open(t, player.Start{Machines: true})
			at := cube.Pos{1, 69, 1}
			var c *player.Chest
			w.Run(func(r *world.Region) {
				w.Set(t, r, at, blockname.Hopper, nil)
				w.Set(t, r, at.Side(cube.FaceUp), name, nil)
				c = w.Host.ChestAt(r, at)
			})
			// From above the box, over the low half of the stair: its default rises to the east.
			w.Drop(player.ItemStack{Name: itemname.Emerald, Count: 2}, mgl32.Vec3{1.25, 71.4, 1.5}, mgl32.Vec3{})
			w.Wait(t, func(r *world.Region) bool { return c.Inventory(r).Item(0).Count == 2 })
		})
	}
}

// An item resting on a full block above a hopper is just out of reach of it.
func TestHopperLeavesItemOnFullBlockAbove(t *testing.T) {
	t.Parallel()
	w := playertest.Open(t, player.Start{Machines: true})
	at := cube.Pos{1, 69, 1}
	var c *player.Chest
	w.Run(func(r *world.Region) {
		w.Set(t, r, at, blockname.Hopper, nil)
		w.Set(t, r, at.Side(cube.FaceUp), blockname.Stone, nil)
		c = w.Host.ChestAt(r, at)
	})
	i := w.Drop(player.ItemStack{Name: itemname.Emerald, Count: 2}, mgl32.Vec3{1.5, 71.4, 1.5}, mgl32.Vec3{})
	w.Wait(t, func(*world.Region) bool { return playertest.Item(i).Resting() })
	w.WaitTicks(t, hopperTicks)
	w.Run(func(r *world.Region) {
		if !c.Inventory(r).Item(0).Empty() {
			t.Error("the hopper took an item through a full block")
		}
	})
}

// An item whose center is in the next chunk stays out of a hopper at the chunk's edge, even
// while its box overlaps the hopper's, as BDS: only the hopper's own chunk is searched.
func TestHopperLeavesItemInNextChunk(t *testing.T) {
	t.Parallel()
	w := playertest.Open(t, player.Start{Machines: true})
	ticket := w.Dim.KeepLoaded(world.Chunks(mcdb.ChunkPos{1, 0}), true)
	t.Cleanup(ticket.Release)
	// The next chunk is in the hopper's region once it is loaded beside it.
	w.Wait(t, func(r *world.Region) bool { _, ok := r.Block(cube.Pos{16, 69, 1}, 0); return ok })
	at := cube.Pos{15, 69, 1}
	var c *player.Chest
	w.Run(func(r *world.Region) {
		w.Set(t, r, at, blockname.Hopper, nil)
		w.Set(t, r, cube.Pos{16, 69, 1}, blockname.Stone, nil)
		c = w.Host.ChestAt(r, at)
	})
	i := w.Drop(player.ItemStack{Name: itemname.Emerald, Count: 2}, mgl32.Vec3{16.05, 70.3, 1.5}, mgl32.Vec3{})
	w.Wait(t, func(r *world.Region) bool { return playertest.Item(i).Resting() || !c.Inventory(r).Item(0).Empty() })
	w.WaitTicks(t, hopperTicks)
	w.Run(func(r *world.Region) {
		if !c.Inventory(r).Item(0).Empty() {
			t.Error("the hopper took an item from the next chunk")
		}
	})
}

func TestHopperTurnedOffHolds(t *testing.T) {
	t.Parallel()
	w := playertest.Open(t, player.Start{Machines: true})
	mid, low := cube.Pos{1, 69, 1}, cube.Pos{1, 68, 1}
	w.Run(func(r *world.Region) {
		w.Set(t, r, mid, blockname.Hopper, map[string]any{statename.FacingDirection: int32(0), statename.ToggleBit: uint8(1)})
		w.Set(t, r, low, blockname.Chest, nil)
		w.Host.ChestAt(r, mid).Inventory(r).SetItem(0, player.ItemStack{Name: itemname.Emerald, Count: 1})
	})
	w.WaitTicks(t, hopperTicks)
	w.Run(func(r *world.Region) {
		if !w.Host.ChestAt(r, low).Inventory(r).Item(0).Empty() {
			t.Error("hopper with power moved an item")
		}
	})
}

func TestHopperSaves(t *testing.T) {
	t.Parallel()
	w := playertest.Open(t, player.Start{Machines: true})
	at := cube.Pos{1, 69, 1}
	w.Run(func(r *world.Region) {
		w.Set(t, r, at, blockname.Hopper, nil)
		c := w.Host.ChestAt(r, at)
		c.Inventory(r).SetItem(4, player.ItemStack{Name: itemname.Emerald, Count: 3})
		saved := c.SaveData(at)
		if saved["id"] != "Hopper" {
			t.Errorf("id %v", saved["id"])
		}
		be, ok := w.Dim.BlockEntityMaker().Load(at, saved)
		if !ok {
			t.Fatal("did not load")
		}
		back, ok := be.(*player.Chest)
		if !ok || back.Inventory(r).Item(4).Count != 3 {
			t.Errorf("came back as %+v", be)
		}
		if n := back.Inventory(r).Size(); n != 5 {
			t.Errorf("size %d", n)
		}
	})
}

func TestDispenserThrowsOneItem(t *testing.T) {
	t.Parallel()
	w := playertest.Open(t, player.Start{Machines: true})
	at := cube.Pos{1, 69, 1}
	w.Run(func(r *world.Region) {
		w.Set(t, r, at, blockname.Dispenser, map[string]any{statename.FacingDirection: int32(5)})
		c := w.Host.ChestAt(r, at)
		c.Inventory(r).SetItem(2, player.ItemStack{Name: itemname.Emerald, Count: 2})
		block, _ := r.Block(at, 0)
		w.Host.Dispense(r, at, block)
		if n := c.Inventory(r).Item(2).Count; n != 1 {
			t.Errorf("%d left", n)
		}
	})
}

func TestDispenserPoursAndFillsBuckets(t *testing.T) {
	t.Parallel()
	w := playertest.Open(t, player.Start{Machines: true})
	at, front := cube.Pos{1, 69, 1}, cube.Pos{2, 69, 1}
	w.Run(func(r *world.Region) {
		w.Set(t, r, at, blockname.Dispenser, map[string]any{statename.FacingDirection: int32(5)})
		c := w.Host.ChestAt(r, at)
		c.Inventory(r).SetItem(0, player.ItemStack{Name: itemname.WaterBucket, Count: 1})
		block, _ := r.Block(at, 0)
		w.Host.Dispense(r, at, block)
		b, _ := r.Block(front, 0)
		if got := w.Blocks.Name(b); got != blockname.Water {
			t.Errorf("front is %s", got)
		}
		if got := c.Inventory(r).Item(0); got.Name != itemname.Bucket || got.Count != 1 {
			t.Errorf("after pouring the dispenser holds %+v", got)
		}
		w.Host.Dispense(r, at, block)
		b, _ = r.Block(front, 0)
		if got := w.Blocks.Name(b); got == blockname.Water {
			t.Error("the empty bucket left the water")
		}
		if got := c.Inventory(r).Item(0); got.Name != itemname.WaterBucket || got.Count != 1 {
			t.Errorf("after filling the dispenser holds %+v", got)
		}
	})
}

// TestDispenserPlacesPowderSnow fires a powder snow bucket into air: the snow goes in front and
// an empty bucket stays; an empty bucket then takes the snow back.
func TestDispenserPlacesPowderSnow(t *testing.T) {
	t.Parallel()
	w := playertest.Open(t, player.Start{Machines: true})
	at, front := cube.Pos{1, 69, 1}, cube.Pos{2, 69, 1}
	w.Run(func(r *world.Region) {
		w.Set(t, r, at, blockname.Dispenser, map[string]any{statename.FacingDirection: int32(5)})
		c := w.Host.ChestAt(r, at)
		c.Inventory(r).SetItem(0, player.ItemStack{Name: itemname.PowderSnowBucket, Count: 1})
		block, _ := r.Block(at, 0)
		w.Host.Dispense(r, at, block)
		b, _ := r.Block(front, 0)
		if got := w.Blocks.Name(b); got != blockname.PowderSnow {
			t.Errorf("front is %s", got)
		}
		if got := c.Inventory(r).Item(0); got.Name != itemname.Bucket || got.Count != 1 {
			t.Errorf("after placing the dispenser holds %+v", got)
		}
		w.Host.Dispense(r, at, block)
		if got := c.Inventory(r).Item(0); got.Name != itemname.PowderSnowBucket {
			t.Errorf("after taking the snow back the dispenser holds %+v", got)
		}
	})
}

func TestDispenserThrowsBucketItCannotPour(t *testing.T) {
	t.Parallel()
	w := playertest.Open(t, player.Start{Machines: true})
	at, front := cube.Pos{1, 69, 1}, cube.Pos{2, 69, 1}
	w.Run(func(r *world.Region) {
		w.Set(t, r, at, blockname.Dispenser, map[string]any{statename.FacingDirection: int32(5)})
		w.Set(t, r, front, blockname.Stone, nil)
		c := w.Host.ChestAt(r, at)
		c.Inventory(r).SetItem(0, player.ItemStack{Name: itemname.WaterBucket, Count: 1})
		block, _ := r.Block(at, 0)
		w.Host.Dispense(r, at, block)
		if got := c.Inventory(r).Item(0); !got.Empty() {
			t.Errorf("the dispenser still holds %+v", got)
		}
		b, _ := r.Block(front, 0)
		if got := w.Blocks.Name(b); got != blockname.Stone {
			t.Errorf("front is %s", got)
		}
	})
}

func TestDropperFillsContainerInFront(t *testing.T) {
	t.Parallel()
	w := playertest.Open(t, player.Start{Machines: true})
	at, front := cube.Pos{1, 69, 1}, cube.Pos{2, 69, 1}
	w.Run(func(r *world.Region) {
		w.Set(t, r, at, blockname.Dropper, map[string]any{statename.FacingDirection: int32(5)})
		w.Set(t, r, front, blockname.Chest, nil)
		c := w.Host.ChestAt(r, at)
		c.Inventory(r).SetItem(0, player.ItemStack{Name: itemname.Emerald, Count: 2})
		block, _ := r.Block(at, 0)
		w.Host.Dispense(r, at, block)
		if n := w.Host.ChestAt(r, front).Inventory(r).Item(0).Count; n != 1 {
			t.Errorf("chest got %d", n)
		}
		if n := c.Inventory(r).Item(0).Count; n != 1 {
			t.Errorf("%d left", n)
		}
	})
}

// TestPowderSnowIntoBubbleColumn pours powder snow into a bubble column, from a dispenser and
// as a player's bucket places it: as in BDS the column stays on layer 0 and the snow takes
// the water's place in the second layer. A plain water source is replaced by the snow.
func TestPowderSnowIntoBubbleColumn(t *testing.T) {
	t.Parallel()
	w := playertest.Open(t, player.Start{Machines: true})
	at, front := cube.Pos{1, 69, 1}, cube.Pos{2, 69, 1}
	blocks := w.Blocks
	name := func(r *world.Region, pos cube.Pos, layer uint8) string {
		b, _ := r.Block(pos, layer)
		return blocks.Name(b)
	}
	column := func(r *world.Region, pos cube.Pos) {
		water, _ := blocks.Block(blockname.Water)
		r.SetBlock(pos, 0, water)
		w.Set(t, r, pos, blockname.BubbleColumn, nil)
	}
	w.Run(func(r *world.Region) {
		w.Set(t, r, at, blockname.Dispenser, map[string]any{statename.FacingDirection: int32(5)})
		column(r, front)
		if got := name(r, front, 1); got != blockname.Water {
			t.Fatalf("column holds %s", got)
		}
		c := w.Host.ChestAt(r, at)
		c.Inventory(r).SetItem(0, player.ItemStack{Name: itemname.PowderSnowBucket, Count: 1})
		block, _ := r.Block(at, 0)
		w.Host.Dispense(r, at, block)
		if a, b := name(r, front, 0), name(r, front, 1); a != blockname.BubbleColumn || b != blockname.PowderSnow {
			t.Errorf("dispensed into a column: layers %s, %s", a, b)
		}

		snow, _ := blocks.Block(blockname.PowderSnow)
		cell := cube.Pos{4, 69, 4}
		column(r, cell)
		target, _ := r.Block(cell, 0)
		if !w.HostIn.PourPowderSnow(w.Player, r, cell, target, snow) {
			t.Fatal("a bucket may not pour powder snow into a column")
		}
		if a, b := name(r, cell, 0), name(r, cell, 1); a != blockname.BubbleColumn || b != blockname.PowderSnow {
			t.Errorf("poured into a column: layers %s, %s", a, b)
		}

		water, _ := blocks.Block(blockname.Water)
		pool := cube.Pos{6, 69, 6}
		r.SetBlock(pool, 0, water)
		target, _ = r.Block(pool, 0)
		if !w.HostIn.PourPowderSnow(w.Player, r, pool, target, snow) {
			t.Fatal("a bucket may not pour powder snow into water")
		}
		if a, b := name(r, pool, 0), name(r, pool, 1); a != blockname.PowderSnow || b != blockname.Air {
			t.Errorf("poured into water: layers %s, %s", a, b)
		}
	})
}

// TestItemPushedOffStairStep checks an item dropped into the lower half of a stair, as a
// dispenser facing down drops it: BDS 1.26.70 moves it off the step onto the slab top,
// to the low side, instead of letting it fall through (measured on BDS).
func TestItemPushedOffStairStep(t *testing.T) {
	t.Parallel()
	w := playertest.Open(t, player.Start{Machines: true})
	at := cube.Pos{1, 69, 1}
	for _, c := range []struct {
		weirdo int32
		wantX  float32
	}{{1, 1.625}, {0, 1.375}} {
		w.Run(func(r *world.Region) {
			w.Set(t, r, at, blockname.StoneStairs, map[string]any{statename.WeirdoDirection: c.weirdo, statename.UpsideDownBit: uint8(0)})
			got, pushed := w.HostIn.Shapes().Depenetrate(r, mgl32.Vec3{1.5, 69.6, 1.5}, player.ItemHalfSize)
			if !pushed[0] || !pushed[1] || mgl32.Abs(got[0]-c.wantX) > 1e-4 || mgl32.Abs(got[1]-69.625) > 1e-4 || got[2] != 1.5 {
				t.Errorf("weirdo %d: at %v, pushed %v", c.weirdo, got, pushed)
			}
		})
	}
}

// TestDispenserBottles checks what a dispenser does with bottles: a glass bottle fills from still
// water, a water bottle turns dirt into mud, the changed bottle stays inside, and any other
// potion is thrown out.
func TestDispenserBottles(t *testing.T) {
	t.Parallel()
	w := playertest.Open(t, player.Start{Machines: true})
	at := cube.Pos{1, 69, 1}
	front := cube.Pos{1, 70, 1}
	for _, c := range []struct {
		name, front, after string
		fire               player.ItemStack
		want               [2]player.ItemStack
	}{
		{"one glass bottle", blockname.Water, blockname.Water, player.ItemStack{Name: itemname.GlassBottle, Count: 1}, [2]player.ItemStack{{Name: itemname.Potion, Count: 1}}},
		{"three glass bottles", blockname.Water, blockname.Water, player.ItemStack{Name: itemname.GlassBottle, Count: 3}, [2]player.ItemStack{{Name: itemname.GlassBottle, Count: 2}, {Name: itemname.Potion, Count: 1}}},
		{"water on dirt", blockname.Dirt, blockname.Mud, player.ItemStack{Name: itemname.Potion, Count: 1}, [2]player.ItemStack{{Name: itemname.GlassBottle, Count: 1}}},
		{"water on grass", blockname.GrassBlock, blockname.GrassBlock, player.ItemStack{Name: itemname.Potion, Count: 1}, [2]player.ItemStack{}},
		{"potion on dirt", blockname.Dirt, blockname.Dirt, player.ItemStack{Name: itemname.Potion, Meta: 5, Count: 1}, [2]player.ItemStack{}},
	} {
		w.Run(func(r *world.Region) {
			w.Set(t, r, at, blockname.Dispenser, map[string]any{statename.FacingDirection: int32(1)})
			w.Set(t, r, front, c.front, nil)
			inv := w.Host.ChestAt(r, at).Inventory(r)
			inv.SetItem(0, c.fire)
			inv.SetItem(1, player.ItemStack{})
			block, _ := r.Block(at, 0)
			w.Host.Dispense(r, at, block)
			for i, want := range c.want {
				if got := inv.Item(i); got.Name != want.Name || got.Count != want.Count {
					t.Errorf("%s: slot %d holds %dx %s, want %dx %s", c.name, i, got.Count, got.Name, want.Count, want.Name)
				}
			}
			if b, _ := r.Block(front, 0); w.Host.Registry().Blocks.Name(b) != c.after {
				t.Errorf("%s: in front is %s", c.name, w.Host.Registry().Blocks.Name(b))
			}
		})
	}
}
