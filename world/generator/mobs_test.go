package generator

import (
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/worldgen/structure"
)

// TestChunkSet checks that a chunkSet has just the chunks added, on both sides of 0, and forgets
// a square for one that takes its place without taking its chunks for that one's.
func TestChunkSet(t *testing.T) {
	var s chunkSet
	if s.has(mcdb.ChunkPos{}) {
		t.Error("an empty set has a chunk")
	}
	added := func(x, z int32) bool { return (x*7+z*3)%5 == 0 }
	const reach = 40
	for x := int32(-reach); x < reach; x++ {
		for z := int32(-reach); z < reach; z++ {
			if added(x, z) {
				s.add(mcdb.ChunkPos{x, z})
			}
		}
	}
	for x := int32(-reach); x < reach; x++ {
		for z := int32(-reach); z < reach; z++ {
			if got := s.has(mcdb.ChunkPos{x, z}); got != added(x, z) {
				t.Fatalf("chunk %d %d: %v", x, z, got)
			}
		}
	}
	const wide = 1 << (setSideBits + setSquareBits)
	if s.has(mcdb.ChunkPos{wide, 0}) {
		t.Error("a chunk is taken for another one that shares its place")
	}
	s.add(mcdb.ChunkPos{wide, 0})
	if s.has(mcdb.ChunkPos{0, 0}) || !s.has(mcdb.ChunkPos{wide, 0}) {
		t.Error("the later square did not take the place")
	}
}

// TestMobStashKnown checks which chunks need generating again for their mobs: those that had some,
// once these are taken, and those never generated.
func TestMobStashKnown(t *testing.T) {
	var s mobStash
	empty, full, never := mcdb.ChunkPos{1, 2}, mcdb.ChunkPos{1, 3}, mcdb.ChunkPos{1, 4}
	s.put(empty, nil)
	s.put(full, make([]structure.EntitySpawn, 2))
	for _, w := range []struct {
		pos  mcdb.ChunkPos
		mobs int
		ok   bool
	}{{empty, 0, true}, {full, 2, true}, {never, 0, false}, {empty, 0, true}, {full, 0, false}} {
		if mobs, ok := s.take(w.pos); len(mobs) != w.mobs || ok != w.ok {
			t.Errorf("chunk %v: %d mobs, known %v, want %d, %v", w.pos, len(mobs), ok, w.mobs, w.ok)
		}
	}
}

// TestMobStashKeepsLast checks that the mobs of mobsKept chunks are kept, and no more: the oldest go
// first, and a chunk made again counts as new.
func TestMobStashKeepsLast(t *testing.T) {
	var s mobStash
	at := func(i int) mcdb.ChunkPos { return mcdb.ChunkPos{int32(i), 0} } //nolint:gosec // few chunks
	for i := range mobsKept {
		s.put(at(i), make([]structure.EntitySpawn, 1))
	}
	s.put(at(0), make([]structure.EntitySpawn, 2)) // again: the place of its first put goes, not it
	s.put(at(mobsKept), make([]structure.EntitySpawn, 1))
	for _, w := range []struct{ chunk, mobs int }{{0, 2}, {1, 0}, {2, 1}, {mobsKept, 1}} {
		if mobs, ok := s.take(at(w.chunk)); len(mobs) != w.mobs || ok != (w.mobs > 0) {
			t.Errorf("chunk %d: %d mobs, known %v, want %d", w.chunk, len(mobs), ok, w.mobs)
		}
	}
	if n := len(s.kept); n > mobsKept {
		t.Errorf("%d chunks are kept, want at most %d", n, mobsKept)
	}
}

// TestCacheExpectsPlayers checks that a cache makes room once for each player who comes, and again
// after it was made anew, but not for one who leaves.
func TestCacheExpectsPlayers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const across = 17
		var room []int
		c := idleCache[int]{make: func() *int { return new(int) }, shrink: func(*int, int) {}, expect: func(_ *int, n int) { room = append(room, n) }}
		for _, players := range []int{1, 2, 1, 2} {
			c.setPlayers(players, players*across)
			c.get()
			c.get()
		}
		if want := []int{across, 2 * across, 2 * across}; !slices.Equal(room, want) {
			t.Errorf("made room for views %v chunks wide, want %v", room, want)
		}
		c.setPlayers(0, 0)
		time.Sleep(3 * cacheIdle)
		c.setPlayers(1, across)
		if c.get(); len(room) != 4 || room[3] != across {
			t.Errorf("a new cache made room for %v", room)
		}
		c.setPlayers(0, 0)
		time.Sleep(3 * cacheIdle)
	})
}

// TestCacheStaysForPlayers checks that a generator keeps its cache while a player is in the
// dimension, however long no chunk is made, shrinks it to what they need, and drops it once the
// last one has left.
func TestCacheStaysForPlayers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const across = 17
		made := 0
		var shrunk atomic.Int64 // across, as the cache was told last
		c := idleCache[int]{make: func() *int { made++; return new(int) }, shrink: func(_ *int, n int) { shrunk.Store(int64(n)) }}
		c.setPlayers(1, across)
		c.get()
		time.Sleep(cacheIdle + time.Second)
		if c.get(); shrunk.Load() != 0 {
			t.Error("the cache shrank in use")
		}
		time.Sleep(10*cacheIdle + time.Second)
		if c.get(); made != 1 {
			t.Errorf("the cache was made %d times with a player there", made)
		}
		if n := shrunk.Load(); n != across {
			t.Errorf("the cache shrank to views %d chunks wide, want %d", n, across)
		}
		c.setPlayers(0, 0)
		time.Sleep(cacheIdle / 2)
		if c.get(); made != 1 {
			t.Error("the cache went as soon as the player left")
		}
		time.Sleep(3 * cacheIdle)
		c.mu.Lock()
		dropped := c.c == nil
		c.mu.Unlock()
		if !dropped {
			t.Error("the cache is still there with nobody in the dimension")
		}
		if c.get(); made != 2 {
			t.Errorf("the cache was made %d times", made)
		}
		time.Sleep(3 * cacheIdle)
	})
}
