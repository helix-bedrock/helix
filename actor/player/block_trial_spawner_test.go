package player

import (
	"maps"
	"reflect"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/identifier"
	"github.com/helix-bedrock/helix/block/spawner"
	"github.com/helix-bedrock/world/cube"
)

// teachTrials gives a host the trial spawner configs, which it needs to make block entities.
func teachTrials(t testing.TB, h *Host) {
	t.Helper()
	trials, err := spawner.LoadConfigs()
	if err != nil {
		t.Fatal(err)
	}
	if h.game == nil {
		h.game = &gameplay{gameTables: &gameTables{}}
	}
	h.game.trials = trials
}

// trialHost is a host that knows the trial spawner configs and nothing else.
func trialHost(t testing.TB) *Host {
	t.Helper()
	h := (&Host{}).putOn(&Server{})
	teachTrials(t, h)
	return h
}

// TestTrialSpawnerSaveLoad checks a spawner survives a save and load, and that a template's
// config names become their configs while the ominous one starts from a spawner without any.
func TestTrialSpawnerSaveLoad(t *testing.T) {
	h := trialHost(t)
	reward := h.game.trials.Without.Eject[0].Name
	sp := h.loadTrialSpawner(map[string]any{
		"normal_config":  "minecraft:trial_chamber/melee/spider/normal",
		"ominous_config": map[string]any{"total_mobs": float32(9)},
	})
	if len(sp.normal.Mobs) != 1 || sp.ominous.Total != 9 || sp.ominous.Simultaneous != 2 || len(sp.ominous.Mobs) != 0 {
		t.Fatalf("loaded configs %+v / %+v", sp.normal, sp.ominous)
	}
	sp.registered = []int64{5, 7}
	sp.tracked = []int64{11}
	sp.totalSpawned, sp.nextSpawn, sp.cooldownEnd = 3, 1234, 5678
	sp.selectedLoot = reward
	sp.spawnData = &sp.normal.Mobs[0]
	back := h.loadTrialSpawner(sp.SaveData(cube.Pos{1, 2, 3}))
	if len(back.registered) != 2 || back.registered[1] != 7 || len(back.tracked) != 1 || back.totalSpawned != 3 ||
		back.nextSpawn != 1234 || back.cooldownEnd != 5678 || back.selectedLoot != reward ||
		back.spawnData == nil || back.spawnData.Type != entityname.Spider || back.ominous.Total != 9 || back.requiredRange != trialRequiredRange {
		t.Fatalf("reloaded %+v", back)
	}
	if _, ok := h.newTrialSpawner().SaveData(cube.Pos{})[trialKeySelectedLoot]; ok {
		t.Fatal("an empty selected loot table was saved")
	}
}

// TestTrialEjectVelocity checks a thrown reward's push is the same towards +x and +z and
// the lift is 0.2, give or take the gaussian noise.
func TestTrialEjectVelocity(t *testing.T) {
	for range 1000 {
		v := trialEjectVelocity()
		if v[0] < -0.2 || v[0] > 0.3 || v[2] < -0.2 || v[2] > 0.3 || v[1] < -0.05 || v[1] > 0.45 {
			t.Fatalf("eject velocity %v", v)
		}
	}
}

// TestTrialDropInRange checks the ominous drop range is measured from the spawner's middle
// to the player's feet, with the range itself just out.
func TestTrialDropInRange(t *testing.T) {
	pos := cube.Pos{10, 64, 10}
	for _, c := range []struct {
		feet mgl32.Vec3
		want bool
	}{
		{mgl32.Vec3{10.5, 64.5, 24.4}, true},
		{mgl32.Vec3{10.5, 64.5, 24.5}, false}, // exactly 14 from the middle
		{mgl32.Vec3{10, 64, 24}, true},        // 14 from the corner but nearer the middle
		{mgl32.Vec3{10.5, 50.4, 10.5}, false},
	} {
		if got := trialDropInRange(c.feet, pos, 14); got != c.want {
			t.Errorf("feet %v: in range %v, want %v", c.feet, got, c.want)
		}
	}
}

