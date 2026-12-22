package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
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
		done := make(chan struct{})
		s.d.RunAt(ticks, func(r *world.Region) { fn(r); close(done) })
		<-done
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
		if !(EntityTarget{o.entity}).Teleport(s.p.s, nil, to, world.Rotation{Yaw: 90}) {
			t.Fatal("not teleported")
		}
		if got := o.entity.Position(); got != to || o.entity.Chunk() != ticks {
			t.Fatalf("at %v in chunk %v, want %v in %v", got, o.entity.Chunk(), to, ticks)
		}
	})
	wait("fell where it went", func(*world.Region) bool { return o.entity.Position()[1] < y+3 })
}
