package player

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/mcdb"
)

// flyer is one projectile of a flight scene: its kind, where it starts (height above the
// ground) and its velocity.
type flyer struct {
	id      string
	at, vel mgl32.Vec3
	// global is set for one that ticks anywhere, as what a player throws.
	global bool
}

// flightHit is a projectile of a scene hitting another: which kind it was, where, and in
// which tick of the scene's flight.
type flightHit struct {
	id   string
	pos  mgl32.Vec3
	tick int
}

// flyScene adds the projectiles of flights to the world in order, lets them fly for ticks and
// returns the hits on entities and where each ended. All start in the same tick.
func flyScene(t *testing.T, ticks int, flights ...flyer) (hits []flightHit, ends []*Projectile, y float32) {
	t.Helper()
	tick := 0
	p, d := apiWorld(t, func(s *Setup) {
		err := OnProjectileHit(s, func(e *ProjectileHitEvent) {
			if e.Entity != nil {
				hits = append(hits, flightHit{id: e.Projectile.spec.ID, pos: e.Pos.Sub(mgl32.Vec3{0, y, 0}), tick: tick})
			}
		}, Normal)
		if err != nil {
			t.Fatal(err)
		}
	})
	y = 50
	way := d.KeepLoaded(world.Chunks(mcdb.ChunkPos{0, 0}, mcdb.ChunkPos{1, 0}, mcdb.ChunkPos{2, 0}, mcdb.ChunkPos{3, 0}), true)
	t.Cleanup(way.Release)
	waitRegion(t, d, func(r *world.Region) bool {
		for x := int32(0); x < 4; x++ {
			if ticks, ok := r.ChunkTicked(mcdb.ChunkPos{x, 0}); !ok || !ticks {
				return false
			}
		}
		return true
	})
	freeze(d)
	// The scenes were measured on BDS with more projectile places than entities ticking, so
	// that the ticked order decides (world.Region.flightOrder): 16 projectiles added and
	// removed leave their places in the lists.
	var spare []*Projectile
	onRegion(d, func(*world.Region) {
		spec, _ := p.s.projectileSpec(nameSnowball, "")
		spec.Gravity = 0
		for range 16 {
			o := p.s.newProjectile(spec, mgl32.Vec3{56, 200, 8}, mgl32.Vec3{1}, 1, nil)
			o.vel = mgl32.Vec3{}
			o.add(d)
			spare = append(spare, o)
		}
	})
	onRegion(d, func(*world.Region) {
		for _, o := range spare {
			o.remove(o.entity)
		}
	})
	onRegion(d, func(*world.Region) {})
	onRegion(d, func(*world.Region) {
		for _, f := range flights {
			spec, ok := p.s.projectileSpec(f.id, "")
			if !ok {
				t.Errorf("no %s", f.id)
				return
			}
			spec.Gravity = 0
			o := p.s.newProjectile(spec, f.at.Add(mgl32.Vec3{0, y, 0}), mgl32.Vec3{1}, 1, nil)
			o.vel, o.global = f.vel, f.global
			o.add(d)
			ends = append(ends, o)
		}
	})
	waitRegion(t, d, func(*world.Region) bool {
		if len(ends) != len(flights) || ends[0].age > 0 || ends[0].gone {
			tick++
		}
		return tick >= ticks || len(ends) != len(flights)
	})
	onRegion(d, func(*world.Region) {})
	return hits, ends, y
}

// TestArrowMeetsWindCharge is helix-bedrock/helix#63: an arrow and a wind charge 5 blocks apart
// fly at each other, faster than that. As measured on BDS 1.26.70, in one chunk the older one flies
// first, so the arrow only hits the charge when it is the older one.
func TestArrowMeetsWindCharge(t *testing.T) {
	t.Parallel()
	arrow := flyer{id: nameArrow, at: mgl32.Vec3{5.5, 0.15, 8.5}, vel: mgl32.Vec3{20, 0, 0}}
	charge := flyer{id: entityname.WindChargeProjectile, at: mgl32.Vec3{10.5, 0, 8.5}, vel: mgl32.Vec3{-7, 0, 0}}
	t.Run("arrow first", func(t *testing.T) {
		t.Parallel()
		hits, _, _ := flyScene(t, 2, arrow, charge)
		if len(hits) != 1 || hits[0].id != nameArrow || math.Abs(float64(hits[0].pos[0]-10.34)) > 0.01 {
			t.Fatalf("hits %+v, want the arrow's at x 10.34", hits)
		}
	})
	t.Run("charge first", func(t *testing.T) {
		t.Parallel()
		if hits, _, _ := flyScene(t, 2, charge, arrow); len(hits) != 0 {
			t.Fatalf("hits %+v, want none: the charge was past the arrow when it flew", hits)
		}
	})
	// One a player threw flies after those that are not, whichever is older: measured on BDS
	// 1.26.70 with a thrown snowball and a summoned wind charge in one chunk.
	t.Run("thrown arrow", func(t *testing.T) {
		t.Parallel()
		thrown := arrow
		thrown.global = true
		for _, flights := range [][]flyer{{thrown, charge}, {charge, thrown}} {
			if hits, _, _ := flyScene(t, 2, flights...); len(hits) != 0 {
				t.Fatalf("hits %+v, want none: the charge flew first", hits)
			}
		}
	})
	// The chunks of a ticking ticket keep their order: the first one's entities fly first,
	// whichever is older.
	t.Run("chunk border", func(t *testing.T) {
		t.Parallel()
		a, c := arrow, charge
		a.at[0], c.at[0] = 13.5, 18.5
		if hits, _, _ := flyScene(t, 2, c, a); len(hits) != 1 || hits[0].id != nameArrow {
			t.Fatalf("hits %+v, want the arrow's", hits)
		}
	})
}

