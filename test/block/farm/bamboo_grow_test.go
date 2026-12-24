package farm_test

import (
	"slices"
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/block/farm"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// TestBambooLeavesMoveUp grows a bamboo shoot to seven blocks and builds a column of placed
// bamboo, and compares every step from the bottom up with BDS 1.26.70, recorded.
func TestBambooLeavesMoveUp(t *testing.T) {
	const (
		bare, small     = "thin no_leaves", "thin small_leaves"
		stem, low, high = "thick no_leaves", "thick small_leaves", "thick large_leaves"
	)
	reg := regtest.Vanilla(t)
	blocks := reg.Blocks
	plants := farm.NewTicker(reg, nil, &regiontest.TickLog{})
	d := regiontest.OpenFlat(t, reg, func(c *world.Config) { c.Ticker = plants })
	ticket := d.KeepLoaded(world.Radius(0, 0, 0), false)
	t.Cleanup(ticket.Release)
	id := func(name string) uint32 {
		b, ok := blocks.Block(name)
		if !ok {
			t.Fatal("no block", name)
		}
		return b
	}
	pos := cube.Pos{8, 0, 8}
	regiontest.Wait(t, d, mcdb.ChunkPos{0, 0}, func(r *world.Region) bool {
		_, ok := r.Block(pos, 0)
		return ok
	})
	regiontest.Run(d, mcdb.ChunkPos{0, 0}, func(r *world.Region) {
		column := func() (got []string) {
			for at := pos; ; at = at.Side(cube.FaceUp) {
				b, _ := r.Block(at, 0)
				if blocks.Name(b) != blockname.Bamboo {
					return got
				}
				st := blocks.States(b)
				got = append(got, st[statename.BambooStalkThickness].(string)+" "+st[statename.BambooLeafSize].(string))
			}
		}
		clear := func() {
			for y := range len(column()) {
				r.SetBlock(cube.Pos{pos[0], pos[1] + y, pos[2]}, 0, blocks.Air())
			}
			r.SetBlock(pos.Side(cube.FaceDown), 0, id(blockname.Dirt))
		}
		check := func(how string, want []string) {
			t.Helper()
			if got := column(); !slices.Equal(got, want) {
				t.Errorf("%s to %d: %v, want %v", how, len(want), got, want)
			}
		}
		clear()
		r.SetBlock(pos, 0, id(blockname.BambooSapling))
		for _, want := range [][]string{
			{bare, small},
			{bare, small, small},
			{stem, stem, low, high},
			{stem, stem, low, high, high},
			{stem, stem, stem, low, high, high},
			{stem, stem, stem, stem, low, high, high},
		} {
			if !plants.Fertilize(r, pos, false, false) {
				t.Fatalf("no growth to %d", len(want))
			}
			check("grown", want)
		}
		clear()
		for n, want := range [][]string{
			{bare},
			{bare, bare},
			{bare, small, bare},
			{stem, stem, low, bare},
			{stem, stem, stem, low, bare},
			{stem, stem, stem, stem, low, bare},
		} {
			r.SetBlock(cube.Pos{pos[0], pos[1] + n, pos[2]}, 0, id(blockname.Bamboo))
			check("placed", want)
		}
	})
}
