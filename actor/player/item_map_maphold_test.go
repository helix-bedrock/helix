package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/world/mcdb"
)

// TestMapHold checks that a player a map follows declares the 17 by 17 chunks around where the
// map saw it, that the area stays there until the map sees the player again, and that the map
// forgetting the player lets it go.
func TestMapHold(t *testing.T) {
	_, d := commandWorld(t)
	var tr mapTracked
	tr.holdAround(d, mgl32.Vec3{-0.5, 70, 300})
	b, ok := tr.hold.Box()
	if !ok || b != [4]int32{-9, 10, 7, 26} || !tr.hold.Declared() || !d.Declared(mcdb.ChunkPos{-9, 26}) {
		t.Fatalf("map area %v, held %v", b, ok)
	}
	if allocs := testing.AllocsPerRun(50, func() { tr.holdAround(d, mgl32.Vec3{-0.5, 70, 301}) }); allocs != 0 {
		t.Errorf("following a player inside the same chunks allocates %v times", allocs)
	}
	tr.holdAround(d, mgl32.Vec3{1000, 70, 1000})
	if d.Declared(mcdb.ChunkPos{-9, 26}) || !d.Declared(mcdb.ChunkPos{70, 70}) {
		t.Error("the map area did not move with the player")
	}
	tr.releaseHold()
	if tr.hold != nil || d.Declared(mcdb.ChunkPos{70, 70}) {
		t.Error("a forgotten player's map area is still declared")
	}
}
