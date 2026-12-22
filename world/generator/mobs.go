package generator

import (
	"sync"

	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/worldgen/structure"
)

// mobStash holds the mobs worldgen placed in generated chunks until the server
// takes them on the chunk's first tick (world.MobGenerator). The world takes
// and drops the entry of a chunk generated only to be shown, or unloaded before
// its first tick; that chunk's next load generates it again for its mobs
// (world.MobRestorer), as one saved before its first tick and loaded after a
// restart is. It is safe for use by many goroutines at once.
type mobStash struct{ m sync.Map }

// put keeps the mobs of the chunk at pos, replacing what it had: a chunk
// generated again places the same mobs.
func (s *mobStash) put(pos mcdb.ChunkPos, spawns []structure.EntitySpawn) {
	if len(spawns) == 0 {
		return
	}
	mobs := make([]world.GeneratedMob, len(spawns))
	for i, e := range spawns {
		mobs[i] = world.GeneratedMob{
			Identifier: e.Identifier, Event: e.Event,
			X: float32(e.X), Y: float32(e.Y), Z: float32(e.Z), Yaw: e.Yaw,
			Persistent: e.Persistent, Source: e.Source,
			OneIn: e.OneIn, LootTable: e.LootTable, Variant: e.Variant,
		}
	}
	s.m.Store(pos, mobs)
}

// has reports whether the mobs of the chunk at pos are still kept.
func (s *mobStash) has(pos mcdb.ChunkPos) bool {
	_, ok := s.m.Load(pos)
	return ok
}

// take returns and forgets the mobs of the chunk at pos.
func (s *mobStash) take(pos mcdb.ChunkPos) []world.GeneratedMob {
	v, ok := s.m.LoadAndDelete(pos)
	if !ok {
		return nil
	}
	mobs, _ := v.([]world.GeneratedMob)
	return mobs
}
