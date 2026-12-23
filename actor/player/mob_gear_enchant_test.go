package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/world"
)

// spawnSettled spawns typ next to the player and waits for its components to apply.
func spawnSettled(t *testing.T, p *Player, d *world.Dimension, typ string) *Mob {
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
	runIn(t, d, func(*world.Region) { o.m.SetPersistent() })
	return o
}

// TestMobFireProtection sets armoured zombies on fire for 5 seconds: Fire Protection IV on
// one piece cuts 60% (40 ticks left), on two pieces it keeps the zombie from catching.
func TestMobFireProtection(t *testing.T) {
	t.Parallel()
	p, d := meleeScene(t)
	fp := ItemStack{Name: "minecraft:iron_chestplate", Count: 1}.WithEnchant(EnchantFireProtection, 4)
	for _, c := range []struct {
		pieces int
		want   int32
	}{{0, 100}, {1, 40}, {2, 0}} {
		o := spawnSettled(t, p, d, "minecraft:zombie")
		var got int32
		runIn(t, d, func(*world.Region) {
			for i := range c.pieces {
				o.items.stacks[mobArmourSlots[i]] = fp
			}
			o.m.SetFireTicks(0)
			o.SetOnFire(5)
			got = o.m.FireTicks()
		})
		onRegion(d, func(*world.Region) { o.remove(o.entity) })
		if got != c.want {
			t.Errorf("%d Fire Protection IV pieces: %d fire ticks, want %d", c.pieces, got, c.want)
		}
	}
}

// TestMobThorns hits a zombie wearing a Thorns XII chestplate with a sword: the chance is
// past 1 and from level 11 the damage is level - 10, so the player takes 2 and the
// chestplate 3 wear on top of the hit's 1.
func TestMobThorns(t *testing.T) {
	t.Parallel()
	p, d := meleeScene(t)
	p.s.difficulty.Store(2) // normal: a mob's damage to a player is not scaled
	o := spawnSettled(t, p, d, "minecraft:zombie")
	var before, after float32
	var wear int32
	runIn(t, d, func(*world.Region) {
		o.items.stacks[mob.EquipChest] = ItemStack{Name: "minecraft:iron_chestplate", Count: 1}.WithEnchant(EnchantThorns, 12)
		p.inventory.main[p.inventory.held] = ItemStack{Name: "minecraft:iron_sword", Count: 1}
		before = p.Health()
		p.attackMob(o)
		after = p.Health()
		wear = o.items.stacks[mob.EquipChest].Damage()
	})
	if before-after != 2 || wear != 4 {
		t.Errorf("Thorns XII on a zombie: player lost %v (want 2), chestplate wore %d (want 1 + 3)", before-after, wear)
	}
}

// TestMobArrowEnchants: an arrow a skeleton shoots takes its bow's Power, Punch and Flame,
// and a pillager's Piercing.
func TestMobArrowEnchants(t *testing.T) {
	t.Parallel()
	p, d := meleeScene(t)
	o := spawnSettled(t, p, d, "minecraft:skeleton")
	var a, b Projectile
	runIn(t, d, func(*world.Region) {
		o.items.stacks[mob.EquipMainhand] = ItemStack{Name: "minecraft:bow", Count: 1}.
			WithEnchant(enchantPower, 5).WithEnchant(enchantPunch, 2).WithEnchant(enchantFlame, 1)
		o.enchantArrow(&a)
		o.items.stacks[mob.EquipMainhand] = ItemStack{Name: "minecraft:crossbow", Count: 1}.WithEnchant(enchantPiercing, 4)
		o.enchantArrow(&b)
	})
	if a.power != 5 || a.punch != 2*punchPerLevel || a.fireTicks != flameArrowTicks {
		t.Errorf("bow: power %d punch %v fire %d", a.power, a.punch, a.fireTicks)
	}
	if b.pierce != 4 || b.power != 0 || b.fireTicks != 0 {
		t.Errorf("crossbow: pierce %d power %d fire %d", b.pierce, b.power, b.fireTicks)
	}
}

// TestMobKnockback: a mob's Knockback L sword pushes a still player L x 0.4 level and
// L x 0.1 up, the upward speed capped at 0.4; none without the enchantment.
func TestMobKnockback(t *testing.T) {
	t.Parallel()
	p, d := meleeScene(t)
	o := spawnSettled(t, p, d, "minecraft:zombie")
	push := func(level int16) (v mgl32.Vec3) {
		runIn(t, d, func(*world.Region) {
			s := ItemStack{Name: "minecraft:iron_sword", Count: 1}
			if level > 0 {
				s = s.WithEnchant(EnchantKnockback, level)
			}
			o.items.stacks[mob.EquipMainhand] = s
			p.move.velocity = mgl32.Vec3{}
			o.weaponKnockback(p)
			v = p.move.velocity
		})
		return v
	}
	if v := push(0); v != (mgl32.Vec3{}) {
		t.Errorf("no Knockback: pushed %v", v)
	}
	for _, c := range []struct {
		level      int16
		flat, lift float32
	}{{1, 0.4, 0.1}, {2, 0.8, 0.2}, {5, 2, 0.4}} {
		v := push(c.level)
		flat := mgl32.Vec2{v[0], v[2]}.Len()
		if flat < c.flat-0.001 || flat > c.flat+0.001 || v[1] < c.lift-0.001 || v[1] > c.lift+0.001 {
			t.Errorf("Knockback %d: pushed %v (flat %v), want flat %v up %v", c.level, v, flat, c.flat, c.lift)
		}
	}
}

// TestMobDepthStrider: the mob's physics reads Depth Strider from the boots it wears only.
func TestMobDepthStrider(t *testing.T) {
	t.Parallel()
	p, d := meleeScene(t)
	o := spawnSettled(t, p, d, "minecraft:zombie")
	var boots, chest int32
	runIn(t, d, func(*world.Region) {
		ds := ItemStack{Name: "minecraft:iron_boots", Count: 1}.WithEnchant(enchantDepthStrider, 3)
		o.items.stacks[mob.EquipChest] = ds
		chest = o.DepthStrider(o.m)
		o.items.stacks[mob.EquipFeet] = ds
		boots = o.DepthStrider(o.m)
	})
	if boots != 3 || chest != 0 {
		t.Errorf("Depth Strider III: boots %d (want 3), chest only %d (want 0)", boots, chest)
	}
}
