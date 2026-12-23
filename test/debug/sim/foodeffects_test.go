package sim_test

import (
	"context"
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/debug/sim"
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
