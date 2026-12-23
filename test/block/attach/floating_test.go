package attach_test

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// TestFloatingLooksAtEveryChange has blocks float in the air and a block beside or below them
// change: signs, cakes, carpets, lanterns and pots go at any change, a torch and a crystal
// cluster only when the block they are on is the one that changed.
func TestFloatingLooksAtEveryChange(t *testing.T) {
	table, reg := vanillaTable(t)
	d := regiontest.OpenFlat(t, reg, nil)
	at := cube.Pos{8, 100, 8}
	below, beside := at.Side(cube.FaceDown), at.Side(cube.FaceEast)
	regiontest.Run(d, mcdb.ChunkPos{}, func(r *world.Region) {
		for _, c := range []struct {
			name        string
			staysBeside bool
		}{
			{blockname.StandingSign, false},
			{blockname.Cake, false},
			{blockname.WhiteCarpet, false},
			{blockname.Lantern, false},
			{blockname.FlowerPot, false},
			{blockname.SoulTorch, true},
			{blockname.AmethystCluster, true},
		} {
			b, ok := reg.Blocks.Block(c.name)
			if !ok {
				t.Error("no block", c.name)
				continue
			}
			if got := table.Survives(r, at, beside, b); got != c.staysBeside {
				t.Errorf("%s stays when a block beside it changes: got %v, want %v", c.name, got, c.staysBeside)
			}
			if table.Survives(r, at, below, b) {
				t.Errorf("%s stays when the block below it changes", c.name)
			}
		}
	})
}
