package spawner_test

import (
	"maps"
	"math"
	"reflect"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/identifier"
	"github.com/helix-bedrock/helix/block/spawner"
	"github.com/helix-bedrock/world/cube"
)

// TestTrialSpawnerSaveLoad checks a spawner survives a save and load, and that a template's
// config names become their configs while the ominous one starts from a spawner without any.
func TestTrialSpawnerSaveLoad(t *testing.T) {
	known := configs(t)
	sp := known.LoadTrial(map[string]any{
		"normal_config":  "minecraft:trial_chamber/melee/spider/normal",
		"ominous_config": map[string]any{"total_mobs": float32(9)},
	})
	normal, ominous := sp.Config(false), sp.Config(true)
	if len(normal.Mobs) != 1 || ominous.Total != 9 || ominous.Simultaneous != 2 || len(ominous.Mobs) != 0 {
		t.Fatalf("loaded configs %+v / %+v", normal, ominous)
	}
	const now = 1234
	pos := cube.Pos{1, 2, 3}
	sp.Register(now, 5, 7)
	if !sp.Start() || !sp.Roll(rnd, normal) || sp.Roll(rnd, normal) {
		t.Fatal("a run with players and one kind of mob did not start with it as the next one, for good")
	}
	sp.Spawned(11, now, normal)
	sp.Spawned(12, now, normal)
	sp.KeepMobs(func(id int64) bool { return id == 11 })
	saved := sp.Save(pos)
	back := known.LoadTrial(saved)
	if !reflect.DeepEqual(back.Players(), []int64{5, 7}) || !reflect.DeepEqual(back.Mobs(), []int64{11}) || back.Range() != spawner.RequiredRange ||
		back.Next() == nil || back.Next().Type != entityname.Spider || back.Config(true).Total != 9 || !reflect.DeepEqual(back.Save(pos), saved) {
		t.Fatalf("reloaded %+v", back)
	}
	if back.Reward() != "" {
		t.Fatalf("a run that is not over has the reward %q", back.Reward())
	}
	if !sp.PickReward(rnd, math.MaxInt64, ominous) {
		t.Fatal("no reward was picked")
	}
	back = known.LoadTrial(sp.Save(pos))
	if back.Reward() == "" || back.Reward() != sp.Reward() {
		t.Fatalf("reward %q came back as %q", sp.Reward(), back.Reward())
	}
}

// TestTrialEjectVelocity checks a thrown reward's push is the same towards +x and +z and
// the lift is 0.2, give or take the gaussian noise.
func TestTrialEjectVelocity(t *testing.T) {
	for range 1000 {
		v := spawner.EjectVelocity(rnd)
		if v[0] < -0.2 || v[0] > 0.3 || v[2] < -0.2 || v[2] > 0.3 || v[1] < -0.05 || v[1] > 0.45 {
			t.Fatalf("eject velocity %v", v)
		}
	}
}

// TestTrialDropInRange checks the ominous drop range is measured from the spawner's middle
// to the player's feet, with the range itself just out.
func TestTrialDropInRange(t *testing.T) {
	pos := cube.Pos{10, 64, 10}
	known := configs(t)
	sp := known.NewTrial()
	for _, c := range []struct {
		feet mgl32.Vec3
		want bool
	}{
		{mgl32.Vec3{10.5, 64.5, 24.4}, true},
		{mgl32.Vec3{10.5, 64.5, 24.5}, false}, // exactly 14 from the middle
		{mgl32.Vec3{10, 64, 24}, true},        // 14 from the corner but nearer the middle
		{mgl32.Vec3{10.5, 50.4, 10.5}, false},
	} {
		if got := sp.ItemInRange(c.feet, pos); got != c.want {
			t.Errorf("feet %v: in range %v, want %v", c.feet, got, c.want)
		}
	}
}

// TestTrialConfigsAsBDS gives a spawner configs as map makers may write them, and checks what is saved
// against what BDS 1.26.70 saved for the same, and that it loads and saves the same again.
func TestTrialConfigsAsBDS(t *testing.T) {
	const zombie, unknown = "minecraft:trial_chamber/melee/zombie/normal", "my:own"
	known := configs(t)
	without := known.Without.Save().(map[string]any)
	save := func(m map[string]any) map[string]any {
		sp := known.LoadTrial(m)
		return sp.Save(cube.Pos{})
	}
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
		for given, other := range map[string]string{spawner.KeyNormalConfig: spawner.KeyOminousConfig, spawner.KeyOminousConfig: spawner.KeyNormalConfig} {
			saved := save(map[string]any{given: c.given})
			again := save(saved)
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
		if got := save(map[string]any{spawner.KeySpawnData: c.given})[spawner.KeySpawnData]; !reflect.DeepEqual(got, any(c.want)) {
			t.Errorf("next mob %v is saved as %v, want %v", c.given, got, c.want)
		}
	}
}

