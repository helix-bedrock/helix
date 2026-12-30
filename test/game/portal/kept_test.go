package portal_test

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/block/attach"
	"github.com/helix-bedrock/helix/game/portal"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// TestEndPlatformKeepsOperatorBlocks builds the End's arrival platform over a command block in
// its floor and one in the air above it. In a world that keeps such blocks both stay and the
// rest of the platform is built; in one that keeps none, as on BDS, the platform takes both.
func TestEndPlatformKeepsOperatorBlocks(t *testing.T) {
	reg := regtest.Vanilla(t)
	blocks, err := portal.NewBlocks(reg.Blocks)
	if err != nil {
		t.Fatal(err)
	}
	p := &portal.Portals{Blocks: blocks, Records: &portal.Records{}}
	floor, above, other := portal.EndArrival.Add(cube.Pos{1, -1, 1}), portal.EndArrival.Add(cube.Pos{0, 1, 0}), portal.EndArrival.Add(cube.Pos{-1, -1, 0})
	cb, _ := reg.Blocks.Block(blockname.CommandBlock)
	obsidian, _ := reg.Blocks.Block(blockname.Obsidian)
	at := mcdb.ChunkPos{int32(portal.EndArrival[0] >> 4), int32(portal.EndArrival[2] >> 4)} //nolint:gosec // block coordinates fit int32
	for _, kept := range []uint64{uint64(attach.OperatorOnly), 0} {
		d := regiontest.OpenFlat(t, reg, func(c *world.Config) { c.Kept, c.Dim = kept, mcdb.End })
		hold := d.KeepLoaded(world.Radius(int32(portal.EndArrival[0]), int32(portal.EndArrival[2]), 4), true) //nolint:gosec // block coordinates fit int32
		regiontest.Wait(t, d, at, func(r *world.Region) bool {
			_, ok := r.Block(above, 0)
			return ok
		})
		regiontest.Run(d, at, func(r *world.Region) {
			r.Overwrite(floor, 0, cb)
			r.Overwrite(above, 0, cb)
			p.EndPlatform(r)
			want := cb
			if kept == 0 {
				want = obsidian
			}
			if b, _ := r.Block(floor, 0); b != want {
				t.Errorf("kept %x: floor %s", kept, reg.Blocks.Name(b))
			}
			if b, _ := r.Block(above, 0); (b == cb) != (kept != 0) {
				t.Errorf("kept %x: above %s", kept, reg.Blocks.Name(b))
			}
			if b, _ := r.Block(other, 0); b != obsidian {
				t.Errorf("kept %x: rest of the floor %s", kept, reg.Blocks.Name(b))
			}
		})
		hold.Release()
	}
}
