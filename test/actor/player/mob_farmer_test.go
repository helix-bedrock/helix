package player_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/block/farm"
	"github.com/helix-bedrock/helix/game/daytime"
	"github.com/helix-bedrock/helix/game/village"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// farmerAt is a working farmer in the morning, with farmland two blocks from it and what
// crop says on the farmland.
func farmerAt(t *testing.T, crop string, growth int32) (w *playertest.World, o *player.Mob, soil cube.Pos) {
	t.Helper()
	reg := regtest.Vanilla(t)
	w = playertest.Open(t, player.Start{Registry: reg, Machines: true})
	y := regiontest.LayLine(t, w.Dim, w.Blocks, blockname.Dirt, nil)
	w.HostIn.Rules().MobGriefing = true
	w.HostIn.SetUpMobs()
	w.Freeze()
	*w.HostIn.Farm = farm.NewTicker(reg, nil, nil)
	w.Host.SetClock(daytime.NewClock(func() int64 { return 0 }, 2000, false))
	soil = cube.Pos{10, y - 1, 8}
	w.Run(func(r *world.Region) {
		for x := range 16 {
			for z := range 16 {
				r.SetBlock(cube.Pos{x, y, z}, 0, w.Blocks.Air())
				w.Set(t, r, cube.Pos{x, y - 1, z}, blockname.Dirt, nil)
			}
		}
		w.Set(t, r, soil, blockname.Farmland, map[string]any{"moisturized_amount": int32(7)})
		if crop != "" {
			w.Set(t, r, soil.Side(cube.FaceUp), crop, map[string]any{statename.Growth: growth})
		}
	})
	w.Run(func(*world.Region) {
		o, _ = w.Host.SpawnMobEvent(w.Dim, entityname.VillagerV2, mgl32.Vec3{8.5, float32(y), 8.5}, 0, "minecraft:become_farmer")
	})
	if o == nil {
		t.Fatal("no farmer")
	}
	w.WaitTicks(t, 2)
	w.Run(func(*world.Region) { playertest.Mob(o).Brain.Fire("minecraft:schedule_work_farmer") })
	return w, o, soil
}

// cropOn is the block over soil and its growth.
func cropOn(w *playertest.World, r *world.Region, soil cube.Pos) (name string, growth int32) {
	b, _ := r.Block(soil.Side(cube.FaceUp), 0)
	growth, _ = w.Blocks.States(b)[statename.Growth].(int32)
	return w.Blocks.Name(b), growth
}

// TestFarmerHarvests has a farmer with seeds break a grown crop and plant a new one, one seed
// used up.
func TestFarmerHarvests(t *testing.T) {
	t.Parallel()
	w, o, soil := farmerAt(t, blockname.Wheat, 7)
	w.Run(func(*world.Region) {
		playertest.Mob(o).SetInventorySlot(0, player.ItemStack{Name: itemname.BeetrootSeeds, Count: 5})
	})
	w.Wait(t, func(r *world.Region) bool {
		name, growth := cropOn(w, r, soil)
		return name == blockname.Beetroot && growth == 0
	})
	w.Run(func(*world.Region) {
		if got := playertest.Mob(o).Brain.Inventory()[0]; got.Name != itemname.BeetrootSeeds || got.Count != 4 {
			t.Errorf("the farmer holds %+v, want 4 beetroot seeds", got)
		}
	})
}

// TestFarmerFindsFenceGap has a farmer outside a fenced field go in through the gap and harvest. How much
// of the field it harvests is left to chance, as on BDS: there too a farmer can stop where its way counts
// as walked but the crop is out of reach, and one that strolls out may find no way back in.
func TestFarmerFindsFenceGap(t *testing.T) {
	t.Parallel()
	const side, east, north = 7, 6, 3
	w, _, soil := farmerAt(t, "", 0)
	var field []cube.Pos
	ripe := func(r *world.Region) (n int) {
		for _, at := range field {
			if _, growth := cropOn(w, r, at); growth == 7 {
				n++
			}
		}
		return n
	}
	var grown int
	w.Run(func(r *world.Region) {
		w.Set(t, r, soil, blockname.Dirt, nil)
		for x := range side {
			for z := north; z < north+side; z++ {
				at := cube.Pos{x, soil[1], z}
				if x == 0 || x == east || z == north || z == north+side-1 {
					if x != east || z != north+1 && z != north+2 {
						w.Set(t, r, at.Side(cube.FaceUp), blockname.OakFence, nil)
					}
					continue
				}
				w.Set(t, r, at, blockname.Farmland, map[string]any{"moisturized_amount": int32(7)})
				w.Set(t, r, at.Side(cube.FaceUp), blockname.Wheat, map[string]any{statename.Growth: int32((x + z) % 2 * 7)})
				field = append(field, at)
			}
		}
		grown = ripe(r)
	})
	w.Wait(t, func(r *world.Region) bool { return ripe(r) < grown })
}

