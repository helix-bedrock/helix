package player

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/world"
)

// mapHoldRadius is how far, in blocks, the chunks around a player a map follows are kept loaded
// in X and Z, as BDS keeps them: a square of 17 by 17 chunks, loaded but not ticked. The hold
// moves only when the map updates, so a map put away leaves it where the player last was, until
// a holder updates the map again or the server stops. A map holds at most one such square for
// each online player in its dimension.
const mapHoldRadius = 128

// holdAround moves the map's hold for this player to pos in d, making it on the first call or
// after the player changed dimension. Allocates only when the held chunks change. Runs: under
// the map's mu.
func (t *mapTracked) holdAround(d *world.Dimension, pos mgl32.Vec3) {
	if t.hold != nil && t.hold.Dimension() != d {
		t.releaseHold()
	}
	if t.hold == nil {
		t.hold = d.NewAreaHold(world.HolderMap)
	}
	x := int32(math.Floor(float64(pos[0])))
	z := int32(math.Floor(float64(pos[2])))
	t.hold.MoveAround(x, z, mapHoldRadius)
}

// releaseHold lets the chunks the map held for this player go. Runs: under the map's mu.
func (t *mapTracked) releaseHold() {
	if t.hold != nil {
		t.hold.Release()
		t.hold = nil
	}
}
