package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/world"
)

// TestSmallFireballRefusesHurt: as on BDS, the blaze's small fireball refuses every hurt: a
// player's arrow does not turn it back, nor would the player's hand, and a block explosion
// leaves it. A ghast fireball is turned back by the arrow, to its shooter, and taken by the blast.
func TestSmallFireballRefusesHurt(t *testing.T) {
	t.Parallel()
	p, d := machineWorld(t)
	arrowSpec, _ := p.s.projectileSpec(entityname.Arrow, "")
	for _, c := range []struct {
		name  string
		hurts bool
	}{{entityname.SmallFireball, false}, {entityname.Fireball, true}} {
		spec, _ := p.s.projectileSpec(c.name, "")
		onRegion(d, func(r *world.Region) {
			at, dir := mgl32.Vec3{3.5, 80, 4.5}, mgl32.Vec3{0, 0, -1}
			ball := p.s.SpawnProjectile(r.Dimension(), spec, at, dir, spec.Power, nil)
			arrow := p.s.SpawnProjectile(r.Dimension(), arrowSpec, at, dir.Mul(-1), arrowSpec.Power, p)
			before := ball.vel
			if ball.reflects() != c.hurts {
				t.Errorf("%s: reflects %v, want %v", c.name, ball.reflects(), c.hurts)
			}
			arrow.hitProjectile(ball)
			if turned := ball.vel != before || ball.owner == p; turned != c.hurts {
				t.Errorf("%s: turned back by an arrow %v (vel %v, owner the shooter %v), want %v", c.name, turned, ball.vel, ball.owner == p, c.hurts)
			}
			ball.BlastHit(0, DamageSource{Cause: DamageBlockExplosion})
			if ball.gone != c.hurts {
				t.Errorf("%s: taken by a block explosion %v, want %v", c.name, ball.gone, c.hurts)
			}
		})
	}
}
