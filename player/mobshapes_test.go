package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/entity/behavior"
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
