package world

import (
	"slices"
	"testing"

	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
)

// TestTickListsAreNotShared checks that a list a generator gave a chunk itself is never written to
// again, that the one it was lent comes back empty, and that a snapshot in memory used before
// lists its own ticks only.
func TestTickListsAreNotShared(t *testing.T) {
	tick := func(i int) chunk.ScheduledBlockUpdate {
		return chunk.ScheduledBlockUpdate{Pos: cube.Pos{i & 15, i >> 8, i >> 4 & 15}, Block: 1, Tick: int64(i)}
	}
	own := make([]chunk.ScheduledBlockUpdate, 0, 2*pooledTicks)
	for i := range 2 * pooledTicks {
		own = append(own, tick(i))
	}
	kept := slices.Clone(own)
	returnTickList(nil, own)
	for range 4 {
		l := lendTickList()
		if len(l) != 0 {
			t.Fatalf("a list lent has %d ticks", len(l))
		}
		got := l
		got = append(got, tick(7))
		returnTickList(l, got)
	}
	if !slices.Equal(own, kept) {
		t.Error("a generator's own list was used for another chunk")
	}

	var big, small tickQueue
	typeOf, inside := func(uint32) uint32 { return 1 }, func(cube.Pos) bool { return true }
	big.load(kept, 0, typeOf, inside)
	small.load(kept[pooledTicks:], 5, typeOf, inside)
	want := small.save()
	for range 4 {
		s := big.snapshot()
		s.releaseCopy(true)
		s = small.snapshot()
		if got := s.save(); !slices.Equal(got, want) {
			t.Fatal("a snapshot in used memory lists other ticks")
		}
		s.releaseCopy(true)
	}
}

// BenchmarkTickSnapshot copies and lists the ticks of a chunk of generated terrain for its save.
func BenchmarkTickSnapshot(b *testing.B) {
	var q tickQueue
	for i := range 1500 {
		q.push(cube.Pos{i & 15, i >> 8, i >> 4 & 15}, 1, 1, int64(i), 0)
	}
	b.ReportAllocs()
	for b.Loop() {
		s := q.snapshot()
		s.releaseCopy(true)
	}
}
