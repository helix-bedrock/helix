package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"

	"github.com/helix-bedrock/helix/world"
)

// TestMinecartPullsMob puts a pig against a minecart: the cart takes it on board, carries
// it in its seat, and lets it go when the cart breaks.
func TestMinecartPullsMob(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, "minecraft:stone", nil)
	p.s.setUpMobs()
	at := mgl32.Vec3{8.5, float32(y) + 1.5, 8.5}
	m := p.s.SpawnMinecart(d, nameMinecart, at)
	var o *Mob
	var ok bool
	onRegion(d, func(*world.Region) {
		o, ok = p.s.SpawnMobEvent(d, "minecraft:pig", mgl32.Vec3{9.2, float32(y + 1), 8.5}, 0, "")
	})
	if !ok {
		t.Skip("no pig")
	}
	waitRegion(t, d, func(*world.Region) bool { return o.m.Vehicle() != behavior.NoID })
	var fail string
	onRegion(d, func(r *world.Region) {
		switch {
		case o.m.Vehicle() != behavior.ID(m.entity.UniqueID()):
			fail = "the pig rides something else"
		case !m.seats.Has(o.m):
			fail = "the cart has no seat for the pig"
		}
		pos, cart := o.m.Pos(), m.entity.Position()
		if dx, dz := pos.X-cart[0], pos.Z-cart[2]; dx*dx+dz*dz > 0.25 {
			fail = "the pig is not in its seat"
		}
		m.Break(r, false)
	})
	if fail != "" {
		t.Fatal(fail)
	}
	onRegion(d, func(*world.Region) {
		if o.m.Vehicle() != behavior.NoID {
			fail = "the pig still rides after the cart broke"
		}
	})
	if fail != "" {
		t.Fatal(fail)
	}
	// A cart whose save names the pig as its rider takes it back without touching it.
	far := p.s.SpawnMinecart(d, nameMinecart, mgl32.Vec3{3.5, float32(y) + 1.5, 3.5})
	onRegion(d, func(*world.Region) { far.awayIDs, far.awayTicks = []int64{int64(o.m.ID())}, reseatTicks })
	waitRegion(t, d, func(*world.Region) bool { return o.m.Vehicle() == behavior.ID(far.entity.UniqueID()) })
}
