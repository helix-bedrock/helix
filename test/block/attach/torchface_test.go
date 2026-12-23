package attach_test

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// TestTorchFindsASide places a torch on a block whose top holds none, with holders on some sides:
// it takes the one to the south, then west, north and east, and a mob spawner holds it as stone does.
// Measured on BDS with a player.
func TestTorchFindsASide(t *testing.T) {
	table, reg := vanillaTable(t)
	d := regiontest.OpenFlat(t, reg, nil)
	at := cube.Pos{8, 100, 8}
	const south, west, north, east = cube.FaceSouth, cube.FaceWest, cube.FaceNorth, cube.FaceEast
	regiontest.Run(d, mcdb.ChunkPos{}, func(r *world.Region) {
		for _, name := range []string{blockname.Stone, blockname.MobSpawner} {
			holder, ok := reg.Blocks.Block(name)
			if !ok {
				t.Fatal("no block", name)
			}
			for _, c := range []struct {
				holders []cube.Face
				want    cube.Face
			}{
				{[]cube.Face{west}, west}, {[]cube.Face{east}, east}, {[]cube.Face{north}, north}, {[]cube.Face{south}, south},
				{[]cube.Face{west, east, north, south}, south}, {[]cube.Face{east, south}, south}, {[]cube.Face{west, south}, south},
				{[]cube.Face{west, north}, west}, {[]cube.Face{west, east}, west}, {[]cube.Face{east, north}, north},
			} {
				for _, f := range c.holders {
					r.SetBlock(at.Side(f), 0, holder)
				}
				// The torch sits on the face of its holder that looks back at it.
				if got := table.TorchFace(r, at, cube.FaceUp); got != c.want.Opposite() {
					t.Errorf("%s at %v: torch on face %v, want %v", name, c.holders, got, c.want.Opposite())
				}
				for _, f := range c.holders {
					r.SetBlock(at.Side(f), 0, reg.Blocks.Air())
				}
			}
		}
	})
}
