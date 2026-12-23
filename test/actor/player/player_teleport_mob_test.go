package player_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/mcdb"
)

// TestTeleportMobOutOfUntickedChunk checks /tp moves a mob standing in a loaded chunk that does
// not tick at once, and that it then ticks where it went.
func TestTeleportMobOutOfUntickedChunk(t *testing.T) {
	t.Parallel()
	s := newShearScene(t)
	still, ticks := mcdb.ChunkPos{40, 0}, mcdb.ChunkPos{39, 0}
	for _, ticket := range []*world.Ticket{
		s.Dim.KeepLoaded(world.Chunks(still), false), s.Dim.KeepLoaded(world.Chunks(ticks), true),
	} {
		defer ticket.Release()
	}
	y := float32(s.at[1])
	o, ok := s.Host.SpawnMobEvent(s.Dim, entityname.ArmorStand, mgl32.Vec3{648.5, y, 8.5}, 0, "")
	if !ok {
		t.Fatal("no armour stand")
	}
	at := func(fn func(r *world.Region)) {
		regiontest.Run(s.Dim, ticks, fn)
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
		return recent && o.Entity() != nil && o.Entity().Region() == r
	})
	at(func(*world.Region) {
		if got := o.Entity().Chunk(); got != still {
			t.Fatalf("spawned in chunk %v", got)
		}
		to := mgl32.Vec3{632.5, y + 3, 8.5}
		if !s.HostIn.Target(o.Entity()).Teleport(s.Host, nil, to, world.Rotation{Yaw: 90}) {
			t.Fatal("not teleported")
		}
		if got := o.Entity().Position(); got != to || o.Entity().Chunk() != ticks {
			t.Fatalf("at %v in chunk %v, want %v in %v", got, o.Entity().Chunk(), to, ticks)
		}
	})
	wait("fell where it went", func(*world.Region) bool { return o.Entity().Position()[1] < y+3 })
}
