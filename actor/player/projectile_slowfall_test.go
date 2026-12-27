package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// TestSlowWindChargeSinks is helix-bedrock/helix#71, as measured on BDS 1.26.70: a wind charge
// that falls onto a block slower than the least move a block ray counts sinks into it with no
// hit, a hair faster and its ray hits the top at once. A faster charge next to a slow one
// bursts on its block, and the burst pushes the slow one, away from it, into a hit in the
// same tick.
// Ticks are counted from when the charges were added, so only the same tick is checked.
func TestSlowWindChargeSinks(t *testing.T) {
	t.Parallel()
	const above = 0.00015 // how far over the block top each charge starts
	type shot struct {
		x, fall float32
		hit     bool
	}
	for name, shots := range map[string][]shot{
		"alone":     {{x: 5, fall: 0.0002}},
		"under ray": {{x: 5, fall: 0.000316}},
		"over ray":  {{x: 5, fall: 0.000317, hit: true}},
		"pushed by": {{x: 5, fall: 0.0002, hit: true}, {x: 7, fall: 0.001, hit: true}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			type hitAt struct {
				tick int
				pos  mgl32.Vec3
			}
			hits := map[*Projectile]hitAt{}
			tick := 0
			p, d := apiWorldOf(t, func(s *Setup) {
				if err := OnProjectileHit(s, func(e *ProjectileHitEvent) { hits[e.Projectile] = hitAt{tick, e.Pos} }, Normal); err != nil {
					t.Fatal(err)
				}
			}, true)
			waitPlayer(t, d, p)
			freeze(d)
			made := make([]*Projectile, len(shots))
			const y, z = 100, 5
			onRegion(d, func(r *world.Region) {
				stone, _ := p.s.reg.Blocks.Block(blockname.Stone)
				spec, _ := p.s.projectileSpec(entityname.WindChargeProjectile, "")
				for i, c := range shots {
					r.SetBlock(cube.Pos{int(c.x), y, z}, 0, stone)
					made[i] = p.s.newProjectile(spec, mgl32.Vec3{c.x + 0.5, y + 1 + above, z + 0.5}, mgl32.Vec3{0, -1, 0}, 0, nil)
					made[i].vel = mgl32.Vec3{0, -c.fall, 0}
				}
				for _, m := range made {
					m.add(d)
				}
			})
			waitRegion(t, d, func(*world.Region) bool { tick++; return tick > 20 })
			for i, c := range shots {
				h, ok := hits[made[i]]
				if first := hits[made[len(made)-1]]; ok != c.hit || ok && h.tick != first.tick {
					t.Fatalf("charge %d (fall %v): hit %v at tick %d; want hit %v, in tick %d", i, c.fall, ok, h.tick, c.hit, first.tick)
				}
				if ok && len(shots) > 1 && h.pos[0] >= c.x+0.5 && i == 0 {
					t.Fatalf("pushed charge hit at x %v; want pushed away from the burst, below %v", h.pos[0], c.x+0.5)
				}
			}
		})
	}
}
