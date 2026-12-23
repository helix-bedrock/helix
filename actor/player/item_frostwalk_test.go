package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/block/liquid"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// TestFrostWalkFreezes walks Frost Walker II boots over still water: nothing on the first
// tick or standing still, a step into another block freezes the still water within 4 blocks
// across, not flowing water, water with a block on top, or water farther away; riding or in
// the air freezes nothing, landing does.
func TestFrostWalkFreezes(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, "minecraft:stone", nil)
	blocks := p.s.reg.Blocks
	ice, ok := blocks.Block(nameFrostedIce)
	water, ok2 := blocks.Block(blockname.Water)
	flowing, ok3 := blocks.StateID(blockname.Water, map[string]any{"liquid_depth": int32(3)})
	stone, ok4 := blocks.Block("minecraft:stone")
	if !ok || !ok2 || !ok3 || !ok4 {
		t.Skip("no frosted ice or water")
	}
	boots := stack("minecraft:diamond_boots", 0, EnchantLevel{ID: enchantFrostWalker, Level: 2})
	var fail string
	onRegion(d, func(r *world.Region) {
		for x := 0; x < 16; x++ {
			for z := 0; z < 16; z++ {
				r.SetBlock(cube.Pos{x, y, z}, 0, water)
			}
		}
		r.SetBlock(cube.Pos{9, y, 9}, 0, flowing)
		r.SetBlock(cube.Pos{8, y + 1, 10}, 0, stone)
		var f frostWalk
		at := mgl32.Vec3{8.5, float32(y + 1), 8.5}
		is := func(x, z int) bool { b, _ := r.Block(cube.Pos{x, y, z}, 0); return b == ice }
		p.s.frostWalkStep(r, &f, at, true, false, boots)
		p.s.frostWalkStep(r, &f, at, true, false, boots)
		if is(8, 8) {
			fail = "froze without a step"
			return
		}
		at[0]++
		p.s.frostWalkStep(r, &f, at, true, true, boots)
		if is(9, 8) {
			fail = "froze while riding"
			return
		}
		at[0]++
		p.s.frostWalkStep(r, &f, at, true, false, boots)
		switch {
		case !is(10, 8) || !is(13, 8) || !is(10, 11):
			fail = "did not freeze the water around"
		case is(14, 8) || is(13, 11):
			fail = "froze farther than the radius"
		case is(9, 9):
			fail = "froze flowing water"
		case is(8, 10):
			fail = "froze water with a block on top"
		}
		if fail != "" {
			return
		}
		at = mgl32.Vec3{2.5, float32(y + 1), 2.5}
		p.s.frostWalkStep(r, &f, at, false, false, boots)
		if is(2, 2) {
			fail = "froze in the air"
			return
		}
		p.s.frostWalkStep(r, &f, at, true, false, boots)
		if !is(2, 2) {
			fail = "did not freeze on landing"
		}
	})
	if fail != "" {
		t.Fatal(fail)
	}
}

// TestFrostedIceMelts cracks frosted ice: each crack adds a stage, the last melts it into
// still water and cracks the frosted ice beside it once.
func TestFrostedIceMelts(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, "minecraft:stone", nil)
	blocks := p.s.reg.Blocks
	ice, ok := blocks.Block(nameFrostedIce)
	water, ok2 := blocks.Block(blockname.Water)
	if !ok || !ok2 {
		t.Skip("no frosted ice or water")
	}
	var fail string
	onRegion(d, func(r *world.Region) {
		at, side := cube.Pos{8, y, 8}, cube.Pos{9, y, 8}
		r.SetBlock(at, 0, ice)
		r.SetBlock(side, 0, ice)
		for want := int32(1); want <= brittleMaxAge; want++ {
			b, _ := r.Block(at, 0)
			p.s.CrackFrostedIce(r, at, b)
			b, _ = r.Block(at, 0)
			if a, _ := p.s.iceAge(b, nameFrostedIce); a != want {
				fail = "the ice did not crack to the next stage"
				return
			}
		}
		b, _ := r.Block(at, 0)
		p.s.CrackFrostedIce(r, at, b)
		if b, _ := r.Block(at, 0); b != water {
			fail = "the ice did not melt into water"
			return
		}
		b, _ = r.Block(side, 0)
		if a, ok := p.s.iceAge(b, nameFrostedIce); !ok || a != 1 {
			fail = "the ice beside did not crack"
		}
	})
	if fail != "" {
		t.Fatal(fail)
	}
}

