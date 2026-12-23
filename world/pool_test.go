package world

import (
	"sync"
	"testing"

	"github.com/helix-bedrock/world/mcdb"
)

// TestPoolOrder checks that jobs of one chunk run in order, even when a later
// one is more urgent, and that urgent chunks go first.
func TestPoolOrder(t *testing.T) {
	p := newPool(1)
	var mu sync.Mutex
	var order []string
	note := func(s string) func() {
		return func() {
			mu.Lock()
			order = append(order, s)
			mu.Unlock()
		}
	}
	block := make(chan struct{})
	a, b, c := mcdb.ChunkPos{1, 1}, mcdb.ChunkPos{2, 2}, mcdb.ChunkPos{3, 3}
	// Hold the only worker so the rest queue up.
	p.do(mcdb.ChunkPos{9, 9}, prioNeeded, func() { <-block })
	p.do(a, prioAutoSave, note("a save"))
	p.do(b, viewPriority(1, 100), note("b far"))
	p.do(c, viewPriority(1, 1), note("c near"))
	p.do(a, prioNeeded, note("a load"))
	close(block)
	p.close()
	want := []string{"a save", "a load", "c near", "b far"}
	if len(order) != len(want) {
		t.Fatalf("ran %v", order)
	}
	for i := range want {
		if order[i] != want[i] {
			t.Fatalf("ran %v, want %v", order, want)
		}
	}
}

// TestPoolSavesFirst checks that the saves of chunks that unloaded do not pile up behind loads: while
// more loads are always waiting, as when players fly over new land, each save runs before them.
func TestPoolSavesFirst(t *testing.T) {
	const moves, loads = 20, 10
	p := newPool(1)
	hold, running := make(chan struct{}), make(chan struct{})
	p.do(mcdb.ChunkPos{-1, -1}, prioNeeded, func() { close(running); <-hold })
	<-running
	ran, last := 0, 0
	for x := range int32(moves) {
		for z := range int32(loads) {
			p.queue(mcdb.ChunkPos{x, z}, poolJob{fn: func() bool { ran++; return true }, prio: zonePriority(0, 0), load: true})
		}
		p.do(mcdb.ChunkPos{x, loads}, prioSave, func() { ran++; last = ran })
	}
	close(hold)
	p.close()
	// Every oldestEvery-th job is the oldest load.
	if most := moves + moves/(oldestEvery-1) + 1; last > most {
		t.Errorf("the last of %d saves was job %d, want at most %d", moves, last, most)
	}
}
