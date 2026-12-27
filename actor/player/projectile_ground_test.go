package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// TestPistonGroundKeepsStuckPlace is helix-bedrock/helix#71, as measured on BDS 1.26.70: a
// projectile a piston pushes down onto a floor, into the cell of the block that pushed it,
// stays there while the block at the world origin holds its default stuck place. Once that
// is air it is let go: a snowball meets the pushing block with its next ray and is gone after
// one still tick and one with its first fall speed; a wind charge has no gravity and hovers
// there with no hit.
func TestPistonGroundKeepsStuckPlace(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		id     string
		origin string
		hit    bool
	}{
		{nameSnowball, blockname.Stone, false},
		{nameSnowball, blockname.Air, true},
		{entityname.WindChargeProjectile, blockname.Air, false},
	} {
		t.Run(c.id+"/"+c.origin, func(t *testing.T) {
			t.Parallel()
			hits, tick := 0, 0
			var free []float32 // its fall speed in each tick it is let go and still there
			p, d := apiWorldOf(t, func(s *Setup) {
				if err := OnProjectileHit(s, func(*ProjectileHitEvent) { hits++ }, Normal); err != nil {
					t.Fatal(err)
				}
			}, true)
			way := d.KeepLoaded(world.Chunks(mcdb.ChunkPos{0, 0}), true)
			t.Cleanup(way.Release)
			waitPlayer(t, d, p)
			floor := cube.Pos{5, 100, 5}
			freeze(d)
			var shot *Projectile
			onRegion(d, func(r *world.Region) {
				stone, _ := p.s.reg.Blocks.Block(blockname.Stone)
				origin, _ := p.s.reg.Blocks.Block(c.origin)
				r.SetBlock(cube.Pos{}, 0, origin)
				r.SetBlock(floor, 0, stone)
				r.SetBlock(floor.Add(cube.Pos{0, 1, 0}), 0, stone)
				spec, _ := p.s.projectileSpec(c.id, "")
				pos := mgl32.Vec3{float32(floor[0]) + 0.5, float32(floor[1]) + 1, float32(floor[2]) + 0.5}
				shot = p.s.newProjectile(spec, pos, mgl32.Vec3{0, -1, 0}, 0, nil)
				shot.add(d)
				lo, hi := shot.box(shot.entity)
				p.s.PistonGround(r, shot.entity, lo, hi, true)
			})
			waitRegion(t, d, func(*world.Region) bool {
				tick++
				if !shot.stuck && !shot.gone {
					free = append(free, shot.vel[1])
				}
				return tick > 10
			})
			if c.hit {
				if g := shot.spec.Gravity; hits != 1 || !shot.gone || len(free) != 2 || free[0] != 0 || free[1] != -g {
					t.Fatalf("hits %d, gone %v, fall speeds once let go %v; want one hit after speeds 0 and %v", hits, shot.gone, free, -g)
				}
				return
			}
			stays := c.origin == blockname.Stone
			if hits != 0 || shot.gone || shot.stuck != stays {
				t.Fatalf("hits %d, gone %v, stuck %v; want no hit, still there, stuck %v", hits, shot.gone, shot.stuck, stays)
			}
		})
	}
}
