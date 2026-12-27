package player

import (
	"testing"

	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/world/cube"
)

// TestVaultKeyFits checks the key rules: same item and aux, at least the key's count.
func TestVaultKeyFits(t *testing.T) {
	v := (&Host{}).putOn(&Server{}).newVault()
	v.key = ItemStack{Name: itemname.OminousTrialKey, Count: 2}
	for _, tc := range []struct {
		held ItemStack
		want bool
	}{
		{ItemStack{Name: itemname.OminousTrialKey, Count: 2}, true},
		{ItemStack{Name: itemname.OminousTrialKey, Count: 5}, true},
		{ItemStack{Name: itemname.OminousTrialKey, Count: 1}, false},
		{ItemStack{Name: itemname.TrialKey, Count: 2}, false},
		{ItemStack{Name: itemname.OminousTrialKey, Meta: 1, Count: 2}, false},
		{ItemStack{}, false},
	} {
		if got := v.keyFits(tc.held); got != tc.want {
			t.Fatalf("%+v: %v, want %v", tc.held, got, tc.want)
		}
	}
}

// TestVaultOpen checks an open: an empty roll changes nothing; a roll sets the items, the
// 14-tick unlock and the rewarded player, and items come out last first with the progress.
func TestVaultOpen(t *testing.T) {
	v := (&Host{}).putOn(&Server{}).newVault()
	if v.open(9, 100, nil) || len(v.rewarded) != 0 || v.resumeAt != 0 {
		t.Fatal("empty roll opened the vault")
	}
	roll := []ItemStack{{Name: "minecraft:arrow", Count: 4}, {Name: "minecraft:emerald", Count: 2}}
	if !v.open(9, 100, roll) {
		t.Fatal("roll did not open")
	}
	if v.resumeAt != 100+vaultUnlockTicks || v.totalEject != 2 || v.display.Name != "minecraft:emerald" || !v.wasRewarded(9) {
		t.Fatalf("opened %+v", v)
	}
	it, p := v.popEject()
	if it.Name != "minecraft:emerald" || p != 0 {
		t.Fatalf("first eject %s %v", it.Name, p)
	}
	it, p = v.popEject()
	if it.Name != "minecraft:arrow" || p != 1 || len(v.toEject) != 0 {
		t.Fatalf("second eject %s %v", it.Name, p)
	}
}

// TestVaultRewardedCap checks the rewarded list keeps the newest 128.
func TestVaultRewardedCap(t *testing.T) {
	v := (&Host{}).putOn(&Server{}).newVault()
	for id := int64(1); id <= vaultMaxRewarded+3; id++ {
		v.addRewarded(id)
	}
	if len(v.rewarded) != vaultMaxRewarded || v.rewarded[0] != 4 || v.rewarded[vaultMaxRewarded-1] != vaultMaxRewarded+3 || v.wasRewarded(3) {
		t.Fatalf("rewarded %d, first %d", len(v.rewarded), v.rewarded[0])
	}
}

// TestVaultSaveLoad checks a vault survives a save and load, and that a template's config
// (as worldgen places it) gives its key and loot table.
func TestVaultSaveLoad(t *testing.T) {
	h := (&Host{}).putOn(&Server{})
	v := h.loadVault(map[string]any{"config": map[string]any{
		"key_item":   map[string]any{"Name": itemname.OminousTrialKey, "Count": uint8(1), "Damage": int16(0)},
		"loot_table": "loot_tables/chests/trial_chambers/reward_ominous.json",
	}})
	if v.key.Name != itemname.OminousTrialKey || v.lootTable != "loot_tables/chests/trial_chambers/reward_ominous.json" || v.activation != vaultActivationRange {
		t.Fatalf("template config %+v", v)
	}
	v.open(7, 50, []ItemStack{{Name: "minecraft:diamond", Count: 1}})
	v.connected = []int64{7, 8}
	out := v.SaveData(cube.Pos{1, 2, 3})
	data, _ := out["data"].(map[string]any)
	if _, ok := data["connected_players"]; ok || out["shared_data"] != nil || out["server_data"] != nil {
		t.Fatalf("saved layout %+v", out)
	}
	if n, ok := data["total_ejections_needed"].(int64); !ok || n != 1 {
		t.Fatalf("total ejections %#v", data["total_ejections_needed"])
	}
	back := h.loadVault(out)
	if back.key.Name != itemname.OminousTrialKey || back.resumeAt != 50+vaultUnlockTicks || len(back.toEject) != 1 ||
		back.totalEject != 1 || !back.wasRewarded(7) || len(back.connected) != 0 || back.display.Name != "minecraft:diamond" {
		t.Fatalf("reloaded %+v", back)
	}
	// An older Helix's layout still loads.
	old := h.loadVault(map[string]any{"server_data": map[string]any{
		"state_updating_resumes_at": int64(9), "total_ejections_needed": int32(3), "rewarded_players": []any{int64(5)},
	}})
	if old.resumeAt != 9 || old.totalEject != 3 || !old.wasRewarded(5) {
		t.Fatalf("old layout %+v", old)
	}
}

// TestVaultNetworkData checks clients get only the shown item, the connected players and
// the particle range.
func TestVaultNetworkData(t *testing.T) {
	v := (&Host{}).putOn(&Server{}).newVault()
	v.connected = []int64{4}
	d := v.NetworkData(cube.Pos{})
	if _, ok := d["display_item"]; ok || d["config"] != nil || d["connected_particle_range"] != vaultParticleRange {
		t.Fatalf("network data %+v", d)
	}
	if ids, _ := d["connected_players"].([]any); len(ids) != 1 || ids[0] != int64(4) {
		t.Fatalf("connected %+v", d["connected_players"])
	}
}

// TestVaultRejectThrottle checks a reject plays 15 ticks past the stored time, which moves
// 15 ticks ahead: once per 30 ticks.
func TestVaultRejectThrottle(t *testing.T) {
	v := (&Host{}).putOn(&Server{}).newVault()
	if !v.rejectAllowed(100) || v.rejectAllowed(129) || !v.rejectAllowed(130) {
		t.Fatal("reject throttle")
	}
}

// TestVaultLootSeed checks the key roll's seed is the same for one player and differs for
// another player or vault.
func TestVaultLootSeed(t *testing.T) {
	a := vaultLootSeed(42, cube.Pos{1, 2, 3}, 7)
	if a != vaultLootSeed(42, cube.Pos{1, 2, 3}, 7) || a == vaultLootSeed(42, cube.Pos{1, 2, 3}, 8) || a == vaultLootSeed(42, cube.Pos{1, 2, 4}, 7) {
		t.Fatal("vault loot seed")
	}
}
