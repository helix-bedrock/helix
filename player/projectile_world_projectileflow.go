package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/block/liquid"
	"github.com/helix-bedrock/helix/world"
)

// flowPush is the current of the flowing water or lava its box is in, as BDS pushes every
// actor, a projectile too: lava's push when its box is in lava, else water's (liquid.Push). The
// cells are found from the box shrunk by insideShrink, as for honey. BDS adds it where the
// tick starts, before the move and the drag, so it moves the whole push that tick and keeps
// 0.6 of it in water.
func (t *Projectile) flowPush(r *world.Region, e *world.Entity) mgl32.Vec3 {
	lo, hi := t.box(e)
	shrink := mgl32.Vec3{insideShrink, insideShrink, insideShrink}
	a := liquid.Area{Min: world.BlockAt(lo.Add(shrink)), Max: world.BlockAt(hi.Sub(shrink))}
	return liquid.Push(t.s.reg.Blocks, r, a, a)
}
