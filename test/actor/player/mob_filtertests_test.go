package player_test

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/entity/jsonkey"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix-data/enchantname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/cube"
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
		attacker.HurtBy(nil, playertest.Mob(trader).Brain.ID(), int(player.DamageEntityAttack), 1)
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

// TestMapOfferFilters asks a cow what a cartographer's map offers ask the villager: whether it is in the
// overworld, and its mark variant, which is 0 for a mob without one.
func TestMapOfferFilters(t *testing.T) {
	t.Parallel()
	w := playertest.OpenFloor(t)
	cow := w.Settled(t, entityname.Cow)
	w.Run(func(*world.Region) {
		for test, want := range map[string]bool{
			`{"test": "in_overworld", "value": true, "operator": "="}`:  true,
			`{"test": "in_overworld", "value": false, "operator": "="}`: false,
			`{"test": "is_mark_variant", "value": 0, "operator": "="}`:  true,
			`{"test": "is_mark_variant", "value": 1, "operator": "="}`:  false,
		} {
			f, err := definition.NewParser().ParseFilter([]byte(test))
			if err != nil {
				t.Fatal(err)
			}
			if got := playertest.Mob(cow).Brain.Test(f); got != want {
				t.Errorf("%s: %v, want %v", test, got, want)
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
				by.HurtBy(nil, playertest.Mob(villager).Brain.ID(), int(player.DamageEntityAttack), c.damage)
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

// TestFilterAnswers asks mobs the filter tests that read their state, before and after it changes.
func TestFilterAnswers(t *testing.T) {
	t.Parallel()
	w := playertest.OpenFloor(t)
	silk := w.EnchantID(t, enchantname.SilkTouch)
	frost := w.EnchantID(t, enchantname.FrostWalker)
	hold := func(name string) {
		w.Player.Inventory().SetItem(w.Player.HeldSlot(), player.ItemStack{Name: name, Count: 1})
	}
	offers := func(uses int32) []mob.TradeWant { return []mob.TradeWant{{Uses: uses, MaxUses: 2}} }
	far := func(m *player.Mob) behavior.Pos {
		p := playertest.Mob(m).Brain.Pos()
		return behavior.Pos{X: int32(p.X) + 40, Y: int32(p.Y), Z: int32(p.Z)}
	}
	for _, c := range []struct {
		name, typ, test string
		// before and after change what is asked about; nil changes nothing.
		before, after func(m *player.Mob)
	}{
		{
			"sold out", entityname.WanderingTrader, `{"test": "has_trade_supply", "value": false}`,
			func(m *player.Mob) { playertest.Mob(m).Brain.SetTradeWants(offers(1)) },
			func(m *player.Mob) { playertest.Mob(m).Brain.SetTradeWants(offers(2)) },
		},
		{
			"same block", entityname.SulfurCube, `{"test": "has_same_equipment_in_slot_as", "subject": "other", "domain": "main_hand"}`,
			func(m *player.Mob) {
				hold(blockname.Dirt)
				playertest.Mob(m).SetItem(mob.EquipMainhand, player.ItemStack{Name: blockname.Stone, Count: 1})
			},
			func(*player.Mob) { hold(blockname.Stone) },
		},
		{
			"empty hand", entityname.CopperGolem, `{"test": "all_slots_empty", "subject": "other", "value": "main_hand"}`,
			func(*player.Mob) {
				hold(blockname.Stone)
				w.Player.Inventory().SetItem(w.Player.HeldSlot()+1, player.ItemStack{Name: blockname.Stone, Count: 1})
			},
			func(*player.Mob) { w.Player.Inventory().SetItem(w.Player.HeldSlot(), player.ItemStack{}) },
		},
		{
			"empty offhand", entityname.Allay, `{"test": "all_slots_empty", "subject": "other", "operator": "not", "value": "hand"}`,
			func(*player.Mob) { w.Player.Inventory().SetItem(w.Player.HeldSlot(), player.ItemStack{}) },
			func(*player.Mob) { w.Player.Offhand().SetItem(0, player.ItemStack{Name: itemname.Shield, Count: 1}) },
		},
		{
			"silk touch", entityname.Bee, `{"test": "has_silk_touch", "subject": "other"}`,
			func(*player.Mob) { hold(itemname.IronAxe) },
			func(*player.Mob) {
				w.Player.Inventory().SetItem(w.Player.HeldSlot(), player.ItemStack{Name: itemname.IronAxe, Count: 1}.WithEnchant(silk, 1))
			},
		},
		{
			"frost walker", entityname.SulfurCube, `{"test": "actor_has_item_with_enchantment_in_slot", "subject": "other", "domain": 7, "value": "frost_walker"}`,
			func(*player.Mob) {
				w.Player.Armour().SetItem(3, player.ItemStack{Name: itemname.IronBoots, Count: 1}.WithEnchant(frost, 1))
			},
			func(*player.Mob) {
				w.Player.Armour().SetItem(2, player.ItemStack{Name: itemname.IronLeggings, Count: 1}.WithEnchant(frost, 1))
			},
		},
		{
			"far from home", entityname.Bee, `{"test": "home_distance", "operator": ">", "value": 34}`,
			func(m *player.Mob) { playertest.Mob(m).Brain.SetHomeAt(behavior.Pos{Y: playertest.FloorY}, 0) },
			func(m *player.Mob) { playertest.Mob(m).Brain.SetHomeAt(far(m), 0) },
		},
		{
			"beside its owner", entityname.Wolf, `{"test": "owner_distance", "operator": "<", "value": 12}`,
			nil, func(m *player.Mob) { playertest.Mob(m).Brain.SetOwner(behavior.ID(w.Player.Entity().UniqueID())) },
		},
		{
			"invisible", entityname.WanderingTrader, `{"test": "is_visible", "value": false}`,
			nil, func(m *player.Mob) { playertest.Mob(m).Brain.SetFlag(protocol.EntityDataFlagInvisible, true) },
		},
		{
			"on magma", entityname.Witch, `{"test": "on_hot_block"}`,
			nil, func(m *player.Mob) { playertest.Mob(m).Brain.SetOnHotBlock(true) },
		},
		{
			"beside redstone", entityname.SulfurCube, `{"test": "redstone_strength_at_position", "operator": ">", "value": 0}`,
			nil, func(*player.Mob) {
				w.Host.SetCircuitHooks(player.CircuitHooks{PowerAt: func(*world.Region, cube.Pos) int32 { return 1 }})
			},
		},
		{
			"raid captain", entityname.Pillager, `{"test": "is_raider"}`,
			nil, func(m *player.Mob) {
				playertest.Mob(m).Brain.AddGroup("minecraft:raid_configuration")
				playertest.Mob(m).Brain.TickPhysics(m.Entity().Region())
			},
		},
	} {
		f, err := definition.NewParser().ParseFilter([]byte(c.test))
		if err != nil {
			t.Fatal(err)
		}
		m := w.Settled(t, c.typ)
		w.Run(func(r *world.Region) {
			asks := playertest.Mob(m).Tester(w.Player.Entity())
			if c.before != nil {
				c.before(m)
			}
			if f.Eval(asks) {
				t.Errorf("%s: passes too early", c.name)
			}
			if c.after(m); !f.Eval(asks) {
				t.Errorf("%s: fails once it is so", c.name)
			}
		})
	}
}

// TestGameDataFilterTests asks a mob every filter test the game's entities use: each has an answer.
func TestGameDataFilterTests(t *testing.T) {
	t.Parallel()
	defs, err := data.Entities()
	if err != nil {
		t.Fatal(err)
	}
	tests := map[string]definition.Test{}
	var walk func(v any)
	walk = func(v any) {
		switch v := v.(type) {
		case map[string]any:
			if name, ok := v[jsonkey.Test].(string); ok {
				subject := definition.SubjectSelf
				if v[jsonkey.Subject] == "block" {
					subject = definition.SubjectBlock
				}
				tests[name] = definition.Test{Name: name, Subject: subject}
			}
			for _, member := range v {
				walk(member)
			}
		case []any:
			for _, member := range v {
				walk(member)
			}
		}
	}
	for typ, raw := range defs {
		var v any
		if err := json.Unmarshal(raw, &v); err != nil {
			t.Fatalf("%s: %v", typ, err)
		}
		walk(v)
	}
	if len(tests) < 50 {
		t.Fatalf("only %d filter tests found", len(tests))
	}
	w := playertest.OpenFloor(t)
	var log bytes.Buffer
	w.HostIn.MobLog(slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug})))
	m := w.Settled(t, entityname.SulfurCube)
	w.Run(func(*world.Region) {
		asks := playertest.Mob(m).Tester(nil)
		for _, test := range tests {
			asks.Test(&test)
		}
		if strings.Contains(log.String(), mob.UnknownTest) {
			t.Errorf("tests without an answer:\n%s", log.String())
		}
	})
}
