package portal_test

import (
	"testing"

	"github.com/helix-bedrock/helix"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/servertest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
)

// frameScene is a finished end portal around mid, which lies on a corner of four chunks and of
// four region sections.
type frameScene struct {
	t *testing.T
	s *helix.Server
	d *world.Dimension
}

// frameMid is the middle of the scene's portal.
var frameMid = cube.Pos{0, 100, 0}

// openFrameScene loads the chunks around frameMid on s.
func openFrameScene(t *testing.T, s *helix.Server) frameScene {
	t.Helper()
	f := frameScene{t: t, s: s, d: s.Host().Overworld()}
	ticket := f.d.KeepLoaded(world.Radius(0, 0, 32), true)
	t.Cleanup(ticket.Release)
	servertest.WaitFor(t, "chunks", func() bool {
		all := true
		f.run(func(r *world.Region) {
			for _, c := range []cube.Pos{{2, 0, 2}, {-2, 0, 2}, {2, 0, -2}, {-2, 0, -2}} {
				_, ok := r.Block(frameMid.Add(c), 0)
				all = all && ok
			}
		})
		return all
	})
	return f
}

// run runs fn in the tick of the region that owns frameMid.
func (f frameScene) run(fn func(r *world.Region)) {
	regiontest.Run(f.d, mcdb.ChunkPos{}, fn)
}

// block is the block name with no states changed.
func (f frameScene) block(name string) uint32 {
	id, ok := f.s.Registry().Blocks.Block(name)
	if !ok {
		f.t.Errorf("no block %s", name)
	}
	return id
}

// frame is an end portal frame facing a way, with its eye or without.
func (f frameScene) frame(facing string, eye uint8) uint32 {
	id, ok := f.s.Registry().Blocks.StateID(blockname.EndPortalFrame, map[string]any{statename.CardinalDirection: facing, statename.EndPortalEyeBit: eye})
	if !ok {
		f.t.Errorf("no frame facing %s", facing)
	}
	return id
}

// build sets the twelve frames and the nine portal blocks, and air on the corners.
func (f frameScene) build(r *world.Region) {
	portal, air := f.block(blockname.EndPortal), f.block(blockname.Air)
	for x := -2; x <= 2; x++ {
		for z := -2; z <= 2; z++ {
			id := portal
			switch edgeX, edgeZ := x == -2 || x == 2, z == -2 || z == 2; {
			case edgeX && edgeZ:
				id = air
			case z == -2:
				id = f.frame("south", 1)
			case z == 2:
				id = f.frame("north", 1)
			case x == -2:
				id = f.frame("east", 1)
			case x == 2:
				id = f.frame("west", 1)
			}
			r.SetBlock(frameMid.Add(cube.Pos{x, 0, z}), 0, id)
		}
	}
}

// portals counts the end portal blocks left in the 3 by 3.
func (f frameScene) portals(r *world.Region) int {
	n, portal := 0, f.block(blockname.EndPortal)
	for x := -1; x <= 1; x++ {
		for z := -1; z <= 1; z++ {
			if b, _ := r.Block(frameMid.Add(cube.Pos{x, 0, z}), 0); b == portal {
				n++
			}
		}
	}
	return n
}

// TestEndFrameRemoved takes frames of a finished end portal away as a BDS 1.26.70 server was
// made to, and checks how many of the nine portal blocks each leaves.
func TestEndFrameRemoved(t *testing.T) {
	s, _ := servertest.Run(t, servertest.Config(t))
	f := openFrameScene(t, s)
	air, stone, corner := f.block(blockname.Air), f.block(blockname.Stone), f.frame("south", 0)
	type set struct {
		x, z  int
		block uint32
	}
	for _, c := range []struct {
		name string
		sets []set
		want int
	}{
		{"north side", []set{{0, -2, air}}, 0},
		{"east side", []set{{2, 1, air}}, 0},
		{"south side", []set{{-1, 2, air}}, 0},
		{"west side by stone", []set{{-2, -1, stone}}, 0},
		{"eye out", []set{{0, -2, f.frame("south", 0)}}, 9},
		{"turned", []set{{0, -2, f.frame("north", 1)}}, 9},
		{"eye out, then another frame", []set{{0, -2, f.frame("south", 0)}, {2, 0, air}}, 9},
		{"portal block", []set{{1, 0, air}}, 8},
		{"stone in the middle", []set{{0, 0, stone}, {0, -2, air}}, 0},
		{"north, frame on NE", []set{{2, -2, corner}, {0, -2, air}}, 9},
		{"north, frame on NW", []set{{-2, -2, corner}, {0, -2, air}}, 0},
		{"east, frame on NE", []set{{2, -2, corner}, {2, 0, air}}, 0},
		{"east, frame on SE", []set{{2, 2, corner}, {2, 0, air}}, 9},
		{"south, frame on SE", []set{{2, 2, corner}, {0, 2, air}}, 0},
		{"south, frame on SW", []set{{-2, 2, corner}, {0, 2, air}}, 9},
		{"west, frame on SW", []set{{-2, 2, corner}, {-2, 0, air}}, 0},
		{"west, frame on NW", []set{{-2, -2, corner}, {-2, 0, air}}, 9},
	} {
		var got int
		var middle uint32
		f.run(func(r *world.Region) {
			f.build(r)
			for _, b := range c.sets {
				r.SetBlock(frameMid.Add(cube.Pos{b.x, 0, b.z}), 0, b.block)
			}
			got = f.portals(r)
			middle, _ = r.Block(frameMid, 0)
		})
		if got != c.want {
			t.Errorf("%s: %d portal blocks left, want %d", c.name, got, c.want)
		}
		if c.sets[0] == (set{0, 0, stone}) && middle != stone {
			t.Errorf("%s: the stone went too", c.name)
		}
	}
}

// TestEndFrameRemovedSaved checks a portal taken down stays down after a restart.
func TestEndFrameRemovedSaved(t *testing.T) {
	conf := servertest.Config(t)
	s, stop := servertest.Run(t, conf)
	f := openFrameScene(t, s)
	f.run(func(r *world.Region) { f.build(r) })
	f.run(func(r *world.Region) { r.SetBlock(frameMid.Add(cube.Pos{0, 0, -2}), 0, f.block(blockname.Air)) })
	stop()

	s, _ = servertest.Run(t, conf)
	f = openFrameScene(t, s)
	f.run(func(r *world.Region) {
		if n := f.portals(r); n != 0 {
			t.Errorf("%d portal blocks came back after a restart", n)
		}
		if b, _ := r.Block(frameMid.Add(cube.Pos{0, 0, 2}), 0); b != f.frame("north", 1) {
			t.Error("the frames left standing were not saved")
		}
	})
}
