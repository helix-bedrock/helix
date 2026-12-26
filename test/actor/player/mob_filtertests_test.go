package player_test

import (
	"testing"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
)

// TestLedLlamasDefendTrader hurts a wandering trader: the llama on its lead goes for the attacker,
// a loose one beside it does not.
func TestLedLlamasDefendTrader(t *testing.T) {
	t.Parallel()
	w := playertest.OpenFloor(t)
	trader, attacker := w.Settled(t, entityname.WanderingTrader), w.Settled(t, entityname.Cow)
	led, loose := w.Settled(t, entityname.TraderLlama), w.Settled(t, entityname.TraderLlama)
	w.Run(func(*world.Region) {
		playertest.Mob(led).Brain.SetLeashHolder(playertest.Mob(trader).Brain.ID())
		attacker.HurtBy(nil, playertest.Mob(trader).Brain.ID(), int(player.DamageEntityAttack), 1, true)
	})
	foe := playertest.Mob(attacker).Brain.ID()
	ledHelps := false
	for range 40 {
		w.WaitTicks(t, 1)
		w.Run(func(*world.Region) {
			ledHelps = ledHelps || playertest.Mob(led).Brain.Target() == foe
			if playertest.Mob(loose).Brain.Target() != behavior.NoID {
				t.Error("the loose llama takes part")
			}
		})
	}
	if !ledHelps {
		t.Error("the led llama lets its trader be hurt")
	}
}

// TestMobStateFilters asks a llama whether it has a name, is in a caravan and avoids mobs, before
// and after it does.
func TestMobStateFilters(t *testing.T) {
	t.Parallel()
	w := playertest.OpenFloor(t)
	llama, head := w.Settled(t, entityname.Llama), w.Settled(t, entityname.Llama)
	w.Run(func(*world.Region) {
		m := playertest.Mob(llama).Brain
		for _, c := range []struct {
			test string
			set  func()
		}{
			{"has_nametag", func() { m.SetNameTag("Bob") }},
			{"in_caravan", func() { m.JoinCaravan(playertest.Mob(head).Brain.ID()) }},
			{"is_avoiding_mobs", func() { m.SetFlag(behavior.FlagAvoidingMobs, true) }},
		} {
			f, err := definition.NewParser().ParseFilter([]byte(`{"test": "` + c.test + `", "value": true}`))
			if err != nil {
				t.Fatal(err)
			}
			if m.Test(f) {
				t.Errorf("%s passes too early", c.test)
			}
			if c.set(); !m.Test(f) {
				t.Errorf("%s fails once it is so", c.test)
			}
		}
	})
}

// TestKilledVillagerRises has a zombie kill a villager on hard: it rises as a zombie villager. One a
// cow kills, or a zombie only hurts, does not.
func TestKilledVillagerRises(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, by string
		damage   float32
		rises    int
	}{
		{"killed by a zombie", entityname.Zombie, 100, 1},
		{"killed by a cow", entityname.Cow, 100, 0},
		{"hurt by a zombie", entityname.Zombie, 1, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			w := playertest.OpenFloor(t)
			w.HostIn.Difficulty(player.DifficultyHard)
			villager, by := w.Settled(t, entityname.VillagerV2), w.Settled(t, c.by)
			w.Run(func(*world.Region) {
				by.HurtBy(nil, playertest.Mob(villager).Brain.ID(), int(player.DamageEntityAttack), c.damage, true)
			})
			w.WaitTicks(t, 5)
			w.Run(func(r *world.Region) {
				risen := 0
				for _, e := range r.AppendEntities(nil) {
					if m, ok := e.Owner().(*player.Mob); ok && m.Type() == entityname.ZombieVillagerV2 {
						risen++
					}
				}
				if risen != c.rises {
					t.Errorf("%d zombie villagers, want %d", risen, c.rises)
				}
			})
		})
	}
}
