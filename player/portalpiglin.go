package player

import (
	"math/rand/v2"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/statename"
)

// portalPiglinOdds is the size of the roll a nether portal block's random tick makes: a
// zombified piglin spawns when the roll is below the difficulty (1 easy, 2 normal, 3
// hard), as BDS rolls it. Each portal block rolls on its own, so a bigger portal spawns
// more often.
const portalPiglinOdds = 2000

// portalPiglinUp is how far above the block it stands on BDS puts a zombified piglin a
// portal spawns.
const portalPiglinUp = 1.1

// TickPortal is a nether portal block's random tick, as BDS's: in the overworld, with the
// world's doMobSpawning rule on and not on peaceful, a roll against the difficulty spawns a
// zombified piglin on the first block below the portal block that holds something on top,
// beside the portal plane. Region tick.
func (s *Host) TickPortal(r *world.Region, pos cube.Pos, block uint32) {
	if r.Dimension() != s.overworld || !s.level.BlockMobSpawning {
		return
	}
	diff := s.Difficulty()
	if diff <= 0 || rand.Int32N(portalPiglinOdds) >= diff { //nolint:gosec // gameplay randomness
		return
	}
	at := pos
	for at[1] > 0 {
		b, ok := r.Block(at, 0)
		if !ok {
			return
		}
		if s.topSupport(b) {
			break
		}
		at[1]--
	}
	if at[1] <= 0 {
		return
	}
	if above, ok := r.Block(at.Side(cube.FaceUp), 0); !ok || s.reg.Blocks.Properties(above).SolidMaterial {
		return
	}
	// The piglin stands one and a half blocks out from the portal's corner, across the
	// portal's plane.
	spot := mgl32.Vec3{float32(at[0]) + 0.5, float32(at[1]) + portalPiglinUp, float32(at[2]) + 0.5}
	if axis, _ := s.reg.Blocks.States(block)[statename.PortalAxis].(string); axis == "z" {
		spot[0]++
	} else {
		spot[2]++
	}
	s.SpawnMob(r.Dimension(), entityname.ZombiePigman, spot, rand.Float32()*360) //nolint:gosec // a look direction
}
