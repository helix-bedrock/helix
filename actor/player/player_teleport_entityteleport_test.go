package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/mcdb"
)

// TestTeleportRiddenBoatFar checks /tp of a boat a player sits in to a chunk its region does not hold: the player
// gets off, and no seat waits for it in the boat that arrives.
func TestTeleportRiddenBoatFar(t *testing.T) {
	t.Parallel()
	p, d, y := poolWorld(t)
	p.gameMode, p.flush = GameModeSurvival, func() {}
	b := p.s.SpawnBoat(d, 0, true, mgl32.Vec3{8, float32(y) + 1, 8}, 0)
	waitRegion(t, d, func(r *world.Region) bool { return b.entity.Region() == r })
	far := mcdb.ChunkPos{200, 0}
	defer d.KeepLoaded(world.Chunks(far), true).Release()
	runIn(t, d, func(*world.Region) {
		mount(b, p)
		if p.vehicle != seatOwner(b) {
			t.Error("not in the boat")
		}
		if !(EntityTarget{e: b.entity}).Teleport(p.s, nil, mgl32.Vec3{200*16 + 8, float32(y) + 1, 8}, world.Rotation{}) {
			t.Error("not teleported")
		}
		if p.vehicle != nil {
			t.Error("still in the boat")
		}
	})
	var there *Boat
	regiontest.Wait(t, d, far, func(r *world.Region) bool {
		for _, e := range r.AppendEntities(nil) {
			if o, ok := e.Owner().(*Boat); ok {
				there = o
			}
		}
		return there != nil
	})
	regiontest.Run(d, far, func(*world.Region) {
		if seatsHeld(there) {
			t.Errorf("the boat that arrived keeps a seat for %v", *there.away())
		}
	})
}
