package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/path"
	"github.com/helix-bedrock/entity/physics"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// TestMobShapes: scaffolding holds a mob standing over it, powder snow only one that walks on
// it, and neither one whose feet are lower than its top or one going down through them.
func TestMobShapes(t *testing.T) {
	p, d := meleeScene(t)
	blocks := p.s.reg.Blocks
	scaffold, _ := blocks.StateID(blockname.Scaffolding, map[string]any{"stability": int32(0), "stability_check": uint8(0), "bottom": uint8(0)})
	snow, _ := blocks.Block(blockname.PowderSnow)
	for _, c := range []struct {
		typ    string
		onSnow int
	}{{"minecraft:zombie", 0}, {"minecraft:rabbit", 1}} {
		o := spawnSettled(t, p, d, c.typ)
		runIn(t, d, func(r *world.Region) {
			feet := o.m.Pos()
			on := world.BlockAt(mgl32.Vec3{feet.X, feet.Y - 1, feet.Z})
			o.m.SetPos(behavior.Vec3{X: feet.X, Y: float32(on[1]) + 1, Z: feet.Z})
			if got := len(p.s.BoxesFor(r, on, scaffold, o.m)); got != 1 {
				t.Errorf("%s over scaffolding: %d boxes", c.typ, got)
			}
			if got := len(p.s.BoxesFor(r, on, snow, o.m)); got != c.onSnow {
				t.Errorf("%s over powder snow: %d boxes, want %d", c.typ, got, c.onSnow)
			}
			o.m.SetFlag(physics.FlagDescendThroughBlk, true)
			if got := len(p.s.BoxesFor(r, on, scaffold, o.m)) + len(p.s.BoxesFor(r, on, snow, o.m)); got != 0 {
				t.Errorf("%s on its way down through them: %d boxes", c.typ, got)
			}
			o.m.SetFlag(physics.FlagDescendThroughBlk, false)
			in := on.Side(cube.FaceUp)
			if got := len(p.s.BoxesFor(r, in, snow, o.m)) + len(p.s.BoxesFor(r, in, scaffold, o.m)); got != 0 {
				t.Errorf("%s inside them: %d boxes", c.typ, got)
			}
			if n := testing.AllocsPerRun(20, func() { p.s.BoxesFor(r, on, snow, o.m) }); n != 0 {
				t.Errorf("%v allocations", n)
			}
		})
		onRegion(d, func(*world.Region) { o.remove(o.entity) })
	}
}

// TestPathPastBerryBushes: a fox, whose damage sensor stops the bushes' damage, walks through
// a gap between grown sweet berry bushes; a wolf avoids it.
func TestPathPastBerryBushes(t *testing.T) {
	t.Parallel()
	p, d := meleeScene(t)
	blocks := p.s.reg.Blocks
	bush, _ := blocks.StateID(blockname.SweetBerryBush, map[string]any{"growth": int32(3)})
	for _, c := range []struct {
		typ  string
		want bool
	}{{"minecraft:fox", true}, {"minecraft:wolf", false}} {
		o := spawnSettled(t, p, d, c.typ)
		waitRegion(t, d, func(*world.Region) bool { return o.m.OnGround() })
		runIn(t, d, func(r *world.Region) {
			feet := o.m.Pos()
			at := world.BlockAt(mgl32.Vec3{feet.X, feet.Y, feet.Z})
			for z := -10; z <= 10; z++ {
				if z != 0 {
					r.SetBlock(at.Add(cube.Pos{2, 0, z}), 0, bush)
				}
			}
			got, _ := o.m.ProbePath(behavior.Vec3{X: float32(at[0]) + 4.5, Y: feet.Y, Z: float32(at[2]) + 0.5})
			if (got.Status == path.StatusComplete) != c.want {
				t.Errorf("%s past the bushes: %+v", c.typ, got)
			}
			o.remove(o.entity)
		})
	}
}

// meleeScene is a test world with the player standing on a stone floor.
func meleeScene(t *testing.T) (*Player, *world.Dimension) {
	p, d := apiWorldOf(t, func(*Setup) {}, true)
	p.s.setUpMobs()
	p.flush = func() {}
	onRegion(d, func(r *world.Region) {
		for x := 0; x < 16; x++ {
			for z := 0; z < 16; z++ {
				setNamed(t, p, r, cube.Pos{x, -2, z}, "minecraft:stone", nil)
			}
		}
	})
	return p, d
}

// spawnSettled spawns typ next to the player and waits for its components to apply.
func spawnSettled(t *testing.T, p *Player, d *world.Dimension, typ string) *Mob {
	t.Helper()
	var o *Mob
	var ok bool
	onRegion(d, func(*world.Region) {
		o, ok = p.s.SpawnMobEvent(d, typ, p.entity.Position().Add(mgl32.Vec3{1.5, 0, 0}), 0, "")
	})
	if !ok {
		t.Fatalf("no %s", typ)
	}
	n := 0
	waitRegion(t, d, func(*world.Region) bool { n++; return n > 3 })
	runIn(t, d, func(*world.Region) { o.m.SetPersistent() })
	return o
}
