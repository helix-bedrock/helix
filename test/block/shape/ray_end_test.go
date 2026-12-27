package shape_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"

	"github.com/helix-bedrock/helix/block/shape"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/servertest"
	"github.com/helix-bedrock/helix/world"
)

// A ray whose end lies exactly on a block's face, as BDS 1.26.70 clips it (measured with a wind charge
// flying east, one block a tick): stairs keep the hit farthest from the end, so one at the end itself
// never counts, and the walk never enters the end block when the end is a corner two blocks share. A
// plain block hit at the end of a step, on one face only, still counts.
func TestRayEndOnFace(t *testing.T) {
	s, _ := servertest.Run(t, servertest.Config(t))
	d := s.Host().Overworld()
	ticket := d.KeepLoaded(world.Radius(8, 8, 16), true)
	defer ticket.Release()
	blocks := s.Registry().Blocks
	stairs, ok := blocks.StateID(blockname.StoneStairs, map[string]any{
		statename.Corner: statename.ValueNone, statename.WeirdoDirection: int32(0), statename.UpsideDownBit: uint8(0),
	})
	stone, ok2 := blocks.Block(blockname.Stone)
	if !ok || !ok2 {
		t.Fatal("no stairs or stone state")
	}
	stairsAt, stoneAt := cube.Pos{7, 100, 9}, cube.Pos{14, 100, 7}
	shapes := shape.Shapes{Blocks: blocks}
	cases := []struct {
		name     string
		from, to mgl32.Vec3
		hit      bool
		at       float64
		block    cube.Pos
	}{
		{"stairs, end on the step's face", mgl32.Vec3{6.5, 100.75, 9.5}, mgl32.Vec3{7.5, 100.75, 9.5}, false, 0, cube.Pos{}},
		{"stairs, start on the step's face", mgl32.Vec3{7.5, 100.75, 9.5}, mgl32.Vec3{8.5, 100.75, 9.5}, true, 0, stairsAt},
		{"stone, end on a shared corner", mgl32.Vec3{13.5, 100.5, 6.75}, mgl32.Vec3{14, 100.5, 7}, false, 0, cube.Pos{}},
		{"stone, start on that corner", mgl32.Vec3{14, 100.5, 7}, mgl32.Vec3{14.5, 100.5, 7.25}, true, 0, stoneAt},
		{"stone, end on one face", mgl32.Vec3{13.5, 100.5, 7.5}, mgl32.Vec3{14, 100.5, 7.5}, true, 1, stoneAt},
	}
	servertest.WaitFor(t, "chunks", func() bool {
		loaded := false
		regiontest.Run(d, mcdb.ChunkPos{}, func(r *world.Region) { loaded = servertest.SquareLoaded(r, 1) })
		return loaded
	})
	regiontest.Run(d, mcdb.ChunkPos{}, func(r *world.Region) {
		r.SetBlock(stairsAt, 0, stairs)
		r.SetBlock(stoneAt, 0, stone)
		for _, c := range cases {
			at, block, _, _, hit := shape.Ray(r, c.from, c.to, 200, shapes.ForRay, shapes.FromEnd)
			if hit != c.hit || hit && (at != c.at || block != c.block) {
				t.Errorf("%s: hit %v at %v in %v, want %v at %v in %v", c.name, hit, at, block, c.hit, c.at, c.block)
			}
		}
	})
}
