package player_test

import (
	"slices"
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/game/loot"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"
)

// lootCase is a kind of generated container with a loot table that always gives something.
type lootCase struct {
	block, entity, table string
	// uses are the ways in that roll its loot, each telling whether it found any.
	uses map[string]func(s *slotScene) bool
}

// lootSeed is the loot seed the containers of this test have, as worldgen gives them one.
const lootSeed = int32(1090840401)

// comparatorReads is what a comparator behind the container makes of it.
func comparatorReads(s *slotScene) bool {
	be, _ := s.r.BlockEntity(s.pos)
	c, ok := be.(interface {
		ComparatorSignal(r *world.Region, pos cube.Pos) int32
	})
	return ok && c.ComparatorSignal(s.r, s.pos) > 0
}

// broken breaks the container and tells whether anything fell out.
func broken(s *slotScene, t *testing.T) bool {
	s.thrown = 0
	s.Set(t, s.r, s.pos, blockname.Air, nil)
	return s.thrown > 0
}

// fires runs a dispenser and tells whether it had something to fire.
func fires(s *slotScene) bool {
	s.thrown = 0
	id, _ := s.r.Block(s.pos, 0)
	s.Host.Dispense(s.r, s.pos, id)
	left := slices.ContainsFunc(s.Host.ChestAt(s.r, s.pos).Inventory(s.r).Items(), func(it player.ItemStack) bool { return !it.Empty() })
	return s.thrown > 0 || left
}

// TestGeneratedLootIsRolled checks that a container worldgen gave a loot table holds its items for
// whatever looks into it first, a player or not, also after it was saved unopened and loaded again.
func TestGeneratedLootIsRolled(t *testing.T) {
	pull := (*slotScene).pull
	machines := func(more map[string]func(*slotScene) bool) map[string]func(*slotScene) bool {
		uses := map[string]func(*slotScene) bool{
			"hopper": pull, "comparator": comparatorReads, "break": func(s *slotScene) bool { return broken(s, t) },
		}
		for k, f := range more {
			uses[k] = f
		}
		return uses
	}
	const corridor, ice = "pots/trial_chambers/corridor", "chests/ancient_city_ice_box"
	cases := []lootCase{
		{blockname.DecoratedPot, nbtkey.BlockEntityDecoratedPot, corridor, machines(nil)},
		{blockname.Chest, nbtkey.BlockEntityChest, ice, machines(nil)},
		{blockname.TrappedChest, nbtkey.BlockEntityChest, ice, machines(nil)},
		{blockname.Barrel, nbtkey.BlockEntityBarrel, ice, machines(nil)},
		{blockname.Dropper, nbtkey.BlockEntityDropper, ice, machines(nil)},
		{blockname.Dispenser, nbtkey.BlockEntityDispenser, "dispensers/trial_chambers/chamber", machines(map[string]func(*slotScene) bool{"fire": fires})},
	}
	machineSceneOf(t, func(m *machineScene) {
		tables, err := loot.NewEntityTables()
		if err != nil {
			t.Fatal(err)
		}
		*m.HostIn.EntityLoot = tables
		maker := m.Dim.BlockEntityMaker()
		for _, c := range cases {
			for use, found := range c.uses {
				s := slotSceneOf(t, m, c.block, nil)
				be, ok := maker.Load(s.pos, map[string]any{nbtkey.ID: c.entity, nbtkey.LootTable: loot.TablePath(c.table), nbtkey.LootTableSeed: lootSeed})
				if !ok {
					t.Fatalf("no %s", c.block)
				}
				saver, ok := be.(interface {
					SaveData(pos cube.Pos) map[string]any
				})
				if !ok {
					t.Fatalf("%s is not saved", c.block)
				}
				if be, ok = maker.Load(s.pos, saver.SaveData(s.pos)); !ok || !m.r.SetBlockEntity(s.pos, be) {
					t.Fatalf("%s does not load again", c.block)
				}
				if !found(s) {
					t.Errorf("%s: nothing for %s", c.block, use)
				}
			}
		}
	})
}

// TestPotLootBySeed checks that a pot rolls the table with the seed worldgen gave it, so it holds
// the same in every world of a seed.
func TestPotLootBySeed(t *testing.T) {
	machineSceneOf(t, func(m *machineScene) {
		tables, err := loot.NewEntityTables()
		if err != nil {
			t.Fatal(err)
		}
		*m.HostIn.EntityLoot = tables
		var first player.ItemStack
		for i := range 8 {
			s := slotSceneOf(t, m, blockname.DecoratedPot, nil)
			be, _ := m.Dim.BlockEntityMaker().Load(s.pos, map[string]any{
				nbtkey.ID: nbtkey.BlockEntityDecoratedPot, nbtkey.LootTable: loot.TablePath("pots/trial_chambers/corridor"), nbtkey.LootTableSeed: lootSeed,
			})
			m.r.SetBlockEntity(s.pos, be)
			comparatorReads(s)
			pot, ok := player.DecoratedPotAt(m.r, s.pos)
			if !ok || pot.Item().Empty() {
				t.Fatal("no pot with loot")
			}
			if i == 0 {
				first = pot.Item()
			} else if got := pot.Item(); got.Name != first.Name || got.Count != first.Count {
				t.Fatalf("pot %d holds %s*%d, the first %s*%d", i, got.Name, got.Count, first.Name, first.Count)
			}
		}
	})
}
