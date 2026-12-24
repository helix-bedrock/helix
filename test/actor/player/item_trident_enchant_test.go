package player_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/enchantname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/game/weather"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// TestTridentEnchantments throws and swings tridents at golems: a throw does 8, Impaling
// adds 2.5 a level on a wet target only (floored with the other melee enchantments in a
// swing), Loyalty brings it back, Channeling calls lightning under thunder, and Riptide
// spins a wet player instead of throwing.
func TestTridentEnchantments(t *testing.T) {
	t.Parallel()
	w := playertest.OpenFloor(t)
	// The golem hits back, which must not end the throws.
	w.HostIn.Difficulty(player.DifficultyPeaceful)
	p := w.Player
	tri := player.ItemStack{Name: itemname.Trident, Count: 1}
	throw := func(item player.ItemStack, water bool) (lost float32, back bool) {
		if water {
			w.Run(func(r *world.Region) {
				for x := 3; x <= 5; x++ {
					for z := 8; z <= 10; z++ {
						w.Set(t, r, cube.Pos{x, -1, z}, blockname.Water, nil)
					}
				}
			})
		}
		var o *player.Mob
		w.Run(func(*world.Region) {
			o, _ = w.Host.SpawnMobEvent(w.Dim, entityname.IronGolem, p.Entity().Position().Add(mgl32.Vec3{0, 0, 4}), 0, "")
		})
		w.WaitTicks(t, 3)
		var before float32
		w.Run(func(*world.Region) {
			p.Inventory().SetItem(p.HeldSlot(), item)
			before = playertest.Mob(o).Brain.HealthValue()
			w.Draw(t, 40)
		})
		w.WaitTicks(t, 80)
		w.Run(func(*world.Region) {
			lost = before - playertest.Mob(o).Brain.HealthValue()
			back = p.Held().Name == itemname.Trident
		})
		w.Run(func(r *world.Region) {
			o.Remove()
			for x := 3; x <= 5; x++ {
				for z := 8; z <= 10; z++ {
					w.Set(t, r, cube.Pos{x, -1, z}, blockname.Air, nil)
				}
			}
		})
		return lost, back
	}
	for _, c := range []struct {
		name  string
		item  player.ItemStack
		water bool
		lost  float32
		back  bool
	}{
		{"plain", tri, false, 8, false},
		{"Impaling V dry", tri.WithEnchant(player.EnchantImpaling, 5), false, 8, false},
		{"Impaling V wet", tri.WithEnchant(player.EnchantImpaling, 5), true, 20.5, false},
		{"Loyalty III", tri.WithEnchant(w.EnchantID(t, enchantname.Loyalty), 3), false, 8, true},
	} {
		if lost, back := throw(c.item, c.water); lost != c.lost || back != c.back {
			t.Errorf("%s: golem lost %v, back in hand %v", c.name, lost, back)
		}
	}
	// Melee Impaling on a wet and a dry golem.
	dry := meleeHit(t, w, entityname.IronGolem, tri.WithEnchant(player.EnchantImpaling, 5))
	w.Run(func(r *world.Region) {
		for x := 4; x <= 7; x++ {
			for z := 3; z <= 7; z++ {
				w.Set(t, r, cube.Pos{x, -1, z}, blockname.Water, nil)
			}
		}
	})
	// It falls into the water first.
	wet := meleeHitWhen(t, w, entityname.IronGolem, tri.WithEnchant(player.EnchantImpaling, 5), (*player.Mob).Wet)
	plain := meleeHitWhen(t, w, entityname.IronGolem, tri, (*player.Mob).Wet)
	if dry.lost != 9 || wet.lost != 21 || plain.lost != 9 {
		t.Errorf("swing: Impaling V dry %v, wet %v; plain wet %v", dry.lost, wet.lost, plain.lost)
	}
	// Channeling under thunder.
	sky := weather.New(weather.Levels{}, false, 1, nil)
	sky.Set(10000, 10000, 1, 1)
	for range 200 {
		sky.Tick()
	}
	w.Host.SetWeather(sky, nil)
	*w.HostIn.Overworld = w.Dim
	// The bolt's burning adds to the throw's 8.
	if lost, _ := throw(tri.WithEnchant(player.EnchantChanneling, 1), false); lost <= 8 {
		t.Errorf("Channeling under thunder: golem lost %v", lost)
	}
	// Riptide: only when wet; starts the spin and keeps the trident.
	rip := tri.WithEnchant(player.EnchantRiptide, 3)
	w.Run(func(*world.Region) {
		p.Inventory().SetItem(p.HeldSlot(), rip)
		*w.In.InWater = false
		w.Host.SetWeather(nil, nil)
		w.Draw(t, 40)
		if w.In.Spinning() {
			t.Error("Riptide spun a dry player")
		}
		*w.In.InWater = true
		w.Draw(t, 40)
		if !w.In.Spinning() || p.Held().Name != itemname.Trident {
			t.Errorf("Riptide in water: spin %v, held %q", w.In.Spinning(), p.Held().Name)
		}
	})
}
