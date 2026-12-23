package player

import (
	"testing"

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
