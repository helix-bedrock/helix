package player

import (
	"math"
	"math/rand/v2"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix/world"
)

// TestToolAndArmourEnchantments checks the enchantments a hit or a tick does not show:
// Unbreaking III lets one use in 4 wear the tool, Efficiency V adds 5² + 1 to a tool's
// speed, Respiration counts from the helmet, Lure III takes 15 seconds off the wait, and
// Breach IV takes 60% off the armour's share (a diamond chestplate's 16% on 10 damage).
func TestToolAndArmourEnchantments(t *testing.T) {
	t.Parallel()
	p, d := meleeScene(t)
	p.rng = rand.New(rand.NewPCG(1, 2))
	pick := ItemStack{Name: "minecraft:iron_pickaxe", Count: 1}.WithEnchant(EnchantUnbreaking, 3)
	p.inventory.main[p.inventory.held] = pick
	runIn(t, d, func(*world.Region) {
		for range 400 {
			p.hurtHeld(1)
		}
	})
	if wear := p.inventory.Held().Damage(); wear < 70 || wear > 130 {
		t.Errorf("Unbreaking III: 400 uses wore %d, want about 100", wear)
	}
	if got := efficiencySpeed(&BreakInfo{Enchantable: true}, 5, 8); got != 34 {
		t.Errorf("Efficiency V on speed 8: %v, want 34", got)
	}
	p.inventory.armor[0] = ItemStack{Name: "minecraft:iron_helmet", Count: 1}.WithEnchant(enchantRespiration, 3)
	if got := (breather{p: p}).Respiration(); got != 3 {
		t.Errorf("Respiration III worn: %d", got)
	}
	p.inventory.armor[0] = ItemStack{}
	p.inventory.main[p.inventory.held] = ItemStack{Name: "minecraft:fishing_rod", Count: 1}.WithEnchant(enchantLure, 3)
	runIn(t, d, func(r *world.Region) {
		h := &FishingHook{s: p.s, owner: p}
		for range 50 {
			h.newLureTime(r, mgl32.Vec3{4, 50, 4})
			if h.untilLured < 20 || h.untilLured > 20*(hookLureBase-3*hookLurePerLevel+hookLureRand) {
				t.Fatalf("Lure III wait %d ticks", h.untilLured)
			}
		}
	})
	p.inventory.armor[armorChest] = ItemStack{Name: "minecraft:diamond_chestplate", Count: 1}
	mace := ItemStack{Name: "minecraft:mace", Count: 1}
	for _, c := range []struct {
		item ItemStack
		lost float32
	}{{mace, 8.4}, {mace.WithEnchant(EnchantBreach, 4), 10}} {
		p.inventory.main[p.inventory.held] = c.item
		var lost float32
		runIn(t, d, func(*world.Region) {
			p.SetHealth(20)
			p.hurt.ticks = 0
			before := p.Health()
			p.s.game.sys.Hurt(p, 10, DamageSource{Cause: DamageEntityAttack, Attacker: p})
			lost = before - p.Health()
		})
		if math.Abs(float64(lost-c.lost)) > 0.001 {
			t.Errorf("%v: lost %v, want %v", c.item.Enchants(), lost, c.lost)
		}
	}
}
