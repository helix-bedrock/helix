package player

import (
	"fmt"
	"maps"
	"strings"
	"testing"

	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"
)

// TestNoContentsReachClients checks every block entity type the engine makes, new and loaded
// from a save that holds items, a loot table and its seed: no client gets any of them.
func TestNoContentsReachClients(t *testing.T) {
	const secret = "SECRET_table"
	p := testPlayer(t)
	var err error
	teachTrials(t, p.s)
	if p.s.chests, err = newChestTable(p.s.reg.Blocks); err != nil {
		t.Fatal(err)
	}
	maker, at := chestEntities{s: p.s}, cube.Pos{1, 2, 3}
	seen := map[string]bool{}
	for block := range p.s.reg.Blocks.Count() {
		fresh := maker.New(uint32(block)) //nolint:gosec // state IDs fit
		if fresh == nil {
			continue
		}
		saved := maps.Clone(fresh.SaveData(at))
		id, _ := saved[nbtkey.ID].(string)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		saved[nbtkey.LootTable], saved[nbtkey.LootTableSeed] = secret, int64(99)
		if _, ok := saved["config"]; ok {
			saved["config"] = map[string]any{"loot_table": secret}
		}
		hidden := map[string]any{"Name": "minecraft:diamond", "Count": uint8(5), "Damage": int16(0), nbtkey.Slot: uint8(0)}
		shows := id == nbtkey.BlockEntityShelf || id == nbtkey.BlockEntityChiseledBookshelf
		if !shows {
			saved[nbtkey.Items] = []any{hidden}
		}
		if id == nbtkey.BlockEntityBrushableBlock || id == nbtkey.BlockEntityDecoratedPot {
			saved["item"] = hidden
		}
		loaded, ok := maker.Load(at, saved)
		if !ok {
			t.Errorf("%s is made but not loaded", id)
			continue
		}
		for way, view := range map[string]map[string]any{
			"live": world.SavedNetworkData(loaded.NetworkData(at)), "stored": world.SavedNetworkData(saved),
		} {
			for _, s := range []string{secret, nbtkey.LootTableSeed, "minecraft:diamond"} {
				if strings.Contains(fmt.Sprint(view), s) {
					t.Errorf("%s, %s: the client gets %s: %v", id, way, s, view)
				}
			}
			for _, k := range []string{nbtkey.ID, nbtkey.X, nbtkey.Y, nbtkey.Z} {
				if _, ok := view[k]; !ok {
					t.Errorf("%s, %s: the client cannot place it without %s: %v", id, way, k, view)
				}
			}
		}
	}
	for _, id := range []string{
		nbtkey.BlockEntityChest, nbtkey.BlockEntityBarrel, nbtkey.BlockEntityShulkerBox, nbtkey.BlockEntityCrafter,
		nbtkey.BlockEntityBrushableBlock, nbtkey.BlockEntityDecoratedPot, nbtkey.BlockEntityVault, nbtkey.BlockEntityTrialSpawner,
	} {
		if !seen[id] {
			t.Errorf("%s was not checked", id)
		}
	}
}

// TestTrialSpawnerFromBDS checks the current mob of a spawner BDS saved, by type alone, is
// kept, and is saved in that form.
func TestTrialSpawnerFromBDS(t *testing.T) {
	h := trialHost(t)
	sp := h.loadTrialSpawner(map[string]any{
		"normal_config": "minecraft:trial_chamber/melee/spider/normal",
		"spawn_data":    map[string]any{"TypeId": "minecraft:spider", "Weight": int32(1)},
	})
	if next := sp.rules.Next(); next == nil || *next != sp.rules.Config(false).Mobs[0] {
		t.Fatalf("loaded %+v", next)
	}
	if d, _ := sp.SaveData(cube.Pos{})["spawn_data"].(map[string]any); d["TypeId"] != "minecraft:spider" {
		t.Fatalf("saved %+v", d)
	}
}
