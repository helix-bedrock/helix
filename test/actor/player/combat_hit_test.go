package player_test

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/effectname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
)

func near(a, b float32) bool { return math.Abs(float64(a-b)) < 0.0001 }

// TestFoodFromItemData reads foods out of the items' own data, in both shapes BDS
// uses, and leaves other items alone.
func TestFoodFromItemData(t *testing.T) {
	t.Parallel()
	w := playertest.Open(t, player.Start{})
	food := func(name string) (player.FoodItem, bool) {
		return w.HostIn.Systems().FoodOf(w.Player, player.ItemStack{Name: name, Count: 1})
	}
	apple, ok := food(itemname.Apple)
	if !ok || apple.Nutrition != 4 || !near(apple.SaturationModifier, 0.3) || apple.Duration != 32 || !apple.CanAlwaysEat {
		t.Errorf("apple = %+v", apple)
	}
	if bread, _ := food(itemname.Bread); bread.Nutrition != 5 || bread.CanAlwaysEat {
		t.Errorf("bread = %+v", bread)
	}
	golden, _ := food(itemname.GoldenApple)
	if !golden.CanAlwaysEat || len(golden.Effects) != 2 || golden.Effects[0].Duration != 100 {
		t.Errorf("golden apple = %+v", golden)
	}
	if stew, _ := food(itemname.MushroomStew); stew.Becomes != "bowl" {
		t.Errorf("stew = %+v", stew)
	}
	if _, ok := food(itemname.Stick); ok {
		t.Error("a stick is food")
	}
}

// TestAttackEffects pins Strength and Weakness to BDS's sums.
func TestAttackEffects(t *testing.T) {
	t.Parallel()
	w := playertest.Open(t, player.Start{})
	strength, _ := w.Host.EffectNamed(effectname.Strength)
	weakness, _ := w.Host.EffectNamed(effectname.Weakness)
	if got := strength.Attack(1, 8); !near(got, (8*1.3+1)*1.3+1) {
		t.Errorf("strength II = %v", got)
	}
	if got := weakness.Attack(0, 1); !near(got, 0.3) {
		t.Errorf("weakness I = %v", got)
	}
	if got := weakness.Attack(4, 1); got != 0 {
		t.Errorf("weakness never goes below 0: %v", got)
	}
}

// TestProtection pins each kind of armour enchantment to BDS's multiplier.
func TestProtection(t *testing.T) {
	t.Parallel()
	w := playertest.Open(t, player.Start{})
	for _, c := range []struct {
		id    int16
		cause player.DamageCause
		want  int32
	}{
		{player.EnchantProtection, player.DamageEntityAttack, 4}, {player.EnchantProtection, player.DamageStarve, 0}, {player.EnchantProtection, player.DamageVoid, 0},
		{player.EnchantFeatherFalling, player.DamageFall, 12}, {player.EnchantFeatherFalling, player.DamageEntityAttack, 0},
		{player.EnchantFireProtection, player.DamageFire, 8}, {player.EnchantFireProtection, player.DamageFall, 0}, {player.EnchantBlastProtection, player.DamageBlockExplosion, 8}, {player.EnchantProjectileProtection, player.DamageProjectile, 8},
	} {
		e, ok := w.Host.Enchantment(c.id)
		if !ok {
			t.Fatalf("no enchantment %d", c.id)
		}
		if got := e.Protection(4, c.cause); got != c.want {
			t.Errorf("enchantment %d cause %d = %d, want %d", c.id, c.cause, got, c.want)
		}
	}
}

// TestKnockbackStep pins one push: away along the direction, kept to the cap upward.
func TestKnockbackStep(t *testing.T) {
	t.Parallel()
	w := playertest.OpenFloor(t)
	target := w.Player
	at := target.Entity().Position()
	pushed := func(from mgl32.Vec3) (v mgl32.Vec3) {
		attacker, _ := w.Join(t, from, nil)
		w.Run(func(*world.Region) {
			target.SetVelocity(mgl32.Vec3{})
			w.HostIn.Systems().Knockback(target, attacker, 0)
			v = target.Velocity()
		})
		return v
	}
	if v := pushed(at.Sub(mgl32.Vec3{3, 0, 4})); !near(v[0], 0.24) || !near(v[2], 0.32) || !near(v[1], target.Tuning(player.TuneKnockbackCap)) {
		t.Errorf("push = %v", v)
	}
	if v := pushed(at); v[0] != 0 || v[2] != 0 {
		t.Errorf("no direction = %v", v)
	}
}

// TestEquipRefused leaves what may not go on where it is.
func TestEquipRefused(t *testing.T) {
	t.Parallel()
	w := playertest.Open(t, player.Start{})
	*w.In.Flush = func() {}
	p := w.Player
	one := func(name string) player.ItemStack { return player.ItemStack{Name: name, Count: 1} }
	binding := enchantmentWith(t, w, func(e *player.Enchantment) bool { return e.StaysWorn })
	helmet := one(itemname.IronHelmet)
	for _, c := range []struct {
		what       string
		worn, held player.ItemStack
		on         bool
	}{
		{"a stick", player.ItemStack{}, one(itemname.Stick), false},
		{"a head", player.ItemStack{}, one(blockname.SkeletonSkull), false},
		{"a helmet over a cursed one", helmet.WithEnchant(binding, 1), helmet, false},
		{"a locked helmet", player.ItemStack{}, helmet.WithLock(player.ItemLockedInSlot), false},
		{"a helmet", player.ItemStack{}, helmet, true},
	} {
		w.Run(func(*world.Region) {
			p.Armour().SetItem(0, c.worn)
			p.Inventory().SetItem(p.HeldSlot(), c.held)
			if on := w.HostIn.Systems().EquipArmor(p, p.Held()); on != c.on {
				t.Errorf("%s goes on: %v, want %v", c.what, on, c.on)
			}
		})
	}
}
