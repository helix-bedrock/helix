package player_test

import (
	"math"
	"testing"

	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
)

// TestProtectionEnchantments hurts a player wearing one pair of leather boots (1 armour
// point) for 10 of each cause. Armour, where the cause allows it, takes
// max(1 - 10/2, 0.2)/25 = 0.8%; with no armour it takes nothing. The protection
// enchantments then take 4% a point: Protection 1 a level on every cause, Feather Falling
// 3 a level on falls, Fire, Blast and Projectile Protection 2 a level on theirs.
func TestProtectionEnchantments(t *testing.T) {
	t.Parallel()
	w := playertest.OpenFloor(t)
	p := w.Player
	p.SetTuning(player.TuneHurtTicks, 0) // each hurt counts by itself
	boots := player.ItemStack{Name: itemname.LeatherBoots, Count: 1}
	for _, c := range []struct {
		name  string
		item  player.ItemStack
		cause player.DamageCause
		lost  float32
	}{
		{"bare, fall", player.ItemStack{}, player.DamageFall, 10},
		{"bare, fire", player.ItemStack{}, player.DamageFire, 10},
		{"Feather Falling IV, fall", boots.WithEnchant(player.EnchantFeatherFalling, 4), player.DamageFall, 5.2},
		{"Protection IV, fall", boots.WithEnchant(player.EnchantProtection, 4), player.DamageFall, 8.4},
		{"Feather Falling IV, fire", boots.WithEnchant(player.EnchantFeatherFalling, 4), player.DamageFire, 9.92},
		{"Fire Protection IV, fire", boots.WithEnchant(player.EnchantFireProtection, 4), player.DamageFire, 6.7456},
		{"Blast Protection IV, blast", boots.WithEnchant(player.EnchantBlastProtection, 4), player.DamageEntityExplosion, 6.7456},
		{"Projectile Protection IV, arrow", boots.WithEnchant(player.EnchantProjectileProtection, 4), player.DamageProjectile, 6.7456},
		{"leather, arrow", boots, player.DamageProjectile, 9.92},
	} {
		var lost float32
		w.Run(func(*world.Region) {
			p.Armour().SetItem(mob.EquipFeet-mob.EquipHead, c.item)
			p.SetHealth(20)
			before := p.Health()
			w.HostIn.Systems().Hurt(p, 10, player.DamageSource{Cause: c.cause})
			lost = before - p.Health()
		})
		if math.Abs(float64(lost-c.lost)) > 0.001 {
			t.Errorf("%s: lost %v, want %v", c.name, lost, c.lost)
		}
	}
}
