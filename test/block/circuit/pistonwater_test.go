package circuit_test

import (
	"testing"

	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// waterAt is the name of what is in the liquid layer at pos.
func (w *testWorld) waterAt(r *world.Region, pos cube.Pos) string {
	b, _ := r.Block(pos, 1)
	return w.reg.Blocks.Name(b)
}

// As BDS, a piston does not carry water: a sticky piston pulling back a waterlogged slab leaves
// air where the slab stood, and the slab comes back dry (helix-bedrock/helix#70).
func TestStickyPistonPullsWaterloggedSlabDry(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	piston := w.state(t, "minecraft:sticky_piston", map[string]any{"facing_direction": int32(3)})
	slab := w.state(t, "minecraft:oak_slab", nil)
	water := w.state(t, "minecraft:water", nil)
	block := w.state(t, "minecraft:redstone_block", nil)
	at := cube.Pos{1, surfaceY, 8}
	first := cube.Pos{1, surfaceY, 7}
	out := cube.Pos{1, surfaceY, 6}
	power := cube.Pos{1, surfaceY, 9}
	w.run(func(r *world.Region) {
		place(r, at, piston)
		place(r, first, slab)
		place(r, power, block)
	})
	w.wait(t, func(r *world.Region) bool { return w.name(r, out) == "minecraft:oak_slab" })
	w.run(func(r *world.Region) {
		r.SetBlock(out, 1, water)
		place(r, power, w.reg.Blocks.Air())
	})
	w.wait(t, func(r *world.Region) bool { return w.name(r, first) == "minecraft:oak_slab" })
	w.run(func(r *world.Region) {
		if n := w.name(r, out); n != "minecraft:air" {
			t.Errorf("where the slab stood: %s, want air", n)
		}
		if n := w.waterAt(r, first); n != "minecraft:air" {
			t.Errorf("pulled slab holds %s, want it dry", n)
		}
	})
}

// As BDS, a block that can hold water arrives waterlogged where two water sources are beside it.
func TestPistonSlabArrivesWaterloggedBetweenSources(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	piston := w.state(t, "minecraft:piston", map[string]any{"facing_direction": int32(3)})
	slab := w.state(t, "minecraft:oak_slab", nil)
	water := w.state(t, "minecraft:water", nil)
	block := w.state(t, "minecraft:redstone_block", nil)
	at := cube.Pos{1, surfaceY, 8}
	first := cube.Pos{1, surfaceY, 7}
	moved := cube.Pos{1, surfaceY, 6}
	power := cube.Pos{1, surfaceY, 9}
	w.run(func(r *world.Region) {
		place(r, at, piston)
		place(r, first, slab)
		place(r, moved.Side(cube.FaceWest), water)
		place(r, moved.Side(cube.FaceEast), water)
	})
	w.run(func(r *world.Region) { place(r, power, block) })
	w.wait(t, func(r *world.Region) bool { return w.name(r, moved) == "minecraft:oak_slab" })
	w.run(func(r *world.Region) {
		if n := w.waterAt(r, moved); n == "minecraft:air" {
			t.Errorf("slab arrived dry between two water sources, want it waterlogged")
		}
	})
}
