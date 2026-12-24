package player_test

import (
	"math"
	"slices"
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
)

// TestFoods has a player with 8 hunger and no saturation eat every food. What it gives, how long it takes and what is
// left over were measured on BDS 1.26.70.
func TestFoods(t *testing.T) {
	t.Parallel()
	w := playertest.Open(t, player.Start{})
	p := w.Player
	*w.In.Flush = func() {}
	for _, c := range []struct {
		name string
		// ticks is how long eating takes.
		ticks int
		// hunger and saturation are the player's afterwards.
		hunger, saturation float32
		// left is what the food leaves over, if anything.
		left string
	}{
		{itemname.Apple, 32, 12, 2.4, ""},
		{itemname.GoldenApple, 32, 12, 9.6, ""},
		{itemname.EnchantedGoldenApple, 32, 12, 9.6, ""},
		{itemname.RottenFlesh, 32, 12, 0.8, ""},
		{itemname.SpiderEye, 32, 10, 3.2, ""},
		{itemname.PoisonousPotato, 32, 10, 1.2, ""},
		{itemname.Pufferfish, 32, 9, 0.2, ""},
		{itemname.Chicken, 32, 10, 1.2, ""},
		{itemname.HoneyBottle, 40, 14, 1.2, itemname.GlassBottle},
		{itemname.MilkBucket, 32, 8, 0, itemname.Bucket},
		{itemname.ChorusFruit, 32, 12, 2.4, ""},
		{itemname.DriedKelp, 16, 9, 0.2, ""},
		{itemname.Cookie, 32, 10, 0.4, ""},
		{itemname.MelonSlice, 32, 10, 1.2, ""},
		{itemname.BeetrootSoup, 32, 14, 7.2, itemname.Bowl},
		{itemname.RabbitStew, 32, 18, 12, itemname.Bowl},
		{itemname.MushroomStew, 32, 14, 7.2, itemname.Bowl},
		{itemname.Bread, 32, 13, 6, ""},
		{itemname.Carrot, 32, 11, 3.6, ""},
		{itemname.GoldenCarrot, 32, 14, 14, ""},
		{itemname.Potato, 32, 9, 0.6, ""},
		{itemname.BakedPotato, 32, 13, 6, ""},
		{blockname.Beetroot, 32, 9, 1.2, ""},
		{itemname.Beef, 32, 11, 1.8, ""},
		{itemname.CookedBeef, 32, 16, 12.8, ""},
		{itemname.Porkchop, 32, 11, 1.8, ""},
		{itemname.CookedPorkchop, 32, 16, 12.8, ""},
		{itemname.Mutton, 32, 10, 1.2, ""},
		{itemname.CookedMutton, 32, 14, 9.6, ""},
		{itemname.Rabbit, 32, 11, 1.8, ""},
		{itemname.CookedRabbit, 32, 13, 6, ""},
		{itemname.CookedChicken, 32, 14, 7.2, ""},
		{itemname.Cod, 32, 10, 0.4, ""},
		{itemname.CookedCod, 32, 13, 6, ""},
		{itemname.Salmon, 32, 10, 0.4, ""},
		{itemname.CookedSalmon, 32, 14, 9.6, ""},
		{itemname.TropicalFish, 32, 9, 0.2, ""},
		{itemname.SweetBerries, 32, 10, 1.2, ""},
		{itemname.GlowBerries, 32, 10, 1.2, ""},
		{itemname.PumpkinPie, 32, 16, 4.8, ""},
	} {
		w.Run(func(*world.Region) {
			ticks := eat(t, w, c.name, 1, nil)
			if ticks != c.ticks {
				t.Errorf("%s: eaten after %d ticks, want %d", c.name, ticks, c.ticks)
			}
			f := p.Food()
			if math.Abs(float64(f.Hunger-c.hunger)) > 0.001 || math.Abs(float64(f.Saturation-c.saturation)) > 0.001 {
				t.Errorf("%s: hunger %v and saturation %v, want %v and %v", c.name, f.Hunger, f.Saturation, c.hunger, c.saturation)
			}
			if p.Held().Name != c.left {
				t.Errorf("%s: %q left over, want %q", c.name, p.Held().Name, c.left)
			}
		})
	}
}

