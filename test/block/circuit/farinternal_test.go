package circuit_test

import (
	"testing"
	"unsafe"

	"github.com/helix-bedrock/helix/block/circuit"
	"github.com/helix-bedrock/helix/internal/inside"
	"github.com/helix-bedrock/redstone"
	"github.com/helix-bedrock/world/mcdb"
)

// TestParkingBound keeps at most the parts it may, the chunks that left last, and gives each
// chunk's back once.
func TestParkingBound(t *testing.T) {
	p := circuit.InsideParking(inside.Open())
	key := func(i int) mcdb.ChunkPos { return mcdb.ChunkPos{int32(i), 0} } //nolint:gosec // small
	for i := range 1000 {
		p.Put(key(i), make([]redstone.State, 10), 100)
		// A chunk that comes and goes takes a new turn and is counted once.
		p.Put(key(0), make([]redstone.State, 10), 100)
	}
	parts, chunks, turns := p.Kept()
	if parts > 100 || chunks != 10 {
		t.Fatalf("%d parts in %d chunks kept, want at most 100 in 10", parts, chunks)
	}
	if turns > 2*chunks+64 {
		t.Fatalf("%d turns kept for %d chunks", turns, chunks)
	}
	if p.Take(key(1)) != nil || len(p.Take(key(999))) != 10 || p.Take(key(999)) != nil || len(p.Take(key(0))) != 10 {
		t.Fatal("the wrong chunks were kept")
	}
	if parts, _, _ := p.Kept(); parts != 80 {
		t.Fatalf("%d parts left, want 80", parts)
	}
	if size := unsafe.Sizeof(redstone.State{}); size > 48 {
		t.Fatalf("a kept part takes %d bytes, want at most 48", size)
	}
}

// TestFarUnmark forgets a chunk without circuits of its own only when no marked one is beside it.
func TestFarUnmark(t *testing.T) {
	f := circuit.InsideFar(inside.Open())
	a, b := mcdb.ChunkPos{-1, 31}, mcdb.ChunkPos{0, 31}
	if !f.Mark(a) || f.Mark(a) || !f.Mark(b) {
		t.Fatal("mark did not tell new chunks from noted ones")
	}
	f.Unmark(b)
	if !f.Marked(b) {
		t.Fatal("forgot a chunk a line may run into")
	}
	f.Remove(a)
	f.Unmark(b)
	if f.Marked(b) || f.Marked(a) {
		t.Fatal("kept a chunk with nothing beside it")
	}
}
