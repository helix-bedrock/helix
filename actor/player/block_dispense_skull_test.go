package player

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// TestDispenserBuildsWither has a dispenser put the last wither skull on a body of soul sand: the
// wither is built. A second dispenser facing plain ground keeps its skull out of the world as a block.
func TestDispenserBuildsWither(t *testing.T) {
	t.Parallel()
	p, d := machineWorld(t)
	p.s.setUpMobs()
	p.s.difficulty.Store(DifficultyNormal)
	var built, bare cube.Pos
	onRegion(d, func(r *world.Region) {
		y := surface(r, p.s.reg.Blocks.Air(), 7, 7)
		feet := cube.Pos{7, y + 1, 7}
		body := feet.Side(cube.FaceUp)
		built = body.Side(cube.FaceUp)
		for _, at := range []cube.Pos{feet, body, body.Side(cube.FaceEast), body.Side(cube.FaceWest)} {
			setNamed(t, p, r, at, blockname.SoulSand, nil)
		}
		for _, at := range []cube.Pos{built.Side(cube.FaceEast), built.Side(cube.FaceWest)} {
			setNamed(t, p, r, at, blockname.WitherSkeletonSkull, map[string]any{statename.FacingDirection: int32(cube.FaceUp)})
		}
		bare = cube.Pos{2, y + 1, 2}
		for _, at := range []cube.Pos{built, bare} {
			setNamed(t, p, r, at.Side(cube.FaceUp), blockname.Dispenser, map[string]any{statename.FacingDirection: int32(cube.FaceDown)})
		}
	})
	var machines [2]*Chest
	waitRegion(t, d, func(r *world.Region) bool {
		machines[0], machines[1] = p.s.chestAt(r, built.Side(cube.FaceUp)), p.s.chestAt(r, bare.Side(cube.FaceUp))
		return machines[0] != nil && machines[1] != nil
	})
	onRegion(d, func(r *world.Region) {
		for i, at := range []cube.Pos{built, bare} {
			machines[i].Inventory(r).SetItem(0, ItemStack{Name: blockname.WitherSkeletonSkull, Count: 1})
			block, _ := r.Block(at.Side(cube.FaceUp), 0)
			p.s.Dispense(r, at.Side(cube.FaceUp), block)
		}
	})
	onRegion(d, func(r *world.Region) {
		name := func(at cube.Pos) string {
			b, _ := r.Block(at, 0)
			return p.s.reg.Blocks.Name(b)
		}
		if got := name(built.Side(cube.FaceDown)); got != blockname.Air {
			t.Errorf("the wither's body is still there: %s", got)
		}
		if got := name(bare); got != blockname.Air {
			t.Errorf("the skull went onto plain ground as %s", got)
		}
		withers := 0
		for _, e := range r.AppendEntitiesIn(nil, 0, 0, 15, 15) {
			if m, ok := e.Owner().(*Mob); ok && m.m.Type() == entityname.Wither {
				withers++
			}
		}
		if withers != 1 {
			t.Errorf("%d withers built, want 1", withers)
		}
	})
}
