package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix/game/weather"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// TestTridentEnchantments throws and swings tridents at golems: a throw does 8, Impaling
// adds 2.5 a level on a wet target only (floored with the other melee enchantments in a
// swing), Loyalty brings it back, Channeling calls lightning under thunder, and Riptide
// spins a wet player instead of throwing.
func TestTridentEnchantments(t *testing.T) {
	t.Parallel()
	p, d := meleeScene(t)
	tri := ItemStack{Name: "minecraft:trident", Count: 1}
	throw := func(item ItemStack, water bool) (lost float32, back bool) {
		if water {
			onRegion(d, func(r *world.Region) {
				for x := 3; x <= 5; x++ {
					for z := 8; z <= 10; z++ {
						setNamed(t, p, r, cube.Pos{x, -1, z}, "minecraft:water", nil)
					}
				}
			})
		}
		var o *Mob
		onRegion(d, func(*world.Region) {
			o, _ = p.s.SpawnMobEvent(d, "minecraft:iron_golem", p.entity.Position().Add(mgl32.Vec3{0, 0, 4}), 0, "")
		})
		n := 0
		waitRegion(t, d, func(*world.Region) bool { n++; return n > 3 })
		var before float32
		runIn(t, d, func(*world.Region) {
			p.inventory.main[p.inventory.held] = item
			before = o.m.HealthValue()
			p.releaseTrident(item, 40)
		})
		n = 0
		waitRegion(t, d, func(*world.Region) bool {
			n++
			lost = before - o.m.HealthValue()
			back = p.inventory.main[p.inventory.held].Name == "minecraft:trident"
			return n > 80
		})
		onRegion(d, func(r *world.Region) {
			o.remove(o.entity)
			for x := 3; x <= 5; x++ {
				for z := 8; z <= 10; z++ {
					setNamed(t, p, r, cube.Pos{x, -1, z}, "minecraft:air", nil)
				}
			}
		})
		return lost, back
	}
	for _, c := range []struct {
		name  string
		item  ItemStack
		water bool
		lost  float32
		back  bool
	}{
		{"plain", tri, false, 8, false},
		{"Impaling V dry", tri.WithEnchant(EnchantImpaling, 5), false, 8, false},
		{"Impaling V wet", tri.WithEnchant(EnchantImpaling, 5), true, 20.5, false},
		{"Loyalty III", tri.WithEnchant(enchantLoyalty, 3), false, 8, true},
	} {
		if lost, back := throw(c.item, c.water); lost != c.lost || back != c.back {
			t.Errorf("%s: golem lost %v, back in hand %v", c.name, lost, back)
		}
	}
	// Melee Impaling on a wet and a dry golem.
	dry := meleeHit(t, p, d, "minecraft:iron_golem", tri.WithEnchant(EnchantImpaling, 5))
	onRegion(d, func(r *world.Region) {
		for x := 4; x <= 7; x++ {
			for z := 3; z <= 7; z++ {
				setNamed(t, p, r, cube.Pos{x, -1, z}, "minecraft:water", nil)
			}
		}
	})
	wet := meleeHit(t, p, d, "minecraft:iron_golem", tri.WithEnchant(EnchantImpaling, 5))
	plain := meleeHit(t, p, d, "minecraft:iron_golem", tri)
	if dry.lost != 9 || wet.lost != 21 || plain.lost != 9 {
		t.Errorf("swing: Impaling V dry %v, wet %v; plain wet %v", dry.lost, wet.lost, plain.lost)
	}
	// Channeling under thunder.
	w := weather.New(weather.Levels{}, false, 1, nil)
	w.Set(10000, 10000, 1, 1)
	for range 200 {
		w.Tick()
	}
	p.s.weather.Store(w)
	p.s.overworld = d
	// The bolt's burning adds to the throw's 8.
	if lost, _ := throw(tri.WithEnchant(EnchantChanneling, 1), false); lost <= 8 {
		t.Errorf("Channeling under thunder: golem lost %v", lost)
	}
	// Riptide: only when wet; starts the spin and keeps the trident.
	rip := tri.WithEnchant(EnchantRiptide, 3)
	p.inventory.main[p.inventory.held] = rip
	runIn(t, d, func(*world.Region) {
		p.move.inWater = false
		p.s.weather.Store(nil)
		p.releaseTrident(rip, 40)
		if p.spin.active {
			t.Error("Riptide spun a dry player")
		}
		p.move.inWater = true
		p.releaseTrident(rip, 40)
		if !p.spin.active || p.inventory.Held().Name != "minecraft:trident" {
			t.Errorf("Riptide in water: spin %v, held %q", p.spin.active, p.inventory.Held().Name)
		}
	})
}
