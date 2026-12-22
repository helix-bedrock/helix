package player

import (
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/mob"
	"github.com/helix-bedrock/helix/world"
)

// minBounceFall is the slowest fall that bounces, as entity physics has it for mobs.
const minBounceFall = 0.08000012

// landingBounce is the speed upward an item, boat or minecart gets for landing at feet with
// the vertical speed vy: the block's share of its fall, all of it off slime and three
// quarters off a bed, and 0 when it does not bounce. Mobs get a little more (entity physics);
// experience orbs, primed TNT and projectiles do not bounce at all on BDS.
func (s *Host) landingBounce(r *world.Region, feet mgl32.Vec3, vy float32) float32 {
	if vy > -minBounceFall {
		return 0
	}
	b, ok := r.Block(standingOn(feet), 0)
	if !ok {
		return 0
	}
	return -vy * max(0, mob.Restitution(strings.TrimPrefix(s.reg.Blocks.Name(b), "minecraft:")))
}
