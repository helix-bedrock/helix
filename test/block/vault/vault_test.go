// Package vault_test checks when vaults open, for whom, what they throw out, and how they are saved.
package vault_test

import (
	"testing"

	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/block/vault"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/world/cube"
)

// withKey is a vault that a key opens.
func withKey(key item.Stack) vault.Vault {
	return vault.Load(map[string]any{"config": map[string]any{"key_item": key.NBT(0, false)}}, item.FromNBT)
}

// reward is a roll of two stacks.
func reward() []item.Stack {
	return []item.Stack{{Name: itemname.Arrow, Count: 4}, {Name: itemname.Emerald, Count: 2}}
}

// TestVaultKeyFits checks the key rules: same item and aux, at least the key's count.
func TestVaultKeyFits(t *testing.T) {
	v := withKey(item.Stack{Name: itemname.OminousTrialKey, Count: 2})
	for _, tc := range []struct {
		held item.Stack
		want bool
	}{
		{item.Stack{Name: itemname.OminousTrialKey, Count: 2}, true},
		{item.Stack{Name: itemname.OminousTrialKey, Count: 5}, true},
		{item.Stack{Name: itemname.OminousTrialKey, Count: 1}, false},
		{item.Stack{Name: itemname.TrialKey, Count: 2}, false},
		{item.Stack{Name: itemname.OminousTrialKey, Meta: 1, Count: 2}, false},
		{item.Stack{}, false},
	} {
		if got := v.KeyFits(tc.held); got != tc.want {
			t.Fatalf("%+v: %v, want %v", tc.held, got, tc.want)
		}
	}
}

// TestVaultOpen checks an open: an empty roll changes nothing; a roll sets the items, the
// 14-tick unlock and the rewarded player, and items come out last first with the progress.
func TestVaultOpen(t *testing.T) {
	v := vault.New()
	if v.Open(9, 100, nil) || v.Rewarded(9) || !v.Due(0) {
		t.Fatal("empty roll opened the vault")
	}
	if !v.Open(9, 100, reward()) {
		t.Fatal("roll did not open")
	}
	if v.Due(99+vault.UnlockTicks) || !v.Due(100+vault.UnlockTicks) || v.Display().Name != itemname.Emerald || !v.Rewarded(9) {
		t.Fatalf("opened %+v", v)
	}
	if a := v.Update(vault.Unlocking, 114); a != vault.OpenShutter || v.Due(133) || !v.Due(134) {
		t.Fatalf("unlocked: act %d", a)
	}
	for i, want := range []struct {
		name, next string
		progress   float32
	}{{itemname.Emerald, itemname.Arrow, 0}, {itemname.Arrow, "", 1}} {
		if a := v.Update(vault.Ejecting, 134); a != vault.Throw {
			t.Fatalf("eject %d: act %d", i, a)
		}
		if it, next, p := v.Eject(); it.Name != want.name || next.Name != want.next || p != want.progress {
			t.Fatalf("eject %d: %s then %q, progress %v", i, it.Name, next.Name, p)
		}
	}
	if a := v.Update(vault.Ejecting, 134); a != vault.Look {
		t.Fatalf("empty: act %d", a)
	}
}

// TestVaultRewardedCap checks the rewarded list keeps the newest 128.
func TestVaultRewardedCap(t *testing.T) {
	v := vault.New()
	for id := int64(1); id <= vault.MaxRewarded+3; id++ {
		v.Open(id, 0, reward())
	}
	if v.Rewarded(3) || !v.Rewarded(4) || !v.Rewarded(vault.MaxRewarded+3) {
		t.Fatal("not the newest are kept")
	}
}

// TestVaultLook checks the ranges players are looked for in, and the state and the change they make.
func TestVaultLook(t *testing.T) {
	v := vault.New()
	if v.Update(vault.Inactive, 0) != vault.Look || v.Update(vault.Active, 0) != vault.Look {
		t.Fatal("a closed vault looks for players")
	}
	if in, on := v.Reach(vault.Inactive), v.Reach(vault.Active); in != 4 || on != 4.5 || v.Reach(vault.Ejecting) != on {
		t.Fatalf("reach %v and %v", in, on)
	}
	for i, c := range []struct {
		found   []int64
		state   vault.State
		changed bool
	}{{nil, vault.Inactive, false}, {[]int64{2, 1}, vault.Active, true}, {[]int64{1, 2}, vault.Active, false}, {[]int64{1}, vault.Active, true}, {nil, vault.Inactive, true}} {
		if state, changed := v.Connect(c.found); state != c.state || changed != c.changed {
			t.Errorf("look %d: state %d, changed %v", i, state, changed)
		}
	}
}