// TestPearlAndWindChargeTogether is the other half of helix-bedrock/helix#63: a pearl and a wind
// charge start at one place with one velocity. The pearl hits the charge in the first tick
// either way, as measured on BDS 1.26.70: where both start when it flew first, and at the
// charge's new place when the charge did. In a chunk the older one flies first; of two a
// player threw, the newer.
func TestPearlAndWindChargeTogether(t *testing.T) {
	t.Parallel()
	at, vel := mgl32.Vec3{4.5, 0, 8.5}, mgl32.Vec3{20, 0, 0}
	pearl, charge := flyer{id: nameEnderPearl, at: at, vel: vel}, flyer{id: entityname.WindChargeProjectile, at: at, vel: vel}
	thrownPearl, thrownCharge := pearl, charge
	thrownPearl.global, thrownCharge.global = true, true
	for _, c := range []struct {
		name    string
		flights []flyer
		x       float64
	}{
		{"pearl first", []flyer{pearl, charge}, 4.5}, {"charge first", []flyer{charge, pearl}, 24.34},
		{"thrown, pearl first", []flyer{thrownPearl, thrownCharge}, 24.34}, {"thrown, charge first", []flyer{thrownCharge, thrownPearl}, 4.5},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			hits, ends, _ := flyScene(t, 2, c.flights...)
			if len(hits) != 1 || hits[0].id != nameEnderPearl || math.Abs(float64(hits[0].pos[0])-c.x) > 0.01 || hits[0].tick > 1 {
				t.Fatalf("hits %+v, want the pearl's at x %v in the first tick", hits, c.x)
			}
			for _, o := range ends {
				if o.gone != (o.spec.ID == nameEnderPearl) {
					t.Errorf("%s gone %v", o.spec.ID, o.gone)
				}
			}
		})
	}
}

// TestFarMoverIsNotFound checks that a projectile misses a wind charge that flew into its way
// in the same tick from a chunk its path does not touch, and hits one that came from a chunk
// it does, both as measured on BDS 1.26.70: a chunk's list of entities changes between ticks.
func TestFarMoverIsNotFound(t *testing.T) {
	t.Parallel()
	arrow := flyer{id: nameArrow, at: mgl32.Vec3{31.5, 0.15, 8.5}, vel: mgl32.Vec3{-10, 0, 0}}
	for _, c := range []struct {
		name string
		from float32
		want int
	}{{"from the next chunk", 10.5, 0}, {"from the same chunk", 18.5, 1}} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			charge := flyer{id: entityname.WindChargeProjectile, at: mgl32.Vec3{c.from, 0, 8.5}, vel: mgl32.Vec3{26 - c.from, 0, 0}}
			if hits, _, _ := flyScene(t, 1, charge, arrow); len(hits) != c.want {
				t.Fatalf("hits %+v, want %d", hits, c.want)
			}
		})
	}
}

// TestBouncedHitsNothingElse checks that an arrow that bounced off a fireball flies through the next one
// in its way, as one that bounced off a shulker does on BDS 1.26.70.
func TestBouncedHitsNothingElse(t *testing.T) {
	t.Parallel()
	ahead := flyer{id: entityname.Fireball, at: mgl32.Vec3{8.5, 0, 8.5}}
	behind := flyer{id: entityname.Fireball, at: mgl32.Vec3{5.5, 0, 8.5}}
	arrow := flyer{id: nameArrow, at: mgl32.Vec3{7, 0.15, 8.5}, vel: mgl32.Vec3{1, 0, 0}}
	hits, ends, _ := flyScene(t, 30, ahead, behind, arrow)
	if x := ends[2].entity.Position()[0]; len(hits) != 1 || x > 6 {
		t.Fatalf("hits %+v, ends at x %v, want one hit and the arrow in the second fireball", hits, x)
	}
}

// TestProjectileTargets checks which kinds of projectile others hit and which they fly through,
// as measured on BDS 1.26.70.
func TestProjectileTargets(t *testing.T) {
	t.Parallel()
	p := testPlayer(t)
	entity := func(id string) *world.Entity {
		spec, ok := p.s.projectileSpec(id, "")
		if !ok {
			t.Fatalf("no %s", id)
		}
		o := p.s.newProjectile(spec, mgl32.Vec3{}, mgl32.Vec3{1}, 1, nil)
		return new(world.Dimension).NewEntity(o.config(1, 1, mgl32.Vec3{}, world.Rotation{}))
	}
	for _, by := range []string{nameArrow, nameEnderPearl, entityname.Fireball, entityname.WindChargeProjectile} {
		wind := by == entityname.WindChargeProjectile
		shot := entity(by).Owner().(*Projectile)
		for id, want := range map[string]bool{
			entityname.WindChargeProjectile: !wind, entityname.BreezeWindChargeProjectile: !wind, entityname.Fireball: true,
			entityname.WitherSkull: true, entityname.ShulkerBullet: true, entityname.LlamaSpit: true, nameArrow: false, nameEnderPearl: false,
			nameSnowball: false, entityname.SmallFireball: false, entityname.DragonFireball: false, entityname.ThrownTrident: false,
		} {
			if got := shot.mayHit(entity(id)); got != want {
				t.Errorf("%s hits %s: %v, want %v", by, id, got, want)
			}
		}
	}
}
