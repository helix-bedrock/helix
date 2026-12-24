package player_test

import (
	"math"
	"testing"

	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/game/loot"
	"github.com/helix-bedrock/helix/internal/playertest"
)

// gearRolls is how often TestTableLootEnchantsAsBDS rolls a table, as often as the recording did.
const gearRolls = 2000

// gearTick is a tick of a world past its first moments, when the special multiplier no longer grows.
const gearTick = 1000

// bdsGear is how many of gearRolls rolls of a gear table gave an enchanted item on BDS 1.26.70, on
// normal difficulty (a test host's too) under a full moon.
var bdsGear = map[string]int{
	"entities/pillager_gear":   125,
	"entities/vindicator_gear": 310,
}

// TestTableLootEnchantsAsBDS rolls gear tables as /loot does: with the level's special multiplier
// they enchant as often as on BDS.
func TestTableLootEnchantsAsBDS(t *testing.T) {
	t.Parallel()
	w := playertest.Open(t, player.Start{})
	tables, err := loot.NewEntityTables()
	if err != nil {
		t.Fatal(err)
	}
	*w.HostIn.EntityLoot, *w.HostIn.Overworld = tables, w.Dim
	w.Dim.Scheduler().SetCurrentTick(gearTick)
	for table, want := range bdsGear {
		got := 0
		for range gearRolls {
			items, ok := w.Host.TableLoot(table)
			if !ok {
				t.Fatalf("no table %s", table)
			}
			for _, it := range items {
				if len(it.Enchants()) > 0 {
					got++
				}
			}
		}
		// Both counts are chance: five standard deviations of their difference.
		p := float64(want) / gearRolls
		if d := math.Abs(float64(got - want)); d > 5*math.Sqrt(2*gearRolls*p*(1-p)) {
			t.Errorf("%s: %d of %d rolls enchanted, %d on BDS", table, got, gearRolls, want)
		}
	}
}

// TestLevelledLootIsAlwaysEnchanted rolls a table whose axes and chestplates are enchanted at a
// level from 0: BDS 1.26.70 gave no plain one in gearRolls rolls, as a draw at level 0 gives an
// enchantment too.
func TestLevelledLootIsAlwaysEnchanted(t *testing.T) {
	t.Parallel()
	w := playertest.Open(t, player.Start{})
	tables, err := loot.NewEntityTables()
	if err != nil {
		t.Fatal(err)
	}
	*w.HostIn.EntityLoot = tables
	seen := 0
	for range gearRolls {
		items, _ := w.Host.TableLoot("chests/trial_chambers/reward_rare")
		for _, it := range items {
			if it.Name != itemname.IronAxe && it.Name != itemname.IronChestplate {
				continue
			}
			seen++
			if len(it.Enchants()) == 0 {
				t.Fatalf("a plain %s", it.Name)
			}
		}
	}
	if seen == 0 {
		t.Fatal("no gear in the table")
	}
}
