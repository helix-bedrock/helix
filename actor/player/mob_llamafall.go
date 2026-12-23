package player

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/block/shape"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
)

// llamaClass are the mobs BDS 1.26.60 writes as its Llama class, whose landing replaces
// the usual one.
var llamaClass = map[string]bool{entityname.Llama: true, entityname.TraderLlama: true}

// Llama landings, as BDS 1.26.60: after the block's fall-on (slime, honey), the damage is
// ceil(distance/2 - 3). When it is above 0 the step sound of the block 0.2 under the feet
// plays at the feet (unless that is air), and from a fall of 6 or more the llama is hurt.
// There is no fall or land sound.
const (
	llamaFallShare = 0.5
	llamaFallHurt  = 6
)

// llamaLanded is a llama's landing.
func (s *Host) llamaLanded(r *world.Region, l Living, feet mgl32.Vec3, distance float32, typ string) {
	distance = s.fallOnDistance(r, feet, distance)
	damage := float32(math.Ceil(float64(distance*llamaFallShare - fallFree)))
	if damage <= 0 {
		return
	}
	if below, ok := r.Block(shape.StandingOn(feet), 0); ok && s.reg.Blocks.Name(below) != blockname.Air {
		playSound(r, world.BlockAt(feet), s.blockSound(packet.SoundEventStep, feet, below).by(typ), nil)
	}
	if distance >= llamaFallHurt && s.fallHurts() {
		l.TakeDamage(damage, DamageSource{Cause: DamageFall})
	}
}
