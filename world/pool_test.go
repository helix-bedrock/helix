package world

import (
	"slices"
	"sync"
	"testing"

	"github.com/helix-bedrock/world/mcdb"
)

// TestPoolOrder checks that jobs of one chunk run in order, even when a later
// one is more urgent, and that urgent chunks go first: one already made, that only has to be
// sent, before those still to be made.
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
	zone, made := mcdb.ChunkPos{4, 4}, mcdb.ChunkPos{5, 5}
	// Hold the only worker so the rest queue up.
	p.do(mcdb.ChunkPos{9, 9}, prioNeeded, func() { <-block })
	p.do(a, prioSave, note("a save"))
	p.do(b, prioView.behind(1, 100), note("b far"))
	p.do(c, prioView.behind(1, 1), note("c near"))
	p.do(zone, prioGround.behind(0, 0), note("zone"))
	p.do(made, prioSend, note("made"))
	p.do(a, prioNeeded, note("a load"))
	close(block)
	p.close()
	want := []string{"a save", "a load", "made", "zone", "c near", "b far"}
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
			p.queue(mcdb.ChunkPos{x, z}, poolJob{fn: func() { ran++ }, prio: prioGround.behind(0, 0), load: &chunkLoad{}})
		}
		p.do(mcdb.ChunkPos{x, loads}, prioSave, func() { ran++; last = ran })
	}
	close(hold)
	p.close()
	// One load runs for each savesPerJob of them.
	if most := moves + moves/savesPerJob + 1; last > most {
		t.Errorf("the last of %d saves was job %d, want at most %d", moves, last, most)
	}
}

// TestViewsInTurn checks that the share of the views goes to one player's after another's while more
// urgent loads always wait, whoever asked first: by turns in every place they would need the terrain of
// all of them at once.
func TestViewsInTurn(t *testing.T) {
	const players, chunks = 5, 6
	p := newPool(1)
	hold, running := make(chan struct{}), make(chan struct{})
	p.do(mcdb.ChunkPos{-1, -1}, prioNeeded, func() { close(running); <-hold })
	<-running
	var order []int64
	for z := range int32(chunks) { // all of them ask for one chunk after another
		for x := range int64(players) {
			p.queue(mcdb.ChunkPos{int32(x), z}, poolJob{fn: func() { order = append(order, x) }, prio: prioView.behind(x, int64(z)), load: &chunkLoad{}}) //nolint:gosec // few players
		}
	}
	for x := range int32(players * chunks * viewEvery) {
		p.queue(mcdb.ChunkPos{x, -1}, poolJob{fn: func() {}, prio: prioGround.behind(0, 0), load: &chunkLoad{}})
	}
	close(hold)
	p.close()
	if len(order) != players*chunks || !slices.IsSorted(order) {
		t.Errorf("views were made in the order %v", order)
	}
}

// TestSavesTakeNoTurns checks that a view gets its turns although a save follows every
// chunk made, as when a player flies over new land beside one who stands and waits: every
// viewEvery-th load made is one of a view, never a save in its place.
func TestSavesTakeNoTurns(t *testing.T) {
	const waiting, made = 10, 200
	p := newPool(1)
	hold, running := make(chan struct{}), make(chan struct{})
	p.do(mcdb.ChunkPos{-1, -1}, prioNeeded, func() { close(running); <-hold })
	<-running
	loads, last := 0, 0
	var fly func(x int32)
	fly = func(x int32) {
		loads++
		p.do(mcdb.ChunkPos{x, 0}, prioSave, func() {})
		if x < made {
			p.queue(mcdb.ChunkPos{x + 1, 0}, poolJob{fn: func() { fly(x + 1) }, prio: prioGround.behind(0, 0), load: &chunkLoad{}})
		}
	}
	for x := range int32(made / 2) { // made already, and still to be saved
		p.do(mcdb.ChunkPos{x, 1}, prioSave, func() {})
	}
	for x := range int32(waiting) {
		p.queue(mcdb.ChunkPos{x, 2}, poolJob{fn: func() { loads++; last = loads }, prio: prioView.behind(maxTurn, 0), load: &chunkLoad{}})
	}
	p.queue(mcdb.ChunkPos{0, 0}, poolJob{fn: func() { fly(0) }, prio: prioGround.behind(0, 0), load: &chunkLoad{}})
	close(hold)
	p.close()
	if most := waiting*viewEvery + 1; last > most {
		t.Errorf("the last of the %d loads that waited longest was load %d, want at most %d", waiting, last, most)
	}
}

// TestSaveBurstLetsLoadsRun has many chunks saved at once, as when all of them changed or many
// players leave: the loads asked for after that must run in between, savesPerJob saves for each, and
// what a tick waits for before all of them.
func TestSaveBurstLetsLoadsRun(t *testing.T) {
	const saves, loads = 1000, 20
	p := newPool(1)
	hold, running := make(chan struct{}), make(chan struct{})
	p.do(mcdb.ChunkPos{-1, -1}, prioNeeded, func() { close(running); <-hold })
	<-running
	ran, last, needed := 0, 0, 0
	for x := range int32(saves) {
		p.do(mcdb.ChunkPos{x, 0}, prioSave, func() { ran++ })
	}
	for x := range int32(loads) {
		p.queue(mcdb.ChunkPos{x, 1}, poolJob{fn: func() { ran++; last = ran }, prio: prioView.behind(1, 0), load: &chunkLoad{}})
	}
	p.do(mcdb.ChunkPos{0, 2}, prioNeeded, func() { ran++; needed = ran })
	close(hold)
	p.close()
	if most := loads*(savesPerJob+1) + 1; last > most {
		t.Errorf("the last of %d loads was job %d behind %d saves, want at most %d", loads, last, saves, most)
	}
	if needed != 1 {
		t.Errorf("what a tick waits for was job %d, want the first", needed)
	}
	if ran != saves+loads+1 {
		t.Errorf("%d jobs ran, want %d", ran, saves+loads+1)
	}
}
