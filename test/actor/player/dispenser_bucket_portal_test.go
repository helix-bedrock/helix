package player_test

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/inside"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// dispenserWorld opens a flat world in dim with a machine-holding host, as playertest.Open does,
// so a dispenser may stand in the Nether as well as the overworld.
func dispenserWorld(t *testing.T, dim mcdb.Dimension) *playertest.World {
	t.Helper()
	reg := regtest.Vanilla(t)
	d := regiontest.OpenFlat(t, reg, func(c *world.Config) { c.Dim = dim })
	p, err := player.InsidePlayer(inside.Open(), player.Start{
		Registry: reg, Drops: regtest.BlockLoot(t), Dimension: d, Machines: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	regiontest.Join(t, d, p.Entity())
	return &playertest.World{
		Dim: d, Blocks: reg.Blocks, Player: p, Host: p.Host(),
		In: player.InsideOf(inside.Open(), p), HostIn: player.InsideHost(inside.Open(), p.Host()),
	}
}

// TestDispenserBucketPortal is what BDS 1.26.70 does when a dispenser pours a bucket at a portal,
// an end portal, an end gateway, air, a slab or obsidian, in both the overworld and the Nether:
// water and lava break a nether portal while powder snow replaces it; neither end block is
// replaced and the bucket is thrown out; water boils away in the Nether without changing the
// block, once the target could take it.
func TestDispenserBucketPortal(t *testing.T) {
	t.Parallel()
	at, front := cube.Pos{1, 69, 1}, cube.Pos{2, 69, 1}
	for _, c := range []struct {
		name       string
		dim        mcdb.Dimension
		item       string
		target     string
		want       string
		wantSecond string
		poured     bool
	}{
		{name: "water portal", dim: mcdb.Overworld, item: itemname.WaterBucket, target: blockname.Portal, want: blockname.Water, poured: true},
		{name: "water slab", dim: mcdb.Overworld, item: itemname.WaterBucket, target: blockname.SmoothStoneSlab, want: blockname.SmoothStoneSlab, wantSecond: blockname.Water, poured: true},
		{name: "lava portal", dim: mcdb.Overworld, item: itemname.LavaBucket, target: blockname.Portal, want: blockname.Lava, poured: true},
		{name: "snow portal", dim: mcdb.Overworld, item: itemname.PowderSnowBucket, target: blockname.Portal, want: blockname.PowderSnow, poured: true},
		{name: "water end portal", dim: mcdb.Overworld, item: itemname.WaterBucket, target: blockname.EndPortal, want: blockname.EndPortal},
		{name: "lava end portal", dim: mcdb.Overworld, item: itemname.LavaBucket, target: blockname.EndPortal, want: blockname.EndPortal},
		{name: "snow end portal", dim: mcdb.Overworld, item: itemname.PowderSnowBucket, target: blockname.EndPortal, want: blockname.EndPortal},
		{name: "water end gateway", dim: mcdb.Overworld, item: itemname.WaterBucket, target: blockname.EndGateway, want: blockname.EndGateway},
		{name: "lava end gateway", dim: mcdb.Overworld, item: itemname.LavaBucket, target: blockname.EndGateway, want: blockname.EndGateway},
		{name: "snow end gateway", dim: mcdb.Overworld, item: itemname.PowderSnowBucket, target: blockname.EndGateway, want: blockname.EndGateway},
		{name: "nether water air", dim: mcdb.Nether, item: itemname.WaterBucket, target: blockname.Air, want: blockname.Air, poured: true},
		{name: "nether water portal", dim: mcdb.Nether, item: itemname.WaterBucket, target: blockname.Portal, want: blockname.Portal, poured: true},
		{name: "nether water slab", dim: mcdb.Nether, item: itemname.WaterBucket, target: blockname.SmoothStoneSlab, want: blockname.SmoothStoneSlab, poured: true},
		{name: "nether water obsidian", dim: mcdb.Nether, item: itemname.WaterBucket, target: blockname.Obsidian, want: blockname.Obsidian},
		{name: "nether water end portal", dim: mcdb.Nether, item: itemname.WaterBucket, target: blockname.EndPortal, want: blockname.EndPortal},
		{name: "nether lava portal", dim: mcdb.Nether, item: itemname.LavaBucket, target: blockname.Portal, want: blockname.Lava, poured: true},
		{name: "nether snow air", dim: mcdb.Nether, item: itemname.PowderSnowBucket, target: blockname.Air, want: blockname.PowderSnow, poured: true},
		{name: "nether snow portal", dim: mcdb.Nether, item: itemname.PowderSnowBucket, target: blockname.Portal, want: blockname.PowderSnow, poured: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			w := dispenserWorld(t, c.dim)
			w.Run(func(r *world.Region) {
				w.Set(t, r, at, blockname.Dispenser, map[string]any{statename.FacingDirection: int32(cube.FaceEast)})
				if c.target != blockname.Air {
					w.Set(t, r, front, c.target, nil)
				}
				inv := w.Host.ChestAt(r, at).Inventory(r)
				inv.SetItem(0, player.ItemStack{Name: c.item, Count: 1})
				block, _ := r.Block(at, 0)
				w.Host.Dispense(r, at, block)
				b, _ := r.Block(front, 0)
				if got := w.Blocks.Name(b); got != c.want {
					t.Errorf("front is %s, want %s", got, c.want)
				}
				wantSecond := c.wantSecond
				if wantSecond == "" {
					wantSecond = blockname.Air
				}
				second, _ := r.Block(front, 1)
				if got := w.Blocks.Name(second); got != wantSecond {
					t.Errorf("front's second layer is %s, want %s", got, wantSecond)
				}
				got := inv.Item(0)
				if c.poured {
					if got.Name != itemname.Bucket || got.Count != 1 {
						t.Errorf("after pouring the dispenser holds %+v, want one empty bucket", got)
					}
				} else if !got.Empty() {
					t.Errorf("after a refused pour the dispenser still holds %+v, want the bucket thrown out", got)
				}
			})
		})
	}
}
