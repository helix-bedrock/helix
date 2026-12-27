package player

import (
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// targetPile puts a cow, a boat, a minecart, an end crystal, a wind charge and pile stuck
// arrows by a flight path where the player stands and returns an arrow to fly along it and the
// flight's ends.
func targetPile(tb testing.TB, pile int) (*Player, *world.Dimension, *Projectile, mgl32.Vec3, mgl32.Vec3) {
	p, d := machineWorld(tb)
	p.s.setUpMobs()
	freeze(d)
	arrow, ok := p.s.ProjectileSpec(entityname.Arrow)
	charge, ok2 := p.s.ProjectileSpec(entityname.WindChargeProjectile)
	if !ok || !ok2 {
		tb.Fatal("no arrow or wind charge")
	}
	var from, to, pos mgl32.Vec3
	var at cube.Pos
	arrows := make([]*Projectile, pile)
	onRegion(d, func(r *world.Region) {
		feet := p.entity.Position()
		x, z := int(feet[0]), int(feet[2])
		fx, fz := float32(x), float32(z)
		y := surface(r, p.s.reg.Blocks.Air(), x, z)
		at, pos = cube.Pos{x, y - 1, z}, mgl32.Vec3{fx + 0.5, float32(y), fz + 0.5}
		from, to = mgl32.Vec3{fx - 2.5, float32(y) + 1, fz + 0.5}, mgl32.Vec3{fx + 2.5, float32(y) + 1, fz + 0.5}
		for i := range arrows {
			arrows[i] = p.s.newProjectile(arrow, pos, mgl32.Vec3{0, -1, 0}, 1, nil)
			arrows[i].add(d)
		}
		p.s.newProjectile(charge, pos.Add(mgl32.Vec3{0, 2, 0}), mgl32.Vec3{0, 0, 0.01}, 0.01, nil).add(d)
		for i, typ := range []string{entityname.Boat, entityname.Minecart, entityname.EnderCrystal} {
			if _, ok := p.s.placeActor(d, typ, pos.Add(mgl32.Vec3{float32(i) - 1, 0, 1}), 0, ""); !ok {
				tb.Fatalf("no %s", typ)
			}
		}
	})
	if _, ok := p.s.SpawnMob(d, entityname.Cow, pos.Add(mgl32.Vec3{1, 0, 0}), 0); !ok {
		tb.Fatal("no cow")
	}
	waitRegion(tb, d, func(r *world.Region) bool { return arrows[pile-1].entity.Region() == r })
	var t *Projectile
	onRegion(d, func(r *world.Region) {
		for _, a := range arrows {
			a.lie(at, pos)
		}
		t = p.s.newProjectile(arrow, from, to.Sub(from), to.Sub(from).Len(), nil)
	})
	return p, d, t, from, to
}

// TestFlightFindsSameTargets checks that a flight's search through the index of projectile
// targets finds what filtering every entity by the chunks finds, in the same order.
func TestFlightFindsSameTargets(t *testing.T) {
	_, d, arrow, from, to := targetPile(t, 50)
	onRegion(d, func(r *world.Region) {
		arrow.planFlight(r, from, to)
		var want []*world.Entity
		lo, hi := minVec(from, to), maxVec(from, to)
		for _, o := range r.AppendEntitiesIn(nil, lo[0]-projectileScan, lo[2]-projectileScan, hi[0]+projectileScan, hi[2]+projectileScan) {
			if targetKind(o.Owner()) && arrow.mayHit(o) {
				want = append(want, o)
			}
		}
		if !slices.Equal(arrow.found, want) {
			t.Fatalf("found %d targets, want %d in the same order", len(arrow.found), len(want))
		}
		kinds := map[string]bool{}
		for _, o := range want {
			switch o.Owner().(type) {
			case *Mob:
				kinds["mob"] = true
			case *Boat:
				kinds["boat"] = true
			case *Minecart:
				kinds["minecart"] = true
			case *EndCrystal:
				kinds["crystal"] = true
			case *Projectile:
				kinds["projectile"] = true
			}
		}
		// This world's player has no owner, so it is no target; test/actor/player's
		// TestProjectilePushesPlayer has projectiles hit a player.
		if len(kinds) != 5 || len(want) != 5 {
			t.Fatalf("targets %v (%d), want a cow, boat, minecart, crystal and wind charge", kinds, len(want))
		}
	})
}

// BenchmarkFlightByPile is one flight's search past a pile of stuck arrows, a cow and a wind
// charge.
func BenchmarkFlightByPile(b *testing.B) {
	_, d, arrow, from, to := targetPile(b, 500)
	onRegion(d, func(r *world.Region) {
		b.ReportAllocs()
		for b.Loop() {
			arrow.planFlight(r, from, to)
		}
	})
}