// TestTrialConfigsAsBDS gives a spawner configs as map makers may write them, and checks what is saved
// against what BDS 1.26.70 saved for the same, and that it loads and saves the same again.
func TestTrialConfigsAsBDS(t *testing.T) {
	const zombie, unknown = "minecraft:trial_chamber/melee/zombie/normal", "my:own"
	h := trialHost(t)
	without := h.game.trials.Without.Save().(map[string]any)
	with := func(changes map[string]any) map[string]any {
		m := maps.Clone(without)
		maps.Copy(m, changes)
		return m
	}
	mobs := func(entity, equipment map[string]any, weight ...any) map[string]any {
		m := map[string]any{spawner.KeyEntity: entity}
		if equipment != nil {
			m[spawner.KeyEquipment] = equipment
		}
		entry := map[string]any{spawner.KeyData: m}
		if len(weight) > 0 {
			entry[spawner.KeyWeight] = weight[0]
		}
		return map[string]any{spawner.KeyPotentials: []any{entry}}
	}
	gear := func(table string, chances any) map[string]any {
		return map[string]any{spawner.KeyEquipTable: table, spawner.KeyDropChances: chances}
	}
	eject := func(entries ...any) map[string]any { return map[string]any{spawner.KeyEject: entries} }
	const id, quarter = spawner.KeyEntityID, float32(0.25)
	for _, c := range []struct {
		name        string
		given, want any
	}{
		{"known name", zombie, zombie},
		{"unknown name", unknown, without},
		{"known name without its namespace", identifier.Short(zombie), without},
		{"nothing", nil, without},
		{"part of a config", map[string]any{spawner.KeySpawnRange: int32(2)}, with(map[string]any{spawner.KeySpawnRange: int32(2)})},
		{"numbers of another kind", map[string]any{spawner.KeyTotal: int32(9), spawner.KeySpawnRange: float32(7), spawner.KeyCooldown: int64(5)}, without},
		{"below zero", map[string]any{spawner.KeyTotal: float32(-1), spawner.KeySpawnRange: int32(-3)}, with(map[string]any{spawner.KeyTotal: float32(-1), spawner.KeySpawnRange: int32(-3)})},
		{"mob with an event", mobs(map[string]any{id: entityname.Slime + "<spawn_large>"}, nil), with(mobs(map[string]any{id: entityname.Slime}, nil, int32(1)))},
		{"mob without a namespace", mobs(map[string]any{id: identifier.Short(entityname.Creeper)}, nil, int32(-3)), with(mobs(map[string]any{id: entityname.Creeper}, nil, int32(-3)))},
		{"mob with a size and more", mobs(map[string]any{id: entityname.Slime, spawner.KeySize: int32(0), spawner.KeyBaby: uint8(5), "powered": uint8(1)}, nil), with(mobs(map[string]any{id: entityname.Slime, spawner.KeySize: int32(0), spawner.KeyBaby: uint8(1)}, nil, int32(1)))},
		{"mob of no type", mobs(map[string]any{}, nil), without},
		{"one chance", mobs(map[string]any{id: entityname.Zombie}, gear("minecraft:my/own", quarter)), with(mobs(map[string]any{id: entityname.Zombie}, gear("loot_tables/my/own.json", map[string]any{
			"mainhand": quarter, "offhand": quarter, "head": quarter, "chest": quarter, "legs": quarter, "feet": quarter,
		}), int32(1)))},
		{"some chances", mobs(map[string]any{id: entityname.Zombie}, gear("my/own", map[string]any{"head": quarter, "body": quarter, "feet": int32(1)})), with(mobs(map[string]any{id: entityname.Zombie}, gear("my/own", map[string]any{"head": quarter}), int32(1)))},
		{"tables", eject(map[string]any{spawner.KeyData: "minecraft:a"}, map[string]any{spawner.KeyData: "b", spawner.KeyWeight: int32(2)}, map[string]any{spawner.KeyData: ""}, map[string]any{spawner.KeyWeight: int32(1)}),
			with(eject(map[string]any{spawner.KeyData: "loot_tables/a.json", spawner.KeyWeight: int32(0)}, map[string]any{spawner.KeyData: "b", spawner.KeyWeight: int32(2)}))},
	} {
		// The other config stays that of a spawner without one, whichever is given.
		for given, other := range map[string]string{trialKeyNormalConfig: trialKeyOminousConfig, trialKeyOminousConfig: trialKeyNormalConfig} {
			saved := h.loadTrialSpawner(map[string]any{given: c.given}).SaveData(cube.Pos{})
			again := h.loadTrialSpawner(saved).SaveData(cube.Pos{})
			if !reflect.DeepEqual(saved[given], c.want) || !reflect.DeepEqual(saved[other], any(without)) {
				t.Errorf("%s, %s: saved %v and %v, want %v", given, c.name, saved[given], saved[other], c.want)
			}
			if !reflect.DeepEqual(again, saved) {
				t.Errorf("%s, %s: a second save gives %v, not %v", given, c.name, again, saved)
			}
		}
	}
	for _, c := range []struct{ given, want map[string]any }{
		{map[string]any{spawner.KeyNextType: entityname.Husk, spawner.KeyNextWeight: int32(5), spawner.KeyEquipment: gear("a", []any{})}, map[string]any{spawner.KeyNextType: entityname.Husk, spawner.KeyNextWeight: int32(5), spawner.KeyEquipment: gear("a", map[string]any{})}},
		{map[string]any{spawner.KeyEntity: map[string]any{id: entityname.Creeper}}, map[string]any{spawner.KeyNextType: entityname.Creeper, spawner.KeyNextWeight: int32(0)}},
	} {
		if got := h.loadTrialSpawner(map[string]any{trialKeySpawnData: c.given}).SaveData(cube.Pos{})[trialKeySpawnData]; !reflect.DeepEqual(got, any(c.want)) {
			t.Errorf("next mob %v is saved as %v, want %v", c.given, got, c.want)
		}
	}
}