// TestFrostedIceTicks runs the ice's queued tick: in daylight ice at the last stage melts,
// shut in under stone in the dark it stays and asks for its next tick.
func TestFrostedIceTicks(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, "minecraft:stone", nil)
	blocks := p.s.reg.Blocks
	ice, ok := blocks.StateID(nameFrostedIce, map[string]any{"age": int32(3)})
	water, ok2 := blocks.Block(blockname.Water)
	if !ok || !ok2 {
		t.Skip("no frosted ice or water")
	}
	k := liquid.NewFrostedIceTicker(blocks, p.s, nil)
	var fail string
	onRegion(d, func(r *world.Region) {
		lit, dark := cube.Pos{8, y + 1, 8}, cube.Pos{4, y - 3, 4}
		r.SetBlock(lit, 0, ice)
		r.SetBlock(dark, 0, ice)
		k.QueuedTick(r, lit, ice)
		k.QueuedTick(r, dark, ice)
		if b, _ := r.Block(lit, 0); b != water {
			fail = "ice in daylight did not melt"
			return
		}
		if b, _ := r.Block(dark, 0); b != ice {
			fail = "ice in the dark melted"
			return
		}
		if !r.HasScheduledTick(dark, ice) {
			fail = "ice still there asked for no tick"
		}
	})
	if fail != "" {
		t.Fatal(fail)
	}
}

// TestFrostWalkSkipsSpectator checks that a spectator's Frost Walker does nothing at all:
// it does not even note the block and ground, as BDS skips it.
func TestFrostWalkSkipsSpectator(t *testing.T) {
	t.Parallel()
	p, d, _ := cartWorld(t, "minecraft:stone", nil)
	p.gameMode = GameModeSpectator
	onRegion(d, func(r *world.Region) {
		p.tickFrostWalk(r)
	})
	if p.frost.seen {
		t.Fatal("a spectator's Frost Walker noted its block")
	}
	p.gameMode = GameModeDefault
	p.s.level.GameMode = GameModeSpectator
	onRegion(d, func(r *world.Region) {
		p.tickFrostWalk(r)
	})
	if p.frost.seen {
		t.Fatal("a default-spectator's Frost Walker noted its block")
	}
}

// TestFrostedIceMinedLeavesWater checks what mined frosted ice leaves: water over a block
// that blocks motion, air over air, air with Silk Touch (but water when the Silk Touch is
// on an enchanted book), and air in creative.
func TestIceMinedLeavesWater(t *testing.T) {
	t.Parallel()
	for _, name := range []string{nameFrostedIce, blockname.Ice} {
		t.Run(name, func(t *testing.T) { testIceMinedLeavesWater(t, name) })
	}
}

func testIceMinedLeavesWater(t *testing.T, name string) {
	p, d, y := cartWorld(t, "minecraft:stone", nil)
	blocks := p.s.reg.Blocks
	ice, ok := blocks.Block(name)
	water, ok2 := blocks.Block(blockname.Water)
	if !ok || !ok2 {
		t.Skip("no ice or water")
	}
	onStone, overAir := cube.Pos{10, y + 1, 4}, cube.Pos{10, y + 3, 6}
	silk := stack("minecraft:diamond_pickaxe", 0, EnchantLevel{ID: enchantSilkTouch, Level: 1})
	book := stack(itemname.EnchantedBook, 0, EnchantLevel{ID: enchantSilkTouch, Level: 1})
	for _, c := range []struct {
		name     string
		pos      cube.Pos
		held     ItemStack
		creative bool
		want     bool
	}{
		{"on stone", onStone, ItemStack{}, false, true},
		{"over air", overAir, ItemStack{}, false, false},
		{"silk touch", onStone, silk, false, false},
		{"silk touch book", onStone, book, false, true},
		{"creative", onStone, ItemStack{}, true, false},
	} {
		p.inventory.main[p.inventory.held] = c.held
		p.gameMode = GameModeSurvival
		if c.creative {
			p.gameMode = GameModeCreative
		}
		var got uint32
		var left bool
		onRegion(d, func(r *world.Region) {
			r.SetBlock(c.pos, 0, ice)
			got, left = p.iceLeft(r, c.pos, ice)
		})
		if left != c.want || left && got != water {
			t.Errorf("%s: left water %v, want %v", c.name, left, c.want)
		}
	}
}