// TestVaultStates checks each state is found again by its value, and any other value is inactive.
func TestVaultStates(t *testing.T) {
	for s := vault.Inactive; s <= vault.Ejecting; s++ {
		if got := vault.StateOf(s.Value()); got != s {
			t.Errorf("state %d is %q, which is %d", s, s.Value(), got)
		}
	}
	if vault.StateOf("") != vault.Inactive {
		t.Error("no value is not inactive")
	}
	if !vault.DisplayDue(vault.Active, 40) || vault.DisplayDue(vault.Active, 41) || vault.DisplayDue(vault.Inactive, 40) {
		t.Error("the shown item changes every 20 ticks while active")
	}
}

// TestVaultSaveLoad checks a vault survives a save and load, and that a template's config
// (as worldgen places it) gives its key and loot table.
func TestVaultSaveLoad(t *testing.T) {
	const table = "loot_tables/chests/trial_chambers/reward_ominous.json"
	v := vault.Load(map[string]any{"config": map[string]any{
		"key_item":   map[string]any{"Name": itemname.OminousTrialKey, "Count": uint8(1), "Damage": int16(0)},
		"loot_table": table,
	}}, item.FromNBT)
	if v.Key().Name != itemname.OminousTrialKey || v.LootTable() != table || v.DisplayTable() != table || v.Reach(vault.Inactive) != 4 {
		t.Fatalf("template config %+v", v)
	}
	v.Open(7, 50, []item.Stack{{Name: itemname.Diamond, Count: 1}})
	v.Connect([]int64{7, 8})
	out := v.Save(cube.Pos{1, 2, 3})
	data, _ := out["data"].(map[string]any)
	if _, ok := data["connected_players"]; ok || out["shared_data"] != nil || out["server_data"] != nil {
		t.Fatalf("saved layout %+v", out)
	}
	if n, ok := data["total_ejections_needed"].(int64); !ok || n != 1 {
		t.Fatalf("total ejections %#v", data["total_ejections_needed"])
	}
	back := vault.Load(out, item.FromNBT)
	if back.Key().Name != itemname.OminousTrialKey || back.Due(49+vault.UnlockTicks) || !back.Rewarded(7) || back.Display().Name != itemname.Diamond {
		t.Fatalf("reloaded %+v", back)
	}
	if _, changed := back.Connect(nil); changed {
		t.Fatal("the players near were saved")
	}
	if it, _, p := back.Eject(); it.Name != itemname.Diamond || p != 1 {
		t.Fatalf("reloaded with %s to throw out, progress %v", it.Name, p)
	}
	// An older Helix's layout still loads.
	old := vault.Load(map[string]any{"server_data": map[string]any{
		"state_updating_resumes_at": int64(9), "total_ejections_needed": int32(3), "rewarded_players": []any{int64(5)},
	}}, item.FromNBT)
	kept, _ := old.Save(cube.Pos{})["data"].(map[string]any)
	if old.Due(8) || !old.Due(9) || kept["total_ejections_needed"] != int64(3) || !old.Rewarded(5) {
		t.Fatalf("old layout %+v", old)
	}
}

// TestVaultNetworkData checks clients get only the shown item, the connected players and
// the particle range.
func TestVaultNetworkData(t *testing.T) {
	v := vault.New()
	v.Connect([]int64{4})
	d := v.Network(cube.Pos{})
	if _, ok := d["display_item"]; ok || d["config"] != nil || d["connected_particle_range"] != vault.ParticleRange {
		t.Fatalf("network data %+v", d)
	}
	if ids, _ := d["connected_players"].([]any); len(ids) != 1 || ids[0] != int64(4) {
		t.Fatalf("connected %+v", d["connected_players"])
	}
	if shown := (item.Stack{Name: itemname.Diamond, Count: 1}); !v.SetDisplay(shown) || v.SetDisplay(shown) || v.Network(cube.Pos{})["display_item"] == nil {
		t.Fatal("a new item is shown once")
	}
}

// TestVaultRejectThrottle checks a reject plays 15 ticks past the stored time, which moves
// 15 ticks ahead: once per 30 ticks.
func TestVaultRejectThrottle(t *testing.T) {
	v := vault.New()
	if !v.RejectAllowed(100) || v.RejectAllowed(129) || !v.RejectAllowed(130) {
		t.Fatal("reject throttle")
	}
}

// TestVaultLootSeed checks the key roll's seed is the same for one player and differs for
// another player or vault.
func TestVaultLootSeed(t *testing.T) {
	a := vault.LootSeed(42, cube.Pos{1, 2, 3}, 7)
	if a != vault.LootSeed(42, cube.Pos{1, 2, 3}, 7) || a == vault.LootSeed(42, cube.Pos{1, 2, 3}, 8) || a == vault.LootSeed(42, cube.Pos{1, 2, 4}, 7) {
		t.Fatal("vault loot seed")
	}
}
