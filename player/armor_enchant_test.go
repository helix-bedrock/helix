package player

import (
	"math"
	"testing"

	"github.com/helix-bedrock/helix/world"
)

// TestProtectionEnchantments hurts a player wearing one pair of leather boots (1 armour
// point) for 10 of each cause. Armour, where the cause allows it, takes
// max(1 - 10/2, 0.2)/25 = 0.8%; with no armour it takes nothing. The protection
// enchantments then take 4% a point: Protection 1 a level on every cause, Feather Falling
// 3 a level on falls, Fire, Blast and Projectile Protection 2 a level on theirs.
func TestProtectionEnchantments(t *testing.T) {
	t.Parallel()
	p, d := meleeScene(t)
	boots := ItemStack{Name: "minecraft:leather_boots", Count: 1}
	for _, c := range []struct {
		name  string
		item  ItemStack
		cause DamageCause
		lost  float32
	}{
		{"bare, fall", ItemStack{}, DamageFall, 10},
		{"bare, fire", ItemStack{}, DamageFire, 10},
		{"Feather Falling IV, fall", boots.WithEnchant(EnchantFeatherFalling, 4), DamageFall, 5.2},
		{"Protection IV, fall", boots.WithEnchant(EnchantProtection, 4), DamageFall, 8.4},
		{"Feather Falling IV, fire", boots.WithEnchant(EnchantFeatherFalling, 4), DamageFire, 9.92},
		{"Fire Protection IV, fire", boots.WithEnchant(EnchantFireProtection, 4), DamageFire, 6.7456},
		{"Blast Protection IV, blast", boots.WithEnchant(EnchantBlastProtection, 4), DamageEntityExplosion, 6.7456},
		{"Projectile Protection IV, arrow", boots.WithEnchant(EnchantProjectileProtection, 4), causeProjectile, 6.7456},
		{"leather, arrow", boots, causeProjectile, 9.92},
	} {
		p.inventory.armor[armorFeet] = c.item
		var lost float32
		runIn(t, d, func(*world.Region) {
			p.SetHealth(20)
			p.hurt.ticks = 0
			before := p.Health()
			p.s.game.sys.Hurt(p, 10, DamageSource{Cause: c.cause})
			lost = before - p.Health()
		})
		if math.Abs(float64(lost-c.lost)) > 0.001 {
			t.Errorf("%s: lost %v, want %v", c.name, lost, c.lost)
		}
	}
}