// TestFarmerLeavesYoungCrop has a farmer without seeds and bone meal pass by a crop that still grows.
func TestFarmerLeavesYoungCrop(t *testing.T) {
	t.Parallel()
	w, _, soil := farmerAt(t, blockname.Wheat, 3)
	w.WaitTicks(t, 400)
	w.Run(func(r *world.Region) {
		if name, growth := cropOn(w, r, soil); name != blockname.Wheat || growth != 3 {
			t.Errorf("the crop is %s at growth %d, want wheat at 3", name, growth)
		}
	})
}

// TestFarmerFertilizes has a farmer use bone meal on a crop that still grows.
func TestFarmerFertilizes(t *testing.T) {
	t.Parallel()
	w, o, soil := farmerAt(t, blockname.Wheat, 0)
	w.Run(func(*world.Region) {
		playertest.Mob(o).SetInventorySlot(0, player.ItemStack{Name: itemname.BoneMeal, Count: 1})
	})
	w.Wait(t, func(r *world.Region) bool {
		_, growth := cropOn(w, r, soil)
		return growth > 0 && playertest.Mob(o).Brain.Inventory()[0].Empty()
	})
}

// TestFarmerFillsComposter puts seeds past the ten a farmer keeps into a composter, and gives
// the bone meal of a full one.
func TestFarmerFillsComposter(t *testing.T) {
	t.Parallel()
	w, o, soil := farmerAt(t, "", 0)
	at := soil.Side(cube.FaceUp)
	p := behavior.Pos{X: int32(at[0]), Y: int32(at[1]), Z: int32(at[2])} //nolint:gosec // a small world
	level := func(r *world.Region) int32 {
		b, _ := r.Block(at, 0)
		n, _ := w.Blocks.States(b)[statename.ComposterFillLevel].(int32)
		return n
	}
	w.Run(func(r *world.Region) {
		b := playertest.Mob(o).Brain
		b.SetRegion(r)
		playertest.Mob(o).SetInventorySlot(0, player.ItemStack{Name: itemname.WheatSeeds, Count: 13})
		playertest.Mob(o).SetInventorySlot(1, player.ItemStack{Name: itemname.Carrot, Count: 40})
		w.Set(t, r, at, blockname.Composter, map[string]any{statename.ComposterFillLevel: int32(0)})
		if !b.FillComposter(p, 20, 10) {
			t.Error("nothing went into the composter")
		}
		if seeds, carrots := b.Inventory()[0].Count, b.Inventory()[1].Count; seeds != 10 || carrots != 40 || level(r) == 0 {
			t.Errorf("%d seeds and %d carrots left at level %d, want 10, 40 and some", seeds, carrots, level(r))
		}
		if b.FillComposter(p, 20, 10) {
			t.Error("the farmer gave seeds it keeps")
		}
		w.Set(t, r, at, blockname.Composter, map[string]any{statename.ComposterFillLevel: int32(8)})
		if !b.EmptyComposter(p) || level(r) != 0 {
			t.Errorf("the full composter is at level %d after the farmer emptied it", level(r))
		}
	})
}

// TestFarmerWorksAfterClaim runs the event a claimed composter runs on a villager that is a farmer
// already. It takes the farmer's work goals; the schedule it adds again has to give them back.
func TestFarmerWorksAfterClaim(t *testing.T) {
	t.Parallel()
	w, o, soil := farmerAt(t, "", 0)
	at := soil.Side(cube.FaceUp)
	w.Run(func(r *world.Region) {
		w.Set(t, r, at, blockname.Composter, map[string]any{statename.ComposterFillLevel: int32(8)})
		b := playertest.Mob(o).Brain
		b.Fire("minecraft:become_farmer")
	})
	job := behavior.POI{Pos: behavior.Pos{X: int32(at[0]), Y: int32(at[1]), Z: int32(at[2])}, Radius: 2} //nolint:gosec // a small world
	w.Wait(t, func(r *world.Region) bool {
		// The world has no beds and so no village, which takes the job site away again.
		playertest.Mob(o).Brain.SetPOI(village.Job, job, true)
		b, _ := r.Block(at, 0)
		n, _ := w.Blocks.States(b)[statename.ComposterFillLevel].(int32)
		return n == 0
	})
}
