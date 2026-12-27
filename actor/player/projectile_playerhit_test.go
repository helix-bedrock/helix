package player

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// TestWindChargeHitsPlayerLate is helix-bedrock/helix#71, as measured on BDS 1.26.70: a wind
// charge that hits a player flies its whole step on, stands still for projectilePlayerHitDelay
// ticks, and bursts on the player in the next; in that same tick it flies on and bursts a
// second time on the wall behind the player. A snowball's hit on a player lands at once.
func TestWindChargeHitsPlayerLate(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		id   string
		late bool
	}{{entityname.WindChargeProjectile, true}, {nameSnowball, false}} {
		t.Run(c.id, func(t *testing.T) {
			t.Parallel()
			type hitAt struct {
				entity bool
				tick   int
			}
			var hits []hitAt
			tick := 0
			p, d := apiWorldOf(t, func(s *Setup) {
				if err := OnProjectileHit(s, func(e *ProjectileHitEvent) { hits = append(hits, hitAt{e.Entity != nil, tick}) }, Normal); err != nil {
					t.Fatal(err)
				}
			}, true)
			way := d.KeepLoaded(world.Chunks(mcdb.ChunkPos{0, 0}), true)
			t.Cleanup(way.Release)
			waitPlayer(t, d, p)
			// The shot flies at the player from 4 blocks before the wall right behind it: its
			// second step ends inside the player, its third reaches the wall.
			var start mgl32.Vec3
			onRegion(d, func(r *world.Region) {
				p.gameMode, p.attributes = GameModeSurvival, DefaultAttributes()
				p.flush = func() {} // no client to flush to
				lo, hi, _ := p.BlastBox()
				wall := cube.Pos{int(math.Floor(float64(lo[0]+hi[0]) / 2)), int(math.Floor(float64(lo[1]))), int(math.Floor(float64(hi[2]))) + 1}
				stone, _ := p.s.reg.Blocks.Block(blockname.Stone)
				for dy := range 3 {
					r.SetBlock(wall.Add(cube.Pos{0, dy, 0}), 0, stone)
				}
				start = mgl32.Vec3{(lo[0] + hi[0]) / 2, lo[1] + 0.6, float32(wall[2]) - 4}
			})
			freeze(d)
			var shot *Projectile
			onRegion(d, func(*world.Region) {
				spec, _ := p.s.projectileSpec(c.id, "")
				spec.Gravity = 0
				shot = p.s.newProjectile(spec, start, mgl32.Vec3{0, 0, 1}, 1, nil)
				shot.vel = mgl32.Vec3{0, 0, 1.5}
				shot.add(d)
			})
			var last mgl32.Vec3
			still := 0
			waitRegion(t, d, func(*world.Region) bool {
				tick++
				if len(hits) == 0 && shot.entity != nil {
					if pos := shot.entity.Position(); pos == last {
						still++
					} else {
						last, still = pos, 0
					}
				}
				return len(hits) > 0 && tick > hits[0].tick+2 || tick > 20
			})
			if !c.late {
				if len(hits) != 1 || !hits[0].entity || still != 0 {
					t.Fatalf("hits %+v, still %d ticks, want one hit on the player at once", hits, still)
				}
				return
			}
			if len(hits) != 2 || !hits[0].entity || hits[1].entity || hits[1].tick != hits[0].tick || still != projectilePlayerHitDelay {
				t.Fatalf("hits %+v, still %d ticks, want the player's then the wall's in one tick after %d still ticks", hits, still, projectilePlayerHitDelay)
			}
		})
	}
}
