package player_test

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// potionHarming is the potion ID of harming.
const potionHarming = 23

// useScene is one item fired from a dispenser at a block, with what BDS 1.26.70 leaves.
type useScene struct {
	// item is what the dispenser holds two of, front the block it faces and floor the one below that.
	item, front, floor string
	// states are the states of front.
	states map[string]any
	// want is the block in front afterwards, left how many of the item stay in the slot.
	want string
	left uint8
}

// TestDispensedOnBlock fires the items that act on the block in front, as measured on BDS 1.26.70.
func TestDispensedOnBlock(t *testing.T) {
	t.Parallel()
	for _, c := range []useScene{
		{item: itemname.FlintAndSteel, front: blockname.Air, want: blockname.Fire, left: 2},
		{item: itemname.FlintAndSteel, front: blockname.Tnt, want: blockname.Air, left: 2},
		{item: itemname.FlintAndSteel, front: blockname.Stone, want: blockname.Stone, left: 2},
		{item: itemname.FlintAndSteel, front: blockname.Water, want: blockname.Water, left: 2},
		{item: blockname.WhiteShulkerBox, front: blockname.Air, want: blockname.WhiteShulkerBox, left: 1},
		{item: blockname.WhiteShulkerBox, front: blockname.Water, want: blockname.WhiteShulkerBox, left: 1},
		{item: blockname.WhiteShulkerBox, front: blockname.Stone, want: blockname.Stone, left: 2},
		{item: itemname.CodBucket, front: blockname.Air, want: blockname.Water, left: 1},
		{item: blockname.CarvedPumpkin, front: blockname.Air, floor: blockname.CopperBlock, want: blockname.Air, left: 1},
	} {
		w := chargeScene(t, nil)
		w.Run(func(r *world.Region) {
			if c.floor != "" {
				w.Set(t, r, shotFront.Side(cube.FaceDown), c.floor, nil)
			}
			w.Set(t, r, shotFront, c.front, c.states)
			w.Set(t, r, shotFrom, blockname.Dispenser, map[string]any{statename.FacingDirection: int32(cube.FaceEast)})
			b, _ := r.Block(shotFrom, 0)
			inv := w.Host.ChestAt(r, shotFrom).Inventory(r)
			inv.SetItem(0, player.ItemStack{Name: c.item, Count: 2})
			w.Host.Dispense(r, shotFrom, b)
			got, _ := r.Block(shotFront, 0)
			if name := w.Blocks.Name(got); name != c.want {
				t.Errorf("%s at %s: %s in front, want %s", c.item, c.front, name, c.want)
			}
			if n := inv.Item(0).Count; n != c.left {
				t.Errorf("%s at %s: %d left, want %d", c.item, c.front, n, c.left)
			}
		})
	}
}

// TestDispensedFlintLightsPortal fires flint and steel into an empty obsidian frame.
func TestDispensedFlintLightsPortal(t *testing.T) {
	t.Parallel()
	w := chargeScene(t, nil)
	w.Run(func(r *world.Region) {
		for z := -1; z <= 2; z++ {
			for y := -1; y <= 3; y++ {
				name := blockname.Air
				if z == -1 || z == 2 || y == -1 || y == 3 {
					name = blockname.Obsidian
				}
				w.Set(t, r, shotFront.Add(cube.Pos{0, y, z}), name, nil)
			}
		}
		w.Set(t, r, shotFrom, blockname.Dispenser, map[string]any{statename.FacingDirection: int32(cube.FaceEast)})
		b, _ := r.Block(shotFrom, 0)
		w.Host.ChestAt(r, shotFrom).Inventory(r).SetItem(0, player.ItemStack{Name: itemname.FlintAndSteel, Count: 1})
		w.Host.Dispense(r, shotFrom, b)
		if got, _ := r.Block(shotFront, 0); w.Blocks.Name(got) != blockname.Portal {
			t.Errorf("%s in the frame, want a portal", w.Blocks.Name(got))
		}
	})
}

// TestDispensedPotion is a splash and a lingering potion shot from a dispenser: each keeps its
// potion.
func TestDispensedPotion(t *testing.T) {
	t.Parallel()
	for _, item := range []string{itemname.SplashPotion, itemname.LingeringPotion} {
		w := shotScene(t, item)
		w.Run(func(r *world.Region) {
			w.Host.ChestAt(r, shotFrom).Inventory(r).SetItem(0, player.ItemStack{Name: item, Count: 1, Meta: potionHarming})
		})
		shot := shoot(t, w)
		if shot == nil {
			t.Fatalf("%s not shot", item)
		}
		w.Run(func(*world.Region) {
			if got := *playertest.Projectile(shot).Potion; got != potionHarming {
				t.Errorf("%s flies with potion %d, want %d", item, got, potionHarming)
			}
		})
	}
}

// TestDispensedFireChargeAtBlock shoots a fire charge at a block against the dispenser, which it
// starts inside: as on BDS 1.26.70 no fire comes out behind the block.
func TestDispensedFireChargeAtBlock(t *testing.T) {
	t.Parallel()
	w := shotScene(t, itemname.FireCharge)
	behind := shotFront.Side(cube.FaceEast)
	w.Run(func(r *world.Region) { w.Set(t, r, shotFront, blockname.Stone, nil) })
	shot := shoot(t, w)
	if shot == nil {
		t.Fatal("no fire charge shot")
	}
	w.Wait(t, func(*world.Region) bool { return shot.Entity() == nil || shot.Entity().Region() == nil })
	w.Run(func(r *world.Region) {
		if b, _ := r.Block(behind, 0); w.Blocks.Name(b) != blockname.Air {
			t.Errorf("%s behind the block, want air", w.Blocks.Name(b))
		}
	})
}
