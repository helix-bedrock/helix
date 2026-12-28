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
// its first tick; when that chunk had mobs, its first tick generates it again for them
// (world.MobRestorer), as one saved before its first tick and loaded after a
// restart is, or one a region and a view generated at once. It is safe for use by many goroutines at once.
type mobStash struct {
	m sync.Map
	// none are the chunks generated without a mob.
	none chunkSet
}

// put keeps the mobs of the chunk at pos, replacing what it had: a chunk
// generated again places the same mobs.
func (s *mobStash) put(pos mcdb.ChunkPos, spawns []structure.EntitySpawn) {
	if mobs := s.made(pos, spawns); mobs != nil {
		s.m.Store(pos, mobs)
	}
}

// made returns the mobs worldgen placed in the chunk at pos, and remembers a chunk without any.
func (s *mobStash) made(pos mcdb.ChunkPos, spawns []structure.EntitySpawn) []world.GeneratedMob {
	if len(spawns) == 0 {
		s.none.add(pos)
		return nil
	}
	mobs := make([]world.GeneratedMob, len(spawns))
	for i, e := range spawns {
		mobs[i] = world.GeneratedMob{
			Identifier: e.Identifier, Event: e.Event,
			X: float32(e.X), Y: float32(e.Y), Z: float32(e.Z), Yaw: e.Yaw,
			Persistent: e.Persistent, Source: e.Source,
			OneIn: e.OneIn, LootTable: e.LootTable, Variant: e.Variant, Saved: e.NBT,
		}
	}
	return mobs
}

// take returns and forgets the mobs of the chunk at pos. ok is false when they are not known: not
// kept, and the chunk may have some.
func (s *mobStash) take(pos mcdb.ChunkPos) (mobs []world.GeneratedMob, ok bool) {
	v, ok := s.m.LoadAndDelete(pos)
	if !ok {
		return nil, s.none.has(pos)
	}
	mobs, ok = v.([]world.GeneratedMob)
	return mobs, ok
}

const (
	// setSquareBits is the size of a chunkSet's squares, as a power of two: 8 chunks wide and
	// deep, one bit of a uint64 for each.
	setSquareBits = 3
	// setSideBits is how many squares wide and deep a chunkSet is before one takes the place of
	// another, as a power of two: 512 chunks, in 64 KB.
	setSideBits = 6
)

// chunkSet remembers chunks in a fixed amount of memory. It forgets those of a square when one
// that shares its place comes, so a chunk it does not have may have been added before; one it
// has was. The zero value is empty. It is safe for concurrent use.
type chunkSet struct {
	mu sync.Mutex
	// squares holds square (x, z) at x and z modulo the side; nil until the first add.
	squares []setSquare
}

// setSquare is the chunks a chunkSet has of one square.
type setSquare struct {
	// x and z are the square's coordinates: its chunks' shifted by setSquareBits.
	x, z int32
	// has is a bit for each chunk, by x, then z.
	has uint64
}

// at returns the coordinates of the square of pos, its place in squares and the bit of pos.
func (*chunkSet) at(pos mcdb.ChunkPos) (x, z int32, place int, bit uint64) {
	const side, square = 1<<setSideBits - 1, 1<<setSquareBits - 1
	x, z = pos[0]>>setSquareBits, pos[1]>>setSquareBits
	return x, z, int(x&side<<setSideBits | z&side), 1 << (pos[0]&square<<setSquareBits | pos[1]&square)
}

// add puts pos in the set.
func (s *chunkSet) add(pos mcdb.ChunkPos) {
	x, z, place, bit := s.at(pos)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.squares == nil {
		s.squares = make([]setSquare, 1<<(2*setSideBits))
	}
	q := &s.squares[place]
	if q.x != x || q.z != z {
		*q = setSquare{x: x, z: z}
	}
	q.has |= bit
}

// has reports whether pos is in the set.
func (s *chunkSet) has(pos mcdb.ChunkPos) bool {
	x, z, place, bit := s.at(pos)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.squares == nil {
		return false
	}
	q := s.squares[place]
	return q.x == x && q.z == z && q.has&bit != 0
}
