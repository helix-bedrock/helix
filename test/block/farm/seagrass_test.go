package farm_test

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockfamily"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/block/attach"
	"github.com/helix-bedrock/helix/block/farm"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// TestSeagrassOnFences checks what BDS 1.26.70 was measured to do: no fence holds short seagrass,
// whichever way its arms go, while walls, bars and stone do; tall seagrass stays on all of them.
func TestSeagrassOnFences(t *testing.T) {
	reg := regtest.Vanilla(t)
	blocks := reg.Blocks
	table, err := attach.New(blocks)
	if err != nil {
		t.Fatal(err)
	}
	plants := farm.NewTicker(reg, nil, nil)
	plants.SetSupport(table.Supports)
	grass := func(kind string) uint32 {
		id, ok := blocks.StateID(blockname.Seagrass, map[string]any{statename.SeaGrassType: kind})
		if !ok {
			t.Fatal("no seagrass", kind)
		}
		return id
	}
	short, bottom, top := grass(statename.ValueDefault), grass(statename.ValueDoubleBot), grass(statename.ValueDoubleTop)
	water, _ := blocks.Block(blockname.Water)

	d := regiontest.OpenFlat(t, reg, nil)
	ticket := d.KeepLoaded(world.Radius(0, 0, 0), false)
	t.Cleanup(ticket.Release)
	pos := cube.Pos{8, 0, 8}
	regiontest.Wait(t, d, mcdb.ChunkPos{0, 0}, func(r *world.Region) bool {
		_, ok := r.Block(pos, 0)
		return ok
	})
	regiontest.Run(d, mcdb.ChunkPos{0, 0}, func(r *world.Region) {
		r.SetBlock(pos, 0, water)
		r.SetBlock(pos.Side(cube.FaceUp), 0, top)
		for id := range uint32(blocks.Count()) { //nolint:gosec // block counts fit
			name := blocks.Name(id)
			fence := blockfamily.Fence.Has(name)
			if !fence && !blockfamily.Bars.Has(name) && name != blockname.CobblestoneWall && name != blockname.Stone {
				continue
			}
			r.SetBlock(pos.Side(cube.FaceDown), 0, id)
			if got := plants.MayPlace(r, pos, short); got == fence {
				t.Errorf("%s %v holds seagrass: %v", name, blocks.States(id), got)
			}
			if !plants.MayPlace(r, pos, bottom) {
				t.Errorf("%s %v does not hold tall seagrass", name, blocks.States(id))
			}
		}
	})
}
