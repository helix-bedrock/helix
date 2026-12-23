package regiontest

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"

	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
)

// The places of the scenes, all in the chunk at 0,0.
const (
	// lineX is the x of LayLine's blocks, which run along the chunk's z.
	lineX = 10
	// poolFrom and poolTo are the walls of DigPool's pool on x and z, and poolDepth how deep it is.
	poolFrom, poolTo, poolDepth = 4, 8, 4
	// lineReach and poolReach are how far, in blocks, the scenes hold chunks around 0,0.
	lineReach, poolReach = 4, 2
	// chunkSide is how many blocks a chunk is wide.
	chunkSide = 16
)

// hold keeps the chunks within reach blocks of 0,0 loaded until the test ends and waits for the one at
// 0,0: chunks load in the background, and a test can only give up off the region.
func hold(tb testing.TB, d *world.Dimension, reach int32) {
	tb.Helper()
	tb.Cleanup(d.KeepLoaded(world.Radius(0, 0, reach), true).Release)
	Wait(tb, d, mcdb.ChunkPos{}, func(r *world.Region) bool {
		_, ok := r.Block(cube.Pos{}, 0)
		return ok
	})
}

// LayLine lays a line of the block with these states along z at x 10 on the ground, for rails, and returns
// its height.
func LayLine(tb testing.TB, d *world.Dimension, blocks *registry.Blocks, name string, states map[string]any) (y int) {
	tb.Helper()
	hold(tb, d, lineReach)
	Run(d, mcdb.ChunkPos{}, func(r *world.Region) {
		y = Surface(r, blocks.Air(), lineX, lineX)
		for z := range chunkSide {
			SetNamed(tb, blocks, r, cube.Pos{lineX, y, z}, name, states)
		}
	})
	return y
}

// DigPool puts a pool of still water, 3 by 3 and 4 deep, walled with stone, on the ground around 6, 6 and
// returns the height of its floor.
func DigPool(tb testing.TB, d *world.Dimension, blocks *registry.Blocks) (y int) {
	tb.Helper()
	hold(tb, d, poolReach)
	Run(d, mcdb.ChunkPos{}, func(r *world.Region) {
		y = Surface(r, blocks.Air(), poolFrom+2, poolFrom+2)
		for x := poolFrom; x <= poolTo; x++ {
			for z := poolFrom; z <= poolTo; z++ {
				name := blockname.Water
				if x == poolFrom || x == poolTo || z == poolFrom || z == poolTo {
					name = blockname.Stone
				}
				for dy := range poolDepth {
					SetNamed(tb, blocks, r, cube.Pos{x, y + dy, z}, name, nil)
				}
			}
		}
	})
	return y
}

// StoneFloor lays stone at height y over the whole chunk at 0,0. Runs: r's region.
func StoneFloor(tb testing.TB, r *world.Region, blocks *registry.Blocks, y int) {
	tb.Helper()
	for x := range chunkSide {
		for z := range chunkSide {
			SetNamed(tb, blocks, r, cube.Pos{x, y, z}, blockname.Stone, nil)
		}
	}
}
