package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/mcdb"

	"github.com/helix-bedrock/helix-data/entityname"
)

// TestTeleportMobOutOfUntickedChunk checks /tp moves a mob standing in a loaded chunk that does
// not tick at once, and that it then ticks where it went.
func TestTeleportMobOutOfUntickedChunk(t *testing.T) {
	t.Parallel()
	s := newShearScene(t)
	still, ticks := mcdb.ChunkPos{40, 0}, mcdb.ChunkPos{39, 0}
	for _, ticket := range []*world.Ticket{
		s.d.KeepLoaded(world.Chunks(still), false), s.d.KeepLoaded(world.Chunks(ticks), true),
	} {
		defer ticket.Release()
	}
	y := float32(s.at[1])
	o, ok := s.p.s.SpawnMobEvent(s.d, entityname.ArmorStand, mgl32.Vec3{648.5, y, 8.5}, 0, "")
	if !ok {
		t.Fatal("no armour stand")
	}
	at := func(fn func(r *world.Region)) {
		regiontest.Run(s.d, ticks, fn)
	}
	wait := func(what string, cond func(r *world.Region) bool) {
		for range 400 {
			ok := false
			at(func(r *world.Region) { ok = cond(r) })
			if ok {
				return
			}
		}
		t.Fatalf("never %s", what)
	}
	wait("spawned", func(r *world.Region) bool {
		recent, _ := r.ChunkTicked(ticks)
		return recent && o.entity != nil && o.entity.Region() == r
	})
	at(func(*world.Region) {
		if got := o.entity.Chunk(); got != still {
			t.Fatalf("spawned in chunk %v", got)
		}
		to := mgl32.Vec3{632.5, y + 3, 8.5}
		if !(EntityTarget{e: o.entity}).Teleport(s.p.s, nil, to, world.Rotation{Yaw: 90}) {
			t.Fatal("not teleported")
		}
		if got := o.entity.Position(); got != to || o.entity.Chunk() != ticks {
			t.Fatalf("at %v in chunk %v, want %v in %v", got, o.entity.Chunk(), to, ticks)
		}
	})
	wait("fell where it went", func(*world.Region) bool { return o.entity.Position()[1] < y+3 })
}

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
