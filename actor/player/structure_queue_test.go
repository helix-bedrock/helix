package player

import (
	"testing"

	"github.com/google/uuid"
	"github.com/helix-bedrock/helix/game/structure"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/mcdb"
)

// TestStructureAnimationResumes stops an animated load after every tick and goes on from what
// was saved: no step is left out or placed twice.
func TestStructureAnimationResumes(t *testing.T) {
	for _, mode := range []uint8{protocol.AnimationModeLayers, protocol.AnimationModeBlocks} {
		for _, total := range []int32{1, 7, 20, 100} {
			size := [3]int32{3, 5, 2}
			n := size[0] * size[1] * size[2]
			pl := &structurePlacement{
				size: size, cells: make([][3]int32, n), o: StructureLoad{AnimationMode: mode, AnimationTicks: total, Integrity: 100},
				t: &mcdb.StructureTemplate{Size: size, Palette: []map[string]any{{}}, Layers: [2][]int32{make([]int32, n), make([]int32, n)}},
			}
			for stop := range int64(total) {
				before := &queuedStructure{}
				before.start(pl)
				for before.next < len(before.steps) && before.steps[before.next].tick <= stop {
					before.next++
				}
				after := &queuedStructure{}
				after.req.Placed = pl.cellsAt(stop)
				after.start(pl)
				if after.next != before.next {
					t.Errorf("mode %d over %d ticks, stopped at %d: goes on at step %d, want %d", mode, total, stop, after.next, before.next)
				}
			}
		}
	}
}

// TestStructureLoadsDoNotPileUp checks asking again for a load that waits leaves one of it, as the last asked, in memory
// and in the world save, while another place, or one being placed, is its own.
func TestStructureLoadsDoNotPileUp(t *testing.T) {
	db := &levelStore{Keys: map[string][]byte{}}
	p := testPlayer(t)
	s := p.s
	s.structures = &structureStore{world: db}
	ask := func(x int32, seed uint32) *queuedStructure {
		l := &queuedStructure{req: structure.Request{Name: "mystructure:tower", At: [3]int32{x, 64, 0}, Size: [3]int32{1, 1, 1}, Integrity: 50, Seed: seed}}
		s.queueStructure(l)
		return l
	}
	check := func(when string, want int) {
		t.Helper()
		saved := len(db.Keys)
		if len(s.queue.list) != want || saved != want || s.queue.waiting.Load() != int64(want) {
			t.Errorf("%s: %d wait, %d counted, %d saved, want %d", when, len(s.queue.list), s.queue.waiting.Load(), saved, want)
		}
	}
	first := ask(0, 1)
	ask(500, 1)
	var last *queuedStructure
	for seed := range uint32(100) {
		last = ask(0, seed)
	}
	check("asked 100 times", 2)
	if s.queue.list[1] != last || last.req.ID != first.req.ID {
		t.Error("the last asked is not the last placed, or left the first one's record")
	}
	if s.queue.claim(first) || !s.queue.claim(last) {
		t.Error("a replaced load may still be placed, or the one in its place may not")
	}
	ask(0, 1)
	check("asked again while it is placed", 3)
	s.dropQueued(last)
	check("placed", 2)
}

// TestStructureLoadSavedTwice starts with a load saved both waiting and running, as a stop
// between the two writes leaves it: only the running one goes on, and only its record stays.
func TestStructureLoadSavedTwice(t *testing.T) {
	db := &levelStore{Keys: map[string][]byte{}}
	s := testPlayer(t).s
	s.structures = &structureStore{world: db}
	req := structure.Request{
		ID: uuid.New(), Name: "mystructure:tower", Size: [3]int32{4, 1, 1}, Integrity: 100,
		AnimationMode: protocol.AnimationModeBlocks, AnimationSeconds: 1,
	}
	s.saveQueued(&queuedStructure{req: req})
	req.Running, req.Placed = true, 2
	s.saveQueued(&queuedStructure{req: req})
	if len(db.Keys) != 2 {
		t.Fatalf("%d records saved, want 2", len(db.Keys))
	}
	s.startStructureQueue()
	if n := len(s.queue.list); n != 1 || s.queue.waiting.Load() != 1 || !s.queue.list[0].req.Running || s.queue.list[0].req.Placed != req.Placed {
		t.Errorf("%d loads go on, %d counted, want the running one", n, s.queue.waiting.Load())
	}
	if _, ok := db.Keys[req.Key()]; !ok || len(db.Keys) != 1 {
		t.Errorf("%d records left, want the running one", len(db.Keys))
	}
}
