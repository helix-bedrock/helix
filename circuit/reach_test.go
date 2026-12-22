package circuit_test

import (
	"testing"

	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// TestLineReachesPastTheRing checks a redstone line ending on the border of the ring of chunks
// around the simulation zone loads the chunk it runs into, so a pulse along it goes on there.
func TestLineReachesPastTheRing(t *testing.T) {
	w := openWorld(t)
	w.leave.Move(mcdb.ChunkPos{}, 8)
	ring, past := mcdb.ChunkPos{5, 0}, mcdb.ChunkPos{6, 0}
	w.wait(t, func(r *world.Region) bool { return r.ChunkLoaded(ring) })
	w.run(func(r *world.Region) {
		if r.ChunkLoaded(past) {
			t.Fatal("the chunk past the ring is loaded before the line was laid")
		}
	})
	wire := w.state(t, "minecraft:redstone_wire", nil)
	w.run(func(r *world.Region) { place(r, cube.Pos{5*16 + 15, surfaceY, 1}, wire) })
	w.wait(t, func(r *world.Region) bool { return r.ChunkLoaded(past) })
}
