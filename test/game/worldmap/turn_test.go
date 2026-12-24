package worldmap_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/game/worldmap"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/mcdb"
)

// carrier and passer are the players of these tests: one carries the map, one is only near.
const (
	carrier int64 = 1
	passer  int64 = 7
)

// follow is one turn of the carrier at a tick in which the map sees the passer at pos in d;
// with no d it sees nobody.
func follow(m *worldmap.Map, now int64, d *world.Dimension, pos mgl32.Vec3) {
	turn := m.Carry(carrier, now)
	defer turn.Done()
	if d != nil {
		turn.Follow(worldmap.Seen{ID: passer, Dimension: d, Position: pos})
	}
	turn.Forget()
}

// TestMapForgetsGonePlayers checks that a map stops following a player who left with pixels
// still unsent, so its tracking list does not grow with every player who ever passed by.
func TestMapForgetsGonePlayers(t *testing.T) {
	d := regiontest.OpenFlat(t, regtest.Vanilla(t), nil)
	m := worldmap.New(5, mcdb.Overworld)
	at := mgl32.Vec3{8, 70, 8}
	follow(m, 99, d, at)
	if objects, _ := m.Full().TrackedObjects.Value(); len(objects) != 1 || !d.Declared(regiontest.ChunkOf(at)) {
		t.Fatalf("the map follows %d players, want 1", len(objects))
	}
	follow(m, 100, nil, at)
	if objects, _ := m.Full().TrackedObjects.Value(); len(objects) != 0 || d.Declared(regiontest.ChunkOf(at)) {
		t.Fatalf("tracked %d players after they left, want 0", len(objects))
	}
}

// TestMapHold checks that a player a map follows declares the 17 by 17 chunks around where the
// map saw it, that the area stays there until the map sees the player again, and that the map
// forgetting the player lets it go.
func TestMapHold(t *testing.T) {
	d := regiontest.OpenFlat(t, regtest.Vanilla(t), nil)
	m := worldmap.New(5, mcdb.Overworld)
	follow(m, 1, d, mgl32.Vec3{-0.5, 70, 300})
	for _, c := range []struct {
		pos  mcdb.ChunkPos
		held bool
	}{
		{mcdb.ChunkPos{-9, 10}, true}, {mcdb.ChunkPos{-9, 26}, true}, {mcdb.ChunkPos{7, 10}, true}, {mcdb.ChunkPos{7, 26}, true},
		{mcdb.ChunkPos{-10, 10}, false}, {mcdb.ChunkPos{-9, 9}, false}, {mcdb.ChunkPos{8, 26}, false}, {mcdb.ChunkPos{7, 27}, false},
	} {
		if d.Declared(c.pos) != c.held {
			t.Errorf("chunk %v held: %v, want %v", c.pos, !c.held, c.held)
		}
	}
	if allocs := testing.AllocsPerRun(50, func() { follow(m, 2, d, mgl32.Vec3{-0.5, 70, 301}) }); allocs != 0 {
		t.Errorf("following a player inside the same chunks allocates %v times", allocs)
	}
	follow(m, 3, d, mgl32.Vec3{1000, 70, 1000})
	if d.Declared(mcdb.ChunkPos{-9, 26}) || !d.Declared(mcdb.ChunkPos{70, 70}) {
		t.Error("the map area did not move with the player")
	}
	follow(m, 4, nil, mgl32.Vec3{})
	if d.Declared(mcdb.ChunkPos{70, 70}) {
		t.Error("a forgotten player's map area is still declared")
	}
}

// TestMapMarkerSpinsInNether checks that a marker faces where the player does, but turns on its
// own from its last rotation on a map of the Nether.
func TestMapMarkerSpinsInNether(t *testing.T) {
	yes, no := func() bool { return true }, func() bool { return false }
	if got := worldmap.MarkerRotation(mcdb.Overworld, 90, 11, yes); got != 4 {
		t.Errorf("Overworld marker at %d, want 4", got)
	}
	for _, c := range []struct {
		last int16
		coin func() bool
		want byte
	}{{-1, no, 4}, {-1, yes, 5}, {11, no, 11}, {11, yes, 12}, {255, yes, 0}} {
		if got := worldmap.MarkerRotation(mcdb.Nether, 90, c.last, c.coin); got != c.want {
			t.Errorf("Nether marker after %d at %d, want %d", c.last, got, c.want)
		}
	}
}
