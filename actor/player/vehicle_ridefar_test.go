package player

import (
	"sync/atomic"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/mcdb"
)

// zonedRider is a player in d at pos with chunk zones, as one with a client, so it goes to another region the way
// players do. Its tick there runs input.
func zonedRider(t *testing.T, s *Host, d *world.Dimension, pos mgl32.Vec3, input func(p *Player)) *Player {
	t.Helper()
	p := testPlayer(t)
	p.s, p.dim, p.flush = s, d, func() {}
	p.uniqueID, p.runtimeID = s.newUniqueID(), s.runtimeIDs.Add(1)
	p.viewer = d.AddViewer(func(packet.Packet) {}, func() {})
	t.Cleanup(p.viewer.Close)
	p.setRadius(2)
	p.moveZones(pos)
	c := p.entityConfig(pos, world.Rotation{})
	c.Think, c.Spawn, c.Removed, c.SavePlayer = nil, nil, nil, nil
	c.Input = func(*world.Entity) { input(p) }
	p.entity = d.NewEntity(c)
	d.Add(p.entity)
	waitRegion(t, d, func(r *world.Region) bool { return p.entity.Region() == r })
	return p
}

// TestRideFar checks that everyone on a vehicle arrives with it when its driver's client puts it far away in one
// input, into another region: they and the vehicle cross apart, and a rider's own tick comes at another time.
func TestRideFar(t *testing.T) {
	t.Parallel()
	for _, typ := range []string{entityname.Boat, entityname.Horse} {
		t.Run(typ, func(t *testing.T) {
			t.Parallel()
			testRideFar(t, typ)
		})
	}
}

func testRideFar(t *testing.T, typ string) {
	owner, d, y := poolWorld(t)
	owner.s.handlers.movement = applyMovement
	at := mgl32.Vec3{12, float32(y) + 1, 12}
	v := farVehicle(t, owner, d, typ, at)
	e := v.rideEntity()
	far := mcdb.ChunkPos{200, 0}
	defer d.KeepLoaded(world.Chunks(far), true).Release()
	regiontest.Wait(t, d, far, func(r *world.Region) bool { _, ok := r.ChunkTicked(far); return ok })
	to := mgl32.Vec3{200*16 + 8, float32(y) + 1, 8}
	// Everyone on it sends an input each tick, also those who come after it: only the driver's moves it.
	var gone atomic.Bool
	input := func(p *Player) {
		if gone.Load() {
			driveTo(p, e, to)
		}
	}
	riders := []*Player{zonedRider(t, owner.s, d, at, input)}
	if typ == entityname.Boat {
		riders = append(riders, zonedRider(t, owner.s, d, at, input))
	}
	runIn(t, d, func(*world.Region) {
		for _, p := range riders {
			if !v.riders().Add(p) {
				t.Error("no seat")
			}
			p.vehicle = v
		}
	})
	gone.Store(true)
	// Each crosses in its own time, so ticks count only once all are there; one let off never comes.
	ticks := 0
	regiontest.Wait(t, d, far, func(r *world.Region) bool {
		if e.Region() != r {
			return false
		}
		for _, p := range riders {
			if v.riders().Has(p) && p.entity.Region() != r {
				return false
			}
		}
		ticks++
		return ticks > 10
	})
	regiontest.Run(d, far, func(r *world.Region) {
		if n := len(v.riders().Riders()); n != len(riders) {
			t.Errorf("%d of %d still ride", n, len(riders))
		}
		for i, p := range riders {
			if p.entity.Region() != r || p.vehicle != v {
				t.Errorf("rider %d is in region %p of %p, riding %v", i, p.entity.Region(), r, p.vehicle != nil)
			}
		}
	})
}
