package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/world"
)

// vehicleFire is the damage a boat or cart with the box lo..hi takes this tick from the fire
// or lava it touches, 0 for none. Matching BDS, one that burns lights an unlit candle or
// campfire it touches; a lit campfire does not burn it. Runs: the region of the box.
func (s *Host) vehicleFire(r *world.Region, lo, hi mgl32.Vec3) float32 {
	c := s.touching(r, lo, hi)
	damage := c.fire
	if c.lava {
		damage = max(damage, lavaDamage)
	}
	if damage <= 0 || s.fire == nil {
		return damage
	}
	if c.campfire.unlit {
		s.fire.LightCampfire(r, c.campfire.unlitPos)
	}
	if c.campfire.candle {
		s.fire.LightCandle(r, c.campfire.candlePos)
	}
	return damage
}
