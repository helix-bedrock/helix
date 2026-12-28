package world

import (
	"testing"

	"github.com/helix-bedrock/world/mcdb"
)

// TestSimulationZoneShape checks which chunks tick round a player against the ones a real server ticks at
// a simulation distance of 4: rows of 3, 5, 7, 9, 9, 9, 7, 5 and 3 chunks.
func TestSimulationZoneShape(t *testing.T) {
	const distance = 4
	centre := mcdb.ChunkPos{-1, -22}
	rows := map[int32]int{}
	for _, pos := range chunksSimulated(nil, centre, distance) {
		rows[pos[1]-centre[1]]++
	}
	for i, want := range []int{3, 5, 7, 9, 9, 9, 7, 5, 3} {
		if z := int32(i) - distance; rows[z] != want {
			t.Errorf("row %d has %d chunks, want %d", z, rows[z], want)
		}
	}
}
