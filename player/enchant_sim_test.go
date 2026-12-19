package player

import (
	"math/rand/v2"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// meleeResult is what one hit did to a fresh mob.
type meleeResult struct {
	lost  float32
	fire  int32
	slow  int32
	speed float32
}

// meleeScene is a test world with the player standing on a stone floor.
func meleeScene(t *testing.T) (*Player, *world.Dimension) {
	p, d := apiWorldOf(t, func(*Setup) {}, true)
	p.s.setUpMobs()
	p.flush = func() {}
	onRegion(d, func(r *world.Region) {
		for x := 0; x < 16; x++ {
			for z := 0; z < 16; z++ {
				setNamed(t, p, r, cube.Pos{x, -2, z}, "minecraft:stone", nil)
			}
		}
	})
	return p, d
}

// meleeHit spawns typ next to the player, waits for it to settle, hits it once with held,
// and reads what the hit did.
func meleeHit(t *testing.T, p *Player, d *world.Dimension, typ string, held ItemStack) meleeResult {
	t.Helper()
	var o *Mob
	var ok bool
	onRegion(d, func(*world.Region) {
		o, ok = p.s.SpawnMobEvent(d, typ, p.entity.Position().Add(mgl32.Vec3{1.5, 0, 0}), 0, "")
	})
	if !ok {
		t.Fatalf("no %s", typ)
	}
	n := 0
	waitRegion(t, d, func(*world.Region) bool { n++; return n > 3 })
	p.inventory.main[p.inventory.held] = held
	var res meleeResult
	var before float32
	runIn(t, d, func(*world.Region) {
		o.m.SetPersistent()
		before = o.m.HealthValue()
		p.attackMob(o)
		res.lost = before - o.m.HealthValue()
		res.fire = o.m.FireTicks()
		v := o.m.Velocity()
		res.speed = mgl32.Vec2{v.X, v.Z}.Len()
	})
	runIn(t, d, func(*world.Region) {
		if e, ok := o.m.Effects().Get(EffectSlowness); ok {
			res.slow = e.Duration
		}
	})
	onRegion(d, func(*world.Region) { o.remove(o.entity) })
	return res
}

// TestMeleeEnchantments hits fresh mobs with enchanted swords.
func TestMeleeEnchantments(t *testing.T) {
	p, d := meleeScene(t)
	sword := ItemStack{Name: "minecraft:iron_sword", Count: 1}
	// An iron sword does 7. Melee enchantments add their sum floored: Sharpness V 6.25 to 6,
	// Smite V 12.5 to 12 on the undead only, Bane I 2.5 to 2 on arthropods only. A zombie's
	// 2 armour points take a little off, and the health lost is whole.
	for _, c := range []struct {
		name, mob  string
		item       ItemStack
		lost       float32
		fireMin    int32
		slowMin    int32
		slowMax    int32
		speedAbove float32
	}{
		{"plain golem", "minecraft:iron_golem", sword, 7, 0, 0, 0, 0},
		{"Sharpness V golem", "minecraft:iron_golem", sword.WithEnchant(EnchantSharpness, 5), 13, 0, 0, 0, 0},
		{"Smite V golem", "minecraft:iron_golem", sword.WithEnchant(EnchantSmite, 5), 7, 0, 0, 0, 0},
		{"plain zombie", "minecraft:zombie", sword, 6, 0, 0, 0, 0},
		{"Smite V zombie", "minecraft:zombie", sword.WithEnchant(EnchantSmite, 5), 18, 0, 0, 0, 0},
		// Slowness for 20 ticks plus under 10 a level; a tick has passed when it is read.
		{"Bane I spider", "minecraft:spider", sword.WithEnchant(EnchantBane, 1), 9, 0, 19, 29, 0},
		// 4 seconds a level.
		{"Fire Aspect II cow", "minecraft:cow", sword.WithEnchant(enchantFireAspect, 2), 7, 159, 0, 0, 0},
		// The push of 0.4, plus 0.4 a level.
		{"Knockback II cow", "minecraft:cow", sword.WithEnchant(EnchantKnockback, 2), 7, 0, 0, 0, 0.9},
	} {
		r := meleeHit(t, p, d, c.mob, c.item)
		ok := r.lost == c.lost && r.fire >= c.fireMin && r.slow >= c.slowMin && r.slow <= c.slowMax && r.speed > c.speedAbove
		if c.fireMin == 0 && c.mob == "minecraft:cow" && r.fire != 0 {
			ok = false
		}
		if !ok {
			t.Errorf("%s: lost %v, fire %d, slowness %d, push %.3f", c.name, r.lost, r.fire, r.slow, r.speed)
		}
	}
}

// bowShot spawns typ 4 blocks in front of the player (who looks along +z), shoots it
// with bow at full draw, and reads what the arrow did once it landed.
func bowShot(t *testing.T, p *Player, d *world.Dimension, typ string, bow ItemStack) (meleeResult, int) {
	t.Helper()
	var o *Mob
	var ok bool
	at := p.entity.Position()
	onRegion(d, func(*world.Region) {
		o, ok = p.s.SpawnMobEvent(d, typ, at.Add(mgl32.Vec3{0, 0, 4}), 0, "")
	})
	if !ok {
		t.Fatalf("no %s", typ)
	}
	n := 0
	waitRegion(t, d, func(*world.Region) bool { n++; return n > 3 })
	p.inventory.main[p.inventory.held] = bow
	p.inventory.main[p.inventory.held+1] = ItemStack{Name: "minecraft:arrow", Count: 10}
	var before float32
	runIn(t, d, func(*world.Region) {
		o.m.SetPersistent()
		before = o.m.HealthValue()
		p.releaseBow(bow, 15)
	})
	var res meleeResult
	n = 0
	waitRegion(t, d, func(*world.Region) bool {
		n++
		res.lost = before - o.m.HealthValue()
		return res.lost > 0 || n > 40
	})
	runIn(t, d, func(*world.Region) {
		res.fire = o.m.FireTicks()
		v := o.m.Velocity()
		res.speed = mgl32.Vec2{v.X, v.Z}.Len()
	})
	arrows := p.inventory.main[p.inventory.held+1].Count
	onRegion(d, func(*world.Region) { o.remove(o.entity) })
	return res, int(arrows)
}

// TestBowEnchantments shoots mobs with enchanted bows.
func TestBowEnchantments(t *testing.T) {
	p, d := meleeScene(t)
	bow := ItemStack{Name: "minecraft:bow", Count: 1}
	// A part draw (no critical) does 5 here; Power multiplies by 1.25 + 0.25 a level before
	// rounding up, Punch pushes 1.6 a level more along the flight, Flame burns 5 seconds,
	// and Infinity keeps the arrow.
	for _, c := range []struct {
		name       string
		item       ItemStack
		lost       float32
		fire       bool
		arrowsLeft int
		pushAbove  float32
	}{
		{"plain", bow, 5, false, 9, 0},
		{"Power V", bow.WithEnchant(enchantPower, 5), 11, false, 9, 0},
		{"Punch II", bow.WithEnchant(enchantPunch, 2), 5, false, 9, 0.7},
		{"Flame", bow.WithEnchant(enchantFlame, 1), 5, true, 9, 0},
		{"Infinity", bow.WithEnchant(enchantInfinity, 1), 5, false, 10, 0},
	} {
		r, left := bowShot(t, p, d, "minecraft:iron_golem", c.item)
		k, _ := bowShot(t, p, d, "minecraft:pig", c.item)
		if r.lost != c.lost || (r.fire > 0) != c.fire || left != c.arrowsLeft || k.speed <= c.pushAbove || (c.pushAbove == 0 && k.speed > 0.5) {
			t.Errorf("%s: golem lost %v, fire %d, arrows %d; pig push %.3f", c.name, r.lost, r.fire, left, k.speed)
		}
	}
}

// TestThornsHurtsMob: Thorns hurts a mob that hits its wearer.
func TestThornsHurtsMob(t *testing.T) {
	p, d := meleeScene(t)
	var o *Mob
	onRegion(d, func(*world.Region) {
		o, _ = p.s.SpawnMobEvent(d, "minecraft:zombie", p.entity.Position().Add(mgl32.Vec3{1.5, 0, 0}), 0, "")
	})
	n := 0
	waitRegion(t, d, func(*world.Region) bool { n++; return n > 3 })
	p.s.difficulty.Store(2)
	p.rng = rand.New(rand.NewPCG(1, 2))
	p.inventory.armor[armorChest] = ItemStack{Name: "minecraft:iron_chestplate", Count: 1}.WithEnchant(EnchantThorns, 12)
	runIn(t, d, func(*world.Region) {
		before := o.m.HealthValue()
		// Thorns from level 11 always strikes, for level - 10: 2, less the zombie's armour.
		hurt := p.s.game.sys.Hurt(p, 4, DamageSource{Cause: DamageEntityAttack, By: o, Mob: o.m.Type()})
		if lost := before - o.m.HealthValue(); !hurt || lost < 1 {
			t.Errorf("player hurt %v, zombie lost %v", hurt, lost)
		}
	})
}