// TestTrialRun checks a run from its first player to the end of its cooldown.
func TestTrialRun(t *testing.T) {
	known := configs(t)
	sp := known.LoadTrial(map[string]any{spawner.KeyNormalConfig: "minecraft:trial_chamber/melee/spider/normal"})
	cfg := sp.Config(false)
	if sp.Start() || sp.Register(0) {
		t.Fatal("a run started without players")
	}
	now := int64(1000)
	sp.Register(now, 1)
	if !sp.Start() || !sp.Registered(1) || sp.Registered(2) || sp.SpawnDue(now+39, cfg) || !sp.SpawnDue(now+40, cfg) {
		t.Fatal("the first mob comes 40 ticks after the first player")
	}
	total, simultaneous := cfg.Limits(1)
	now += 40
	for id := range int64(total) {
		if sp.Finished(now, cfg) {
			t.Fatalf("finished after %d of %d mobs", id, total)
		}
		sp.Spawned(id, now, cfg)
		now += int64(cfg.TicksBetween)
		if len(sp.Mobs()) == int(simultaneous) {
			if sp.SpawnDue(now, cfg) {
				t.Fatalf("%d mobs live and another is due", simultaneous)
			}
			if !sp.KeepMobs(func(int64) bool { return false }) || sp.Tracked(id) {
				t.Fatal("dead mobs still count")
			}
		}
	}
	sp.KeepMobs(func(int64) bool { return false })
	if sp.SpawnDue(now, cfg) || !sp.Finished(now, cfg) {
		t.Fatal("every mob is dead and the run is not over")
	}
	if sp.PickReward(rnd, now+39, cfg) || !sp.PickReward(rnd, now+40, cfg) || sp.Reward() == "" || !sp.RewardDue(now+60, cfg) || sp.RewardDue(now+61, cfg) {
		t.Fatal("the reward is picked 40 ticks after the end, and thrown every 30")
	}
	sp.Paid()
	if end := now + int64(cfg.Cooldown); len(sp.Players()) != 0 || sp.Rested(end-1) || !sp.Rested(end) || sp.Clear() {
		t.Fatal("the cooldown did not end with nothing left of the run")
	}
}

// TestTrialRestarts checks what turning ominous and a spawn egg leave of a run.
func TestTrialRestarts(t *testing.T) {
	known := configs(t)
	sp := known.LoadTrial(map[string]any{spawner.KeyNormalConfig: "minecraft:trial_chamber/melee/spider/normal"})
	cfg := sp.Config(false)
	sp.Register(0, 1)
	sp.Roll(rnd, cfg)
	sp.Spawned(5, 0, cfg)
	sp.TurnOminous(100)
	if between := int64(sp.Config(true).TicksBetween); sp.Next() != nil || len(sp.Mobs()) != 0 || !sp.Registered(1) || sp.SpawnDue(99+between, sp.Config(true)) {
		t.Fatalf("ominous with %+v", sp)
	}
	sp.SetMob(entityname.Pig)
	for _, ominous := range []bool{false, true} {
		if c := sp.Config(ominous); c.Name != "" || len(c.Mobs) != 1 || c.Mobs[0].Type != entityname.Pig {
			t.Fatalf("config after an egg %+v", c)
		}
	}
	if sp.Clear() {
		t.Fatal("an egg left something of the run")
	}
	if spawner.OmenTicks(1) != 2*spawner.OmenTicks(0) {
		t.Fatal("a stronger omen lasts a level longer")
	}
}

// TestTrialSpot checks where mobs are tried: within the range along x and z, one block up or down.
func TestTrialSpot(t *testing.T) {
	c := configs(t).Without
	pos := cube.Pos{-10, 64, 10}
	reach := float32(c.SpawnRange)
	for range 1000 {
		at := c.Spot(rnd, pos)
		if x, z := at[0]+9.5, at[2]-10.5; x < -reach || x > reach || z < -reach || z > reach || at[1] < 63 || at[1] > 65 {
			t.Fatalf("spot %v", at)
		}
	}
	n := int(c.SpawnRange)
	if !c.InRange(pos, pos.Add(cube.Pos{-n, 0, 0})) || c.InRange(pos, pos.Add(cube.Pos{-n, 1, 0})) || c.InRange(pos, pos.Add(cube.Pos{1, 0, n})) {
		t.Fatal("the range is counted along the axes")
	}
}
