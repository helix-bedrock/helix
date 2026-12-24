package player_test

import (
	"bufio"
	_ "embed"
	"fmt"
	"strings"
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/identifier"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/game/loot"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"
)

// bdsChests are chests BDS 1.26.70 filled when a player opened them, one a line: the loot table, the seed, then slot:item*count/data of
// every slot that holds something. More than one has fewer slots than its table gave stacks.
//
//go:embed testdata/bds_chests.txt
var bdsChests string

// TestChestLootAsBDS fills chests from the tables and seeds of bdsChests and checks each slot holds the item, count and data it holds on
// BDS. Enchantments are left out: BDS draws those anew for every chest.
func TestChestLootAsBDS(t *testing.T) {
	t.Parallel()
	var spilled []player.ItemStack
	w := playertest.Open(t, player.Start{Machines: true, Register: func(s *player.Setup) {
		if err := player.OnChestSpill(s, func(e *player.ChestSpillEvent) {
			spilled = e.Items
			e.Cancel()
		}, player.Normal); err != nil {
			t.Fatal(err)
		}
	}})
	tables, err := loot.NewEntityTables()
	if err != nil {
		t.Fatal(err)
	}
	*w.HostIn.EntityLoot = tables
	at := cube.Pos{1, 69, 1}
	for lines := bufio.NewScanner(strings.NewReader(bdsChests)); lines.Scan(); {
		var table string
		var seed int32
		if _, err := fmt.Sscan(lines.Text(), &table, &seed); err != nil {
			t.Fatal(err)
		}
		w.Run(func(r *world.Region) {
			w.Set(t, r, at, blockname.Chest, nil)
			c, ok := w.Dim.BlockEntityMaker().Load(at, map[string]any{
				nbtkey.ID: nbtkey.BlockEntityChest, nbtkey.LootTable: loot.TablePath(table), nbtkey.LootTableSeed: seed,
			})
			if !ok || !r.SetBlockEntity(at, c) {
				t.Fatal("no chest")
			}
			w.Set(t, r, at, blockname.Air, nil)
		})
		got := []string{table, fmt.Sprint(seed)}
		for slot, it := range spilled {
			if !it.Empty() {
				got = append(got, fmt.Sprintf("%d:%s*%d/%d", slot, identifier.Short(it.Name), it.Count, it.Meta))
			}
		}
		if g := strings.Join(got, " "); g != lines.Text() {
			t.Errorf("chest\n%s, want\n%s", g, lines.Text())
		}
	}
}