// eat has the hungry player eat one of n of a food, with midway run after half the shortest food's time, and tells after
// how many ticks it stopped using it. Runs: the player's region.
func eat(t *testing.T, w *playertest.World, name string, n uint8, midway func()) (ticks int) {
	t.Helper()
	const half = 8
	p := w.Player
	p.Inventory().Clear()
	p.ClearEffects()
	p.SetFood(player.Food{Hunger: 8})
	p.Inventory().SetItem(p.HeldSlot(), player.ItemStack{Name: name, Count: n})
	w.UseHeld(t, false)
	for w.In.Using() {
		if ticks == half && midway != nil {
			midway()
		}
		ticks++
		w.In.TickUsing()
	}
	return ticks
}

// TestEatingInterrupted changes what the player holds while it eats an apple: only the same item in the same slot is
// eaten to the end, measured on BDS 1.26.70.
func TestEatingInterrupted(t *testing.T) {
	t.Parallel()
	w := playertest.Open(t, player.Start{})
	p := w.Player
	*w.In.Flush = func() {}
	hold := func(name string, n uint8) func() {
		return func() { p.Inventory().SetItem(p.HeldSlot(), player.ItemStack{Name: name, Count: n}) }
	}
	for _, c := range []struct {
		name   string
		midway func()
		// hunger is the player's afterwards, and left how many of what it then holds are there.
		hunger float32
		left   uint8
	}{
		{"left alone", nil, 12, 1},
		{"more of them", hold(itemname.Apple, 5), 12, 4},
		{"another food", hold(itemname.Bread, 5), 8, 5},
		{"nothing", hold("", 0), 8, 0},
		{"let go", func() { w.In.Transact(&protocol.ReleaseItemTransactionData{}) }, 8, 2},
		{"another slot", func() { p.SetHeldSlot(p.HeldSlot() + 1) }, 8, 0},
		{"creative", func() { *w.In.GameMode = player.GameModeCreative }, 12, 2},
	} {
		w.Run(func(*world.Region) {
			eat(t, w, itemname.Apple, 2, c.midway)
			if f := p.Food(); f.Hunger != c.hunger || p.Held().Count != c.left {
				t.Errorf("%s: hunger %v with %d left, want %v with %d", c.name, f.Hunger, p.Held().Count, c.hunger, c.left)
			}
		})
	}
}

// TestEatingWhenFull has a player who is not hungry try every food: these few are eaten all the same, measured on BDS
// 1.26.70.
func TestEatingWhenFull(t *testing.T) {
	t.Parallel()
	w := playertest.Open(t, player.Start{})
	p := w.Player
	*w.In.Flush = func() {}
	always := []string{itemname.Apple, itemname.GoldenApple, itemname.EnchantedGoldenApple, itemname.HoneyBottle, itemname.ChorusFruit, itemname.SuspiciousStew}
	w.Run(func(*world.Region) {
		full := p.Food()
		w.Host.Registry().Items.Each(func(it registry.ItemType) {
			name := it.Name
			st := player.ItemStack{Name: name, Count: 1}
			if _, food := w.HostIn.Systems().FoodOf(p, st); !food {
				return
			}
			p.SetFood(full)
			p.Inventory().SetItem(p.HeldSlot(), st)
			w.HostIn.Systems().UseItem(p, st)
			if got, want := w.In.Using(), slices.Contains(always, name); got != want {
				t.Errorf("%s: eaten when full is %v, want %v", name, got, want)
			}
			p.Inventory().Clear()
			w.In.TickUsing()
		})
	})
}
