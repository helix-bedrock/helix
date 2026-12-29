// Package spawner_test checks what trial spawners spawn, when, and what they give back.
package spawner_test

import (
	"math/rand/v2"
	"testing"

	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/block/spawner"
	"github.com/helix-bedrock/helix/game/loot"
	"github.com/helix-bedrock/world/cube"
)

// rnd is what the tests roll with.
var rnd = rand.New(rand.NewPCG(1, 2)) //nolint:gosec // a test

// configs is what trial spawners do, from helix-data.
func configs(t testing.TB) spawner.Configs {
	t.Helper()
	c, err := spawner.LoadConfigs()
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// TestTrialLimits checks the run's mob counts per registered player.
func TestTrialLimits(t *testing.T) {
	c := configs(t).Without
	for _, tc := range []struct {
		players             int
		total, simultaneous int32
	}{{0, 6, 2}, {1, 6, 2}, {2, 8, 3}, {4, 12, 5}} {
		if total, sim := c.Limits(tc.players); total != tc.total || sim != tc.simultaneous {
			t.Fatalf("%d players: %d/%d, want %d/%d", tc.players, total, sim, tc.total, tc.simultaneous)
		}
	}
	named := configs(t).Named
	melee, ok := named["minecraft:trial_chamber/melee/zombie/normal"]
	if !ok {
		t.Fatal("melee zombie config missing")
	}
	// 3 + 0.5 per extra player, truncated.
	if _, sim := melee.Limits(2); sim != 3 {
		t.Fatalf("melee 2 players simultaneous %d, want 3", sim)
	}
	if _, sim := melee.Limits(3); sim != 4 {
		t.Fatalf("melee 3 players simultaneous %d, want 4", sim)
	}
}

// TestTrialScanTick checks each spawner scans once every 20 ticks.
func TestTrialScanTick(t *testing.T) {
	for _, pos := range []cube.Pos{{0, 0, 0}, {-17, 40, 999}} {
		n := 0
		for now := int64(0); now < 200; now++ {
			if spawner.ScanTick(pos, now) {
				n++
			}
		}
		if n != 10 {
			t.Fatalf("%v scanned %d times in 200 ticks", pos, n)
		}
	}
}

// TestTrialEjectSchedule checks the reward timing: picked 40 ticks after the finish, then
// one throw per registered player every 30 ticks, then the cooldown.
func TestTrialEjectSchedule(t *testing.T) {
	const finish = 1000
	cooldown := configs(t).Without.Cooldown
	end := finish + int64(cooldown)
	players, picked := 3, int64(-1)
	var throws []int64
	closed := int64(-1)
	for now := int64(finish); now < finish+400 && closed < 0; now++ {
		switch {
		case picked < 0:
			if spawner.PickDue(now, end, cooldown) {
				picked = now
			}
		case spawner.EjectDue(now, end, cooldown):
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

// TestTrialLootTables checks every table the trial spawner configs name is loaded.
func TestTrialLootTables(t *testing.T) {
	tables, err := loot.NewEntityTables()
	if err != nil {
		t.Fatal(err)
	}
	for config, c := range configs(t).Named {
		names := []string{c.OminousDrops}
		for _, e := range c.Eject {
			names = append(names, e.Name)
		}
		for _, m := range c.Mobs {
			if m.Gear != nil {
				names = append(names, m.Gear.Table)
			}
		}
		for _, name := range names {
			if !tables.Has(name) {
				t.Errorf("%s: table %s missing", config, name)
			}
		}
	}
}

// TestTrialWeights checks what is picked from weights a map maker may write.
func TestTrialWeights(t *testing.T) {
	for _, c := range []struct {
		weights []int32
		want    int
	}{{nil, -1}, {[]int32{0, 0, 0}, -1}, {[]int32{-1, -2, 1}, 0}, {[]int32{0, -1, 3}, 2}, {[]int32{0, 4}, 1}} {
		for range 20 {
			if got := spawner.PickWeight(rnd, len(c.weights), func(i int) int32 { return c.weights[i] }); got != c.want {
				t.Fatalf("weights %v give %d, want %d", c.weights, got, c.want)
			}
		}
	}
}

// TestTrialNamedConfigs checks the trial chamber configs built from their names.
func TestTrialNamedConfigs(t *testing.T) {
	named := configs(t).Named
	slow, ok := named["minecraft:trial_chamber/slow_ranged/poison_skeleton/normal"]
	if !ok || slow.TicksBetween != 160 || slow.Simultaneous != 4 || slow.SimultaneousPerPlayer != 2 || slow.Mobs[0].Type != entityname.Bogged {
		t.Fatalf("slow ranged %+v", slow)
	}
	breeze, ok := named["minecraft:trial_chamber/breeze/ominous"]
	if !ok || breeze.Total != 4 || breeze.Simultaneous != 2 || len(breeze.Eject) != 2 || breeze.Eject[0].Weight != 3 {
		t.Fatalf("ominous breeze %+v", breeze)
	}
	zombie, ok := named["minecraft:trial_chamber/small_melee/baby_zombie/ominous"]
	if !ok || !zombie.Mobs[0].Baby || zombie.Mobs[0].Gear.Table != "loot_tables/equipment/trial_chamber_melee.json" || zombie.Simultaneous != 2 || zombie.Total != 6 {
		t.Fatalf("ominous baby zombie %+v", zombie)
	}
	slime, ok := named["minecraft:trial_chamber/small_melee/slime/normal"]
	if !ok || len(slime.Mobs) != 2 || slime.Mobs[0].Size == nil || *slime.Mobs[0].Size != 2 || slime.Mobs[0].Weight != 3 ||
		slime.Mobs[1].Size != nil || slime.Mobs[1].Weight != 1 {
		t.Fatalf("slime %+v", slime)
	}
	if _, ok := named["minecraft:trial_chamber/melee/creeper/normal"]; ok {
		t.Fatal("unknown mob gave a config")
	}
}
