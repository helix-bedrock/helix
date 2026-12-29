package player

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/actor/vehicle"
	"github.com/helix-bedrock/helix/world"
)

// falling is an entity a test drops: what ticks it, its speed and its worked out move.
type falling struct {
	entity *world.Entity
	tick   func(*world.Entity)
	vel    *mgl32.Vec3
	next   *thought
}

// TestLandingBounce drops an item, a boat and a minecart 3 blocks on to slime and a bed, and
// compares the first two moves up after the landing with BDS 1.26.70's.
func TestLandingBounce(t *testing.T) {
	t.Parallel()
	item := func(p *Player, d *world.Dimension, feet mgl32.Vec3) falling {
		i := p.s.spawnItem(d, ItemStack{Name: "minecraft:stick", Count: 1},
			feet.Add(mgl32.Vec3{0, ItemHalfSize, 0}), mgl32.Vec3{}, dropPickupDelay, dropThrowTime)
		return falling{i.entity, i.tick, &i.body.Vel, &i.next}
	}
	boat := func(p *Player, d *world.Dimension, feet mgl32.Vec3) falling {
		// BDS puts a new boat this much lower.
		b := p.s.SpawnBoat(d, 0, false, feet.Sub(mgl32.Vec3{0, vehicle.BoatOffset, 0}), 0)
		return falling{b.entity, b.tick, &b.motion.Vel, &b.next}
	}
	cart := func(p *Player, d *world.Dimension, feet mgl32.Vec3) falling {
		m := p.s.SpawnMinecart(d, nameMinecart, feet.Add(mgl32.Vec3{0, vehicle.CartOffset, 0}))
		return falling{m.entity, m.tick, &m.cart.Vel, &m.next}
	}
	for _, c := range []struct {
		name, block string
		top         float32
		spawn       func(*Player, *world.Dimension, mgl32.Vec3) falling
		want        [2]float32
	}{
		{"item on slime", blockname.Slime, 1, item, [2]float32{0.4127, 0.3645}},
		{"item on a bed", blockname.Bed, 0.5625, item, [2]float32{0.2995, 0.2536}},
		{"boat on slime", blockname.Slime, 1, boat, [2]float32{0.3743, 0.3276}},
		{"boat on a bed", blockname.Bed, 0.5625, boat, [2]float32{0.2709, 0.2263}},
		{"minecart on slime", blockname.Slime, 1, cart, [2]float32{0.4160, 0.3760}},
		{"minecart on a bed", blockname.Bed, 0.5625, cart, [2]float32{0.3020, 0.2620}},
	} {
		t.Run(c.name, func(t *testing.T) {
			p, d, y := cartWorld(t, c.block, nil)
			var f falling
			var start mgl32.Vec3
			onRegion(d, func(*world.Region) {
				f = c.spawn(p, d, mgl32.Vec3{10.5, float32(y) + c.top + 3, 8.5})
				start = f.entity.Position()
			})
			waitRegion(t, d, func(*world.Region) bool { return f.entity.Region() != nil })
			onRegion(d, func(*world.Region) {
				// It may have fallen a few ticks since: back to the start.
				e := f.entity
				e.Apply(world.Movement{Pos: start, Rot: e.Rotation(), Tick: e.Tick()})
				*f.vel, *f.next = mgl32.Vec3{}, thought{}
				var got []float32
				for range 40 {
					from := e.Position()[1]
					f.tick(e)
					if up := e.Position()[1] - from; up > 0 || len(got) > 0 {
						got = append(got, up)
					}
					if len(got) == len(c.want) {
						break
					}
				}
				if len(got) < len(c.want) {
					t.Errorf("no bounce, moves up %v", got)
					return
				}
				for i, want := range c.want {
					if math.Abs(float64(got[i]-want)) > 1e-4 {
						t.Errorf("move %d up %.4f, want %.4f", i+1, got[i], want)
					}
				}
			})
		})
	}
}
