package circuit

import (
	"testing"
	"unsafe"

	"github.com/helix-bedrock/redstone"
	"github.com/helix-bedrock/world/mcdb"
)

// TestParkingBound keeps at most the parts it may, the chunks that left last, and gives each
// chunk's back once.
func TestParkingBound(t *testing.T) {
	var p parking
	key := func(i int) parkedKey { return parkedKey{pos: mcdb.ChunkPos{int32(i), 0}} } //nolint:gosec // small
	for i := range 1000 {
		p.put(key(i), make([]redstone.State, 10), 100)
		// A chunk that comes and goes takes a new turn and is counted once.
		p.put(key(0), make([]redstone.State, 10), 100)
	}
	if p.parts > 100 || len(p.chunks) != 10 {
		t.Fatalf("%d parts in %d chunks kept, want at most 100 in 10", p.parts, len(p.chunks))
	}
	if len(p.order) > 2*len(p.chunks)+64 {
		t.Fatalf("%d turns kept for %d chunks", len(p.order), len(p.chunks))
	}
	if p.take(key(1)) != nil || len(p.take(key(999))) != 10 || p.take(key(999)) != nil || len(p.take(key(0))) != 10 {
		t.Fatal("the wrong chunks were kept")
	}
	if p.parts != 80 {
		t.Fatalf("%d parts left, want 80", p.parts)
	}
	if size := unsafe.Sizeof(redstone.State{}); size > 48 {
		t.Fatalf("a kept part takes %d bytes, want at most 48", size)
	}
}

// TestFarUnmark forgets a chunk without circuits of its own only when no marked one is beside it.
func TestFarUnmark(t *testing.T) {
	f := &farDim{running: chunkBits{}, seen: chunkBits{}}
	a, b := mcdb.ChunkPos{-1, 31}, mcdb.ChunkPos{0, 31}
	if !f.mark(a) || f.mark(a) || !f.mark(b) {
		t.Fatal("mark did not tell new chunks from noted ones")
	}
	f.unmark(b)
	if !f.marked(b) {
		t.Fatal("forgot a chunk a line may run into")
	}
	f.running.remove(a)
	f.unmark(b)
	if f.marked(b) || f.marked(a) {
		t.Fatal("kept a chunk with nothing beside it")
	}
}
