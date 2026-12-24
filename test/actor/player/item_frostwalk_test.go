package player_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/enchantname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/block/liquid"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// lastIceAge is the last stage of frosted ice before it melts.
const lastIceAge = 3

// blockState is the network ID of the block of that name with these states, nil for its first.
func blockState(t *testing.T, w *playertest.World, name string, states map[string]any) uint32 {
	t.Helper()
	b, ok := w.Blocks.Block(name)
	if states != nil {
		b, ok = w.Blocks.StateID(name, states)
	}
	if !ok {
		t.Fatalf("no %s %v", name, states)
	}
	return b
}

// TestFrostWalkFreezes walks Frost Walker II boots over still water: nothing on the first
// tick or standing still, a step into another block freezes the still water within 4 blocks
// across, not flowing water, water with a block on top, or water farther away; riding or in
// the air freezes nothing, landing does.
func TestFrostWalkFreezes(t *testing.T) {
	t.Parallel()
	w, y := playertest.OpenLine(t, blockname.Stone, nil)
	ice, water := blockState(t, w, blockname.FrostedIce, nil), blockState(t, w, blockname.Water, nil)
	boots := player.ItemStack{Name: itemname.DiamondBoots, Count: 1}.WithEnchant(w.EnchantID(t, enchantname.FrostWalker), 2)
	w.Run(func(r *world.Region) {
		for x := range 16 {
			for z := range 16 {
				r.SetBlock(cube.Pos{x, y, z}, 0, water)
			}
		}
		w.Set(t, r, cube.Pos{9, y, 9}, blockname.Water, map[string]any{statename.LiquidDepth: int32(3)})
		w.Set(t, r, cube.Pos{8, y + 1, 10}, blockname.Stone, nil)
		step := w.HostIn.FrostWalker()
		at := mgl32.Vec3{8.5, float32(y + 1), 8.5}
		is := func(x, z int) bool { b, _ := r.Block(cube.Pos{x, y, z}, 0); return b == ice }
		step(r, at, true, false, boots)
		step(r, at, true, false, boots)
		if is(8, 8) {
			t.Fatal("froze without a step")
		}
		at[0]++
		step(r, at, true, true, boots)
		if is(9, 8) {
			t.Fatal("froze while riding")
		}
		at[0]++
		step(r, at, true, false, boots)
		switch {
		case !is(10, 8) || !is(13, 8) || !is(10, 11):
			t.Fatal("did not freeze the water around")
		case is(14, 8) || is(13, 11):
			t.Fatal("froze farther than the radius")
		case is(9, 9):
			t.Fatal("froze flowing water")
		case is(8, 10):
			t.Fatal("froze water with a block on top")
		}
		at = mgl32.Vec3{2.5, float32(y + 1), 2.5}
		step(r, at, false, false, boots)
		if is(2, 2) {
			t.Fatal("froze in the air")
		}
		step(r, at, true, false, boots)
		if !is(2, 2) {
			t.Fatal("did not freeze on landing")
		}
	})
}

// TestFrostedIceMelts cracks frosted ice: each crack adds a stage, the last melts it into
// still water and cracks the frosted ice beside it once.
func TestFrostedIceMelts(t *testing.T) {
	t.Parallel()
	w, y := playertest.OpenLine(t, blockname.Stone, nil)
	ice, water := blockState(t, w, blockname.FrostedIce, nil), blockState(t, w, blockname.Water, nil)
	w.Run(func(r *world.Region) {
		at, side := cube.Pos{8, y, 8}, cube.Pos{9, y, 8}
		r.SetBlock(at, 0, ice)
		r.SetBlock(side, 0, ice)
		crack := func() uint32 {
			b, _ := r.Block(at, 0)
			w.Host.CrackFrostedIce(r, at, b)
			b, _ = r.Block(at, 0)
			return b
		}
		for age := int32(1); age <= lastIceAge; age++ {
			if crack() != blockState(t, w, blockname.FrostedIce, map[string]any{statename.Age: age}) {
				t.Fatalf("the ice did not crack to stage %d", age)
			}
		}
		if crack() != water {
			t.Fatal("the ice did not melt into water")
		}
		if b, _ := r.Block(side, 0); b != blockState(t, w, blockname.FrostedIce, map[string]any{statename.Age: int32(1)}) {
			t.Fatal("the ice beside did not crack")
		}
	})
}

