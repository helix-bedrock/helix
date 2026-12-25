package sim_test

import (
	"context"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/world/cube"
)

// vitalsLine is a player's health of its maximum, hunger, saturation and exhaustion.
func vitalsLine(p *player.Player) string {
	f := p.Food()
	return fmt.Sprint(p.Health(), "/", p.MaxHealth(), " ", f.Hunger, " ", f.Saturation, " ", math.Round(float64(f.Exhaustion)*1000)/1000)
}

// TestFoodAndEffectsByTick starts effects and exhaustion and looks at the player some ticks later. What is wanted was
// measured on BDS 1.26.70.
func TestFoodAndEffectsByTick(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	s := startSteps(ctx, t, t.TempDir())
	defer s.close(t)
	runLines(t, s.w, []string{"gamerule naturalregeneration false", "gamerule domobspawning false", "difficulty normal", "gamemode survival @a"})
	s.w.Dim.Scheduler().SetTickLength(crashPlayerTick)
	s.w.Dim.Scheduler().Unfreeze()
	effect := func(id, amplifier, ticks int32) func(p *player.Player) {
		return func(p *player.Player) { p.AddEffect(id, amplifier, ticks) }
	}
	const endless = -1
	for _, c := range []struct {
		name string
		// health and exhaustion are what it starts with, beside full hunger and 5 saturation.
		health, exhaustion float32
		start              func(p *player.Player)
		// want is what it is like that many ticks later.
		want map[int]string
	}{
		{"exhaustion of two steps", 20, 9, func(*player.Player) {}, map[int]string{1: "20/20 20 4 5", 2: "20/20 20 3 1", 5: "20/20 20 3 1"}},
		{"hunger I", 20, 0, effect(player.EffectHunger, 0, 200), map[int]string{1: "20/20 20 5 0.005", 20: "20/20 20 5 0.1"}},
		{"hunger X", 20, 0, effect(player.EffectHunger, 9, 200), map[int]string{1: "20/20 20 5 0.05", 20: "20/20 20 5 1"}},
		{"endless regeneration", 10, 0, effect(player.EffectRegeneration, 0, endless), map[int]string{1: "11/20 20 5 0", 9: "19/20 20 5 0"}},
		{"poison", 20, 0, effect(player.EffectPoison, 0, 120), map[int]string{20: "20/20 20 5 0", 21: "19/20 20 5 0", 46: "18/20 20 5 0"}},
		{"weaker health boost back", 20, 0, func(p *player.Player) {
			p.AddEffect(player.EffectHealthBoost, 0, 60)
			p.AddEffect(player.EffectHealthBoost, 4, 20)
			p.SetHealth(38)
		}, map[int]string{5: "38/40 20 5 0", 30: "20/24 20 5 0", 70: "20/20 20 5 0"}},
	} {
		last := 0
		for at := range c.want {
			last = max(last, at)
		}
		done := make(chan struct{})
		tick := 0
		var look func(p *player.Player)
		look = func(p *player.Player) {
			if tick == 0 {
				p.ClearEffects()
				p.SetHealth(c.health)
				p.SetFood(player.Food{Hunger: 20, Saturation: 5, Exhaustion: c.exhaustion})
				c.start(p)
			} else if want, ok := c.want[tick]; ok && vitalsLine(p) != want {
				t.Errorf("%s: %s after %d ticks, want %s", c.name, vitalsLine(p), tick, want)
			}
			if tick++; tick > last || !p.Run(look) {
				close(done)
			}
		}
		onPlayer(ctx, t, s.w, s.bot, look)
		select {
		case <-done:
		case <-ctx.Done():
			t.Fatal(c.name, ctx.Err())
		}
	}
}

