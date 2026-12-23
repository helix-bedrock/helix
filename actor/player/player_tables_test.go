package player

import (
	"reflect"
	"testing"

	"github.com/helix-bedrock/helix/game/loot"
	"github.com/helix-bedrock/helix/server/plugin"
)

// pluginGame is vanilla's gameplay with the changes plugins "a" and "b" make, as a running
// server has it.
func pluginGame(t *testing.T, a, b func(s *Setup)) (*gameplay, *plugin.Owners) {
	t.Helper()
	s, err := NewSetup(nil)
	if err != nil {
		t.Fatal(err)
	}
	a(s.As("a"))
	b(s.As("b"))
	g, err := s.freezeGameplay()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range g.changes() {
		c.Run()
	}
	s.h.owners.OnChange(g.refreshPlugins)
	return g, s.h.owners
}

// TestTablesGoBack checks effects, potions, block behaviours, drops, paintings, banners and
// breathing are as before once the plugins that changed them are off.
func TestTablesGoBack(t *testing.T) {
	const added = 500
	vanilla, _ := pluginGame(t, func(*Setup) {}, func(*Setup) {})
	behaviour := &respawnAnchorBlock{}
	g, owners := pluginGame(t, func(s *Setup) {
		s.EditEffect(EffectSpeed, func(e *Effect) {
			e.Modifiers[0].Amount = 9
			e.Tick = func(*Player, int32, int32) {}
		})
		_ = s.RegisterEffect(Effect{ID: added, Name: "custom"})
		s.EditPotion(1, func(p *Potion) { p.Name = "changed" })
		_ = s.SetBlockBehaviour(nameTNT, behaviour)
		_ = s.SetBlockDrops("minecraft:stone", func(*loot.Context) loot.Result { return loot.Result{XP: 1} })
		_ = s.SetMotives(append(vanillaMotivesCopy(), Motive{Name: "a"}))
		_ = s.EditBanners(func(b *BannerTable) { b.Patterns = append(b.Patterns, BannerPattern{ID: "a"}) })
		c := s.h.game.breathable.Get()
		c.TotalSupply = 99
		_ = s.SetBreathable(c)
	}, func(s *Setup) {
		s.EditEffect(EffectSpeed, func(e *Effect) { e.Color = 7 })
		_ = s.EditBanners(func(b *BannerTable) { b.Patterns = append(b.Patterns, BannerPattern{ID: "b"}) })
		_ = s.SetMotives(append(s.h.game.motives.Get().List, Motive{Name: "b"}))
	})
	speed := func() *Effect { return g.effects.Get()[EffectSpeed] }
	if e := speed(); e.Modifiers[0].Amount != 9 || e.Tick == nil || e.Color != 7 || g.effects.Get()[added] == nil ||
		g.blocks.Get()[nameTNT] != BlockBehaviour(behaviour) || g.dropRules.Get()["minecraft:stone"] == nil ||
		g.breathable.Get().TotalSupply != 99 || g.potions.Get()[1].Name != "changed" {
		t.Fatalf("changes not made: %+v", e)
	}
	owners.SetEnabled("a", false)
	if e := speed(); e.Modifiers[0].Amount == 9 || e.Tick != nil || e.Color != 7 {
		t.Errorf("a off: speed is %+v", e)
	}
	if _, ok := g.banners.Load().Pattern("a"); ok {
		t.Error("a off: its banner pattern stayed")
	}
	if _, ok := g.banners.Load().Pattern("b"); !ok {
		t.Error("a off: b's banner pattern went too")
	}
	if l := g.motives.Get().List; len(l) != len(vanillaMotives)+1 || l[len(l)-1].Name != "b" {
		t.Errorf("a off: paintings %v", l)
	}
	owners.SetEnabled("b", false)
	if len(g.effects.Get()) != len(vanilla.effects.Get()) || len(g.potions.Get()) != len(vanilla.potions.Get()) {
		t.Error("an effect or potion stayed")
	}
	if d := plugin.Diff(nil, vanilla.effects.Get()[EffectSpeed], speed()); len(d) != 0 {
		// Vanilla's own functions are new for each Setup; only fields that are not count.
		e := speed()
		if e.Color == 7 || e.Tick != nil || e.Modifiers[0] != vanilla.effects.Get()[EffectSpeed].Modifiers[0] {
			t.Errorf("speed is %+v", e)
		}
	}
	if g.potions.Get()[1].Name != vanilla.potions.Get()[1].Name || !reflect.DeepEqual(g.motives.Get(), vanilla.motives.Get()) ||
		!reflect.DeepEqual(g.banners.Load(), vanilla.banners.Load()) || !reflect.DeepEqual(g.breathable.Get(), vanilla.breathable.Get()) ||
		len(g.dropRules.Get()) != 0 || g.blocks.Get()[nameTNT] != BlockBehaviour(tntBlock{}) {
		t.Error("something stayed changed")
	}
}

func vanillaMotivesCopy() []Motive { return append([]Motive(nil), vanillaMotives[:]...) }

// TestOverCoversEveryFunction checks every function of an enchantment and an effect a plugin
// replaced is the one below it while the plugin is off.
func TestOverCoversEveryFunction(t *testing.T) {
	owners := plugin.NewOwners(nil)
	by := owners.Get("p")
	var e, eb Enchantment
	var f, fb Effect
	check := func(v, below reflect.Value, over func()) {
		ran, want := "", ""
		fill := func(v reflect.Value, name string) {
			for i := range v.NumField() {
				fn := v.Field(i)
				if fn.Kind() != reflect.Func {
					continue
				}
				fn.Set(reflect.MakeFunc(fn.Type(), func([]reflect.Value) []reflect.Value {
					ran = name
					out := make([]reflect.Value, fn.Type().NumOut())
					for o := range out {
						out[o] = reflect.Zero(fn.Type().Out(o))
					}
					return out
				}))
			}
		}
		fill(v, "mine")
		fill(below, "below")
		over()
		for _, on := range []bool{true, false} {
			owners.SetEnabled("p", on)
			want = "below"
			if on {
				want = "mine"
			}
			for i := range v.NumField() {
				fn := v.Field(i)
				if fn.Kind() != reflect.Func {
					continue
				}
				in := make([]reflect.Value, fn.Type().NumIn())
				for a := range in {
					in[a] = reflect.Zero(fn.Type().In(a))
				}
				fn.Call(in)
				if ran != want {
					t.Errorf("%s.%s ran %s, want %s", v.Type(), v.Type().Field(i).Name, ran, want)
				}
			}
		}
		owners.SetEnabled("p", true)
	}
	check(reflect.ValueOf(&e).Elem(), reflect.ValueOf(&eb).Elem(), func() { enchantOver(by, &e, &eb) })
	check(reflect.ValueOf(&f).Elem(), reflect.ValueOf(&fb).Elem(), func() { effectOver(by, &f, &fb) })
}
