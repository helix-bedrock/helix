package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/game/loot"
	"github.com/helix-bedrock/world/cube"
)

// teachTrials gives a host the trial spawner configs, which it needs to make block entities.
func teachTrials(t testing.TB, h *Host) {
	t.Helper()
	trials, err := loadTrialConfigs()
	if err != nil {
		t.Fatal(err)
	}
	if h.game == nil {
		h.game = &gameplay{}
	}
	h.game.trials = trials
}

// trialHost is a host that knows the trial spawner configs and nothing else.
func trialHost(t testing.TB) *Host {
	t.Helper()
	h := &Host{}
	teachTrials(t, h)
	return h
}

// TestTrialLimits checks the run's mob counts per registered player.
func TestTrialLimits(t *testing.T) {
	c := trialHost(t).game.trials.without
	for _, tc := range []struct {
		players             int
		total, simultaneous int32
	}{{0, 6, 2}, {1, 6, 2}, {2, 8, 3}, {4, 12, 5}} {
		if total, sim := c.limits(tc.players); total != tc.total || sim != tc.simultaneous {
			t.Fatalf("%d players: %d/%d, want %d/%d", tc.players, total, sim, tc.total, tc.simultaneous)
		}
	}
	named := trialHost(t).game.trials.named
	melee, ok := named["minecraft:trial_chamber/melee/zombie/normal"]
	if !ok {
		t.Fatal("melee zombie config missing")
	}
	// 3 + 0.5 per extra player, truncated.
	if _, sim := melee.limits(2); sim != 3 {
		t.Fatalf("melee 2 players simultaneous %d, want 3", sim)
	}
	if _, sim := melee.limits(3); sim != 4 {
		t.Fatalf("melee 3 players simultaneous %d, want 4", sim)
	}
}

// TestTrialNamedConfigs checks the trial chamber configs built from their names.
func TestTrialNamedConfigs(t *testing.T) {
	named := trialHost(t).game.trials.named
	slow, ok := named["minecraft:trial_chamber/slow_ranged/poison_skeleton/normal"]
	if !ok || slow.ticksBetween != 160 || slow.simultaneous != 4 || slow.simultaneousPerPlayer != 2 || slow.mobs[0].typ != entityname.Bogged {
		t.Fatalf("slow ranged %+v", slow)
	}
	breeze, ok := named["minecraft:trial_chamber/breeze/ominous"]
	if !ok || breeze.total != 4 || breeze.simultaneous != 2 || len(breeze.eject) != 2 || breeze.eject[0].weight != 3 {
		t.Fatalf("ominous breeze %+v", breeze)
	}
	zombie, ok := named["minecraft:trial_chamber/small_melee/baby_zombie/ominous"]
	if !ok || !zombie.mobs[0].baby || zombie.mobs[0].equipment != "loot_tables/equipment/trial_chamber_melee.json" || zombie.simultaneous != 2 || zombie.total != 6 {
		t.Fatalf("ominous baby zombie %+v", zombie)
	}
	slime, ok := named["minecraft:trial_chamber/small_melee/slime/normal"]
	if !ok || len(slime.mobs) != 2 || slime.mobs[0].event != "minecraft:spawn_medium" || slime.mobs[0].weight != 3 ||
		slime.mobs[1].event != "minecraft:spawn_large" || slime.mobs[1].weight != 1 {
		t.Fatalf("slime %+v", slime)
	}
	if _, ok := named["minecraft:trial_chamber/melee/creeper/normal"]; ok {
		t.Fatal("unknown mob gave a config")
	}
}

// TestTrialSpawnerSaveLoad checks a spawner survives a save and load, and that a template's
// config names become their configs with the ominous one starting from the normal one.
func TestTrialSpawnerSaveLoad(t *testing.T) {
	h := trialHost(t)
	reward := h.game.trials.without.eject[0].name
	sp := h.loadTrialSpawner(map[string]any{
		"normal_config":  "minecraft:trial_chamber/melee/spider/normal",
		"ominous_config": map[string]any{"total_mobs": float32(9)},
	})
	if len(sp.normal.mobs) != 1 || sp.ominous.total != 9 || sp.ominous.simultaneous != 3 || len(sp.ominous.mobs) != 1 {
		t.Fatalf("loaded configs %+v / %+v", sp.normal, sp.ominous)
	}
	sp.registered = []int64{5, 7}
	sp.tracked = []int64{11}
	sp.totalSpawned, sp.nextSpawn, sp.cooldownEnd = 3, 1234, 5678
	sp.selectedLoot = reward
	sp.spawnData = &sp.normal.mobs[0]
	back := h.loadTrialSpawner(sp.SaveData(cube.Pos{1, 2, 3}))
	if len(back.registered) != 2 || back.registered[1] != 7 || len(back.tracked) != 1 || back.totalSpawned != 3 ||
		back.nextSpawn != 1234 || back.cooldownEnd != 5678 || back.selectedLoot != reward ||
		back.spawnData == nil || back.spawnData.typ != entityname.Spider || back.ominous.total != 9 || back.requiredRange != trialRequiredRange {
		t.Fatalf("reloaded %+v", back)
	}
	if _, ok := h.newTrialSpawner().SaveData(cube.Pos{})[trialKeySelectedLoot]; ok {
		t.Fatal("an empty selected loot table was saved")
	}
}

// TestTrialEjectSchedule checks the reward timing: picked 40 ticks after the finish, then
// one throw per registered player every 30 ticks, then the cooldown.
func TestTrialEjectSchedule(t *testing.T) {
	const finish = 1000
	cooldown := trialHost(t).game.trials.without.cooldown
	end := finish + int64(cooldown)
	players, picked := 3, int64(-1)
	var throws []int64
	closed := int64(-1)
	for now := int64(finish); now < finish+400 && closed < 0; now++ {
		switch {
		case picked < 0:
			if trialPickDue(now, end, cooldown) {
				picked = now
			}
		case trialEjectDue(now, end, cooldown):
			if players == 0 {
				closed = now
				break
			}
			throws = append(throws, now)
			players--
		}
	}
	if picked != finish+40 || len(throws) != 3 || throws[0] != finish+60 || throws[2] != finish+120 || closed != finish+150 {
		t.Fatalf("picked %d throws %v closed %d", picked, throws, closed)
	}
}

// TestTrialScanTick checks each spawner scans once every 20 ticks.
func TestTrialScanTick(t *testing.T) {
	for _, pos := range []cube.Pos{{0, 0, 0}, {-17, 40, 999}} {
		n := 0
		for now := int64(0); now < 200; now++ {
			if trialScanTick(pos, now) {
				n++
			}
		}
		if n != 10 {
			t.Fatalf("%v scanned %d times in 200 ticks", pos, n)
		}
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

// TestTrialLootTables checks every table the trial spawner configs name is loaded.
func TestTrialLootTables(t *testing.T) {
	tables, err := loot.NewEntityTables()
	if err != nil {
		t.Fatal(err)
	}
	for config, c := range trialHost(t).game.trials.named {
		names := []string{c.ominousDrops}
		for _, e := range c.eject {
			names = append(names, e.name)
		}
		for _, m := range c.mobs {
			if m.equipment != "" {
				names = append(names, m.equipment)
			}
		}
		for _, name := range names {
			if !tables.Has(name) {
				t.Errorf("%s: table %s missing", config, name)
			}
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
