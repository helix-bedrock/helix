package player_test

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/enchantname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
)

// TestToolAndArmourEnchantments checks the enchantments a hit or a tick does not show:
// Unbreaking III lets one use in 4 wear the tool, Efficiency V adds 5² + 1 to a tool's
// speed, Respiration counts from the helmet, Lure III takes 15 seconds off the wait, and
// Breach IV takes 60% off the armour's share (a diamond chestplate's 16% on 10 damage).
func TestToolAndArmourEnchantments(t *testing.T) {
	t.Parallel()
	w := playertest.OpenFloor(t)
	p := w.Player
	pick := player.ItemStack{Name: itemname.IronPickaxe, Count: 1}.WithEnchant(player.EnchantUnbreaking, 3)
	// 4000 uses on 40 picks: the wear is 27 off 1000 as a rule, so the bounds are out of chance's reach.
	const picks, uses = 40, 100
	var wear int32
	w.Run(func(*world.Region) {
		for range picks {
			p.Inventory().SetItem(p.HeldSlot(), pick)
			for range uses {
				w.In.WearHeld(1)
			}
			wear += p.Held().Damage()
		}
	})
	if wear < 800 || wear > 1200 {
		t.Errorf("Unbreaking III: %d uses wore %d, want about 1000", picks*uses, wear)
	}
	if e, ok := w.Host.Enchantment(player.EnchantEfficiency); !ok || e.ToolSpeed(&player.BreakInfo{Enchantable: true}, 5, 8) != 34 {
		t.Error("Efficiency V on speed 8 is not 34")
	}
	const helmet, chest = 0, mob.EquipChest - mob.EquipHead
	w.Run(func(*world.Region) {
		p.Armour().SetItem(helmet, player.ItemStack{Name: itemname.IronHelmet, Count: 1}.WithEnchant(w.EnchantID(t, enchantname.Respiration), 3))
		if got := w.In.Respiration(); got != 3 {
			t.Errorf("Respiration III worn: %d", got)
		}
		p.Armour().SetItem(helmet, player.ItemStack{})
	})
	w.Run(func(r *world.Region) {
		p.Inventory().SetItem(p.HeldSlot(), player.ItemStack{Name: itemname.FishingRod, Count: 1}.WithEnchant(w.EnchantID(t, enchantname.Lure), 3))
		// 5 to 29 seconds, 5 less a level and at least one.
		for range 50 {
			if wait := w.In.LureTime(r, mgl32.Vec3{4, 50, 4}); wait < 20 || wait > 20*(29-3*5) {
				t.Fatalf("Lure III wait %d ticks", wait)
			}
		}
	})
	p.SetTuning(player.TuneHurtTicks, 0) // each hurt counts by itself
	w.Run(func(*world.Region) {
		p.Armour().SetItem(chest, player.ItemStack{Name: itemname.DiamondChestplate, Count: 1})
	})
	mace := player.ItemStack{Name: itemname.Mace, Count: 1}
	for _, c := range []struct {
		item player.ItemStack
		lost float32
	}{{mace, 8.4}, {mace.WithEnchant(player.EnchantBreach, 4), 10}} {
		var lost float32
		w.Run(func(*world.Region) {
			p.Inventory().SetItem(p.HeldSlot(), c.item)
			p.SetHealth(20)
			before := p.Health()
			w.HostIn.Systems().Hurt(p, 10, player.DamageSource{Cause: player.DamageEntityAttack, Attacker: p})
			lost = before - p.Health()
		})
		if math.Abs(float64(lost-c.lost)) > 0.001 {
			t.Errorf("%v: lost %v, want %v", c.item.Enchants(), lost, c.lost)
		}
	}
}