// TestFrostedIceTicks runs the ice's queued tick: in daylight ice at the last stage melts,
// shut in under stone in the dark it stays and asks for its next tick.
func TestFrostedIceTicks(t *testing.T) {
	t.Parallel()
	w, y := playertest.OpenLine(t, blockname.Stone, nil)
	ice, water := blockState(t, w, blockname.FrostedIce, map[string]any{statename.Age: int32(lastIceAge)}), blockState(t, w, blockname.Water, nil)
	k := liquid.NewFrostedIceTicker(w.Blocks, w.Host, nil)
	w.Run(func(r *world.Region) {
		lit, dark := cube.Pos{8, y + 1, 8}, cube.Pos{4, y - 3, 4}
		r.SetBlock(lit, 0, ice)
		r.SetBlock(dark, 0, ice)
		k.QueuedTick(r, lit, ice)
		k.QueuedTick(r, dark, ice)
		if b, _ := r.Block(lit, 0); b != water {
			t.Fatal("ice in daylight did not melt")
		}
		if b, _ := r.Block(dark, 0); b != ice {
			t.Fatal("ice in the dark melted")
		}
		if !r.HasScheduledTick(dark, ice) {
			t.Fatal("ice still there asked for no tick")
		}
	})
}

// TestFrostedIceBesideLights compares ice in the dark beside a light with BDS 1.26.70: a light of 12 cracks it, one of 11
// never does. Its ticks wait on the random ticking queue, so none of them is on the ordinary one.
func TestFrostedIceBesideLights(t *testing.T) {
	t.Parallel()
	w, y := playertest.OpenLine(t, blockname.Stone, nil)
	ice := blockState(t, w, blockname.FrostedIce, nil)
	k := liquid.NewFrostedIceTicker(w.Blocks, w.Host, nil)
	bright, dim := cube.Pos{4, y - 3, 4}, cube.Pos{10, y - 3, 10}
	w.Run(func(r *world.Region) {
		for at, light := range map[cube.Pos]string{bright: blockname.LightBlock12, dim: blockname.LightBlock11} {
			r.SetBlock(at, 0, ice)
			r.SetBlock(at.Side(cube.FaceEast), 0, blockState(t, w, light, nil))
		}
	})
	w.WaitTicks(t, 2)
	w.Run(func(r *world.Region) {
		k.QueuedTick(r, bright, ice)
		k.QueuedTick(r, dim, ice)
		if b, _ := r.Block(bright, 0); b != blockState(t, w, blockname.FrostedIce, map[string]any{statename.Age: int32(1)}) {
			t.Error("ice beside a light of 12 did not crack")
		}
		if b, _ := r.Block(dim, 0); b != ice {
			t.Error("ice beside a light of 11 cracked")
		}
		if !r.HasScheduledTick(dim, ice) || len(r.AppendTickDelays(nil, dim)) != 0 {
			t.Error("the ice's tick is not on the random ticking queue")
		}
	})
}

// TestIceMinedLeavesWater checks what mined ice leaves: water over a block
// that blocks motion, air over air, air with Silk Touch (but water when the Silk Touch is
// on an enchanted book), and air in creative.
func TestIceMinedLeavesWater(t *testing.T) {
	t.Parallel()
	for _, name := range []string{blockname.FrostedIce, blockname.Ice} {
		t.Run(name, func(t *testing.T) { testIceMinedLeavesWater(t, name) })
	}
}

// testIceMinedLeavesWater is TestIceMinedLeavesWater for one kind of ice.
func testIceMinedLeavesWater(t *testing.T, name string) {
	w, y := playertest.OpenLine(t, blockname.Stone, nil)
	ice, water := blockState(t, w, name, nil), blockState(t, w, blockname.Water, nil)
	onStone, overAir := cube.Pos{10, y + 1, 4}, cube.Pos{10, y + 3, 6}
	silkTouch := w.EnchantID(t, enchantname.SilkTouch)
	silk := player.ItemStack{Name: itemname.DiamondPickaxe, Count: 1}.WithEnchant(silkTouch, 1)
	book := player.ItemStack{Name: itemname.EnchantedBook, Count: 1}.WithEnchant(silkTouch, 1)
	for _, c := range []struct {
		name string
		pos  cube.Pos
		held player.ItemStack
		mode int32
		want bool
	}{
		{"on stone", onStone, player.ItemStack{}, player.GameModeSurvival, true},
		{"over air", overAir, player.ItemStack{}, player.GameModeSurvival, false},
		{"silk touch", onStone, silk, player.GameModeSurvival, false},
		{"silk touch book", onStone, book, player.GameModeSurvival, true},
		{"creative", onStone, player.ItemStack{}, player.GameModeCreative, false},
	} {
		w.Run(func(r *world.Region) {
			w.Player.Inventory().SetItem(w.Player.HeldSlot(), c.held)
			*w.In.GameMode = c.mode
			r.SetBlock(c.pos, 0, ice)
			if got, left := w.In.IceLeft(r, c.pos, ice); left != c.want || left && got != water {
				t.Errorf("%s: left water %v, want %v", c.name, left, c.want)
			}
		})
	}
}