// TestReplaceItemInVehicles puts items in the slots of carts and boats that have some.
func TestReplaceItemInVehicles(t *testing.T) {
	t.Parallel()
	w, err := sim.Start(t.Context(), sim.Config{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	}()
	for _, kind := range []string{"chest_minecart", "hopper_minecart", "chest_boat"} {
		runLines(t, w, []string{
			"summon " + kind + " 3.5 100 3.5",
			"replaceitem entity @e[type=" + kind + "] slot.inventory 0 diamond 3",
			"testfor @e[type=" + kind + ",hasitem={item=diamond,quantity=3}]",
		})
	}
}

// TestTotemLeavesAbsorption hits players who hold a totem and have absorption or none, to death. Measured on BDS 1.26.70:
// the health left is 1 and the absorption from before, and the totem's regeneration heals 1 at once.
func TestTotemLeavesAbsorption(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	s := startSteps(ctx, t, t.TempDir())
	defer s.close(t)
	runLines(t, s.w, []string{"gamerule naturalregeneration false", "gamemode survival @a"})
	for _, c := range []struct {
		// levels are Absorption's, 0 for none; health is what the player has before.
		levels         int32
		health, damage float32
		want           float32
	}{
		{0, 20, 100, 1}, {0, 10, 100, 1}, {2, 20, 100, 9}, {5, 20, 100, 17}, {5, 10, 100, 17}, {5, 20, 1000, 17},
	} {
		runLines(t, s.w, []string{"replaceitem entity @a slot.weapon.offhand 0 totem_of_undying"})
		onPlayer(ctx, t, s.w, s.bot, func(p *player.Player) {
			p.ClearEffects()
			p.SetHealth(c.health)
			if c.levels > 0 {
				p.AddEffect(player.EffectAbsorption, c.levels-1, 600)
			}
			p.TakeDamage(c.damage, player.DamageSource{Cause: player.DamageNone, IgnoreHurtTime: true})
			if p.Health() != c.want || p.Absorption() != 8 || len(p.Effects()) != 3 {
				t.Errorf("%+v: health %v, absorption %v, effects %v", c, p.Health(), p.Absorption(), p.Effects())
			}
		})
	}
}

// TestHealthOverRejoin has a player with more than 20 health, from Health Boost, leave and come back: it keeps it, as
// measured on BDS 1.26.70.
func TestHealthOverRejoin(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	s := startSteps(ctx, t, t.TempDir())
	defer s.close(t)
	runLines(t, s.w, []string{"gamerule naturalregeneration false", "gamemode survival @a"})
	onPlayer(ctx, t, s.w, s.bot, func(p *player.Player) {
		p.AddEffect(player.EffectHealthBoost, 4, 2000)
		p.SetHealth(38)
	})
	_ = s.bot.Close()
	eventually(t, "the player gone", func() bool { _, on := s.w.Host.FindName(stepsPlayer.DisplayName); return !on })
	var err error
	if s.bot, err = sim.JoinAs(ctx, s.w.Memory, stepsPlayer, stepsPlayer.Identity, 1, &s.lat); err != nil {
		t.Fatal(err)
	}
	onPlayer(ctx, t, s.w, s.bot, func(p *player.Player) {
		if p.Health() != 38 || p.MaxHealth() != 40 {
			t.Errorf("health %v of %v after coming back, want 38 of 40", p.Health(), p.MaxHealth())
		}
	})
}

// TestEggSetsTrialSpawner uses a spawn egg on trial spawners. Measured on BDS 1.26.70: it is used up, no mob appears,
// both configs have its mob alone, and the spawner waits for players with it.
func TestEggSetsTrialSpawner(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	s := startSteps(ctx, t, t.TempDir())
	defer s.close(t)
	at := cube.Pos{8, 100, 8}
	runLines(t, s.w, []string{
		"gamemode survival @a", "gamerule domobspawning false",
		fmt.Sprintf("setblock %d %d %d %s", at[0], at[1], at[2], blockname.TrialSpawner),
	})
	for _, c := range []struct{ mob, egg string }{{entityname.Husk, itemname.HuskSpawnEgg}, {entityname.Pig, itemname.PigSpawnEgg}} {
		mob := c.mob
		s.do(ctx, t, step{at: at, face: cube.FaceUp, hold: c.egg + " 2"})
		sprint(t, s.w.Dim.Scheduler(), 2)
		onPlayer(ctx, t, s.w, s.bot, func(p *player.Player) {
			if n := p.Held().Count; n != 1 {
				t.Errorf("%s: %d eggs left, want 1", mob, n)
			}
			r := p.Entity().Region()
			be, _ := r.BlockEntity(at)
			sp, ok := be.(*player.TrialSpawner)
			if !ok {
				t.Errorf("%s: a %T at the spawner", mob, be)
				return
			}
			saved := fmt.Sprint(sp.SaveData(at))
			if n := strings.Count(saved, "spawn_potentials:[map[data:map[entity:map[id:"+mob+"]] weight:1]]"); n != 2 {
				t.Errorf("%s: %d configs with it alone, want 2: %s", mob, n, saved)
			}
			if !strings.Contains(saved, "spawn_data:map[TypeId:"+mob+" Weight:1]") {
				t.Errorf("%s: not the next mob: %s", mob, saved)
			}
			b, _ := r.Block(at, 0)
			if st := p.Host().Registry().Blocks.States(b)[statename.TrialSpawnerState]; st != int32(1) {
				t.Errorf("%s: state %v, want 1", mob, st)
			}
			for _, e := range r.AppendEntities(nil) {
				if _, ok := e.Owner().(*player.Mob); ok {
					t.Errorf("%s: a mob appeared", mob)
				}
			}
		})
	}
	// Measured too: an ominous one takes no egg.
	runLines(t, s.w, []string{fmt.Sprintf("setblock %d %d %d %s [\"%s\"=true]", at[0], at[1], at[2], blockname.TrialSpawner, statename.Ominous)})
	s.do(ctx, t, step{at: at, face: cube.FaceUp, hold: itemname.HuskSpawnEgg + " 2"})
	sprint(t, s.w.Dim.Scheduler(), 2)
	onPlayer(ctx, t, s.w, s.bot, func(p *player.Player) {
		if n := p.Held().Count; n != 2 {
			t.Errorf("ominous: %d eggs left, want 2", n)
		}
		r := p.Entity().Region()
		if be, _ := r.BlockEntity(at); strings.Contains(fmt.Sprint(be.SaveData(at)), entityname.Husk) {
			t.Error("ominous: the egg set its mob")
		}
		for _, e := range r.AppendEntities(nil) {
			if _, ok := e.Owner().(*player.Mob); ok {
				t.Error("ominous: a mob appeared")
			}
		}
	})
}
