package player_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/enchantname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
)

// TestMobFireProtection sets armoured zombies on fire for 5 seconds: Fire Protection IV on
// one piece cuts 60% (40 ticks left), on two pieces it keeps the zombie from catching.
func TestMobFireProtection(t *testing.T) {
	t.Parallel()
	w := playertest.OpenFloor(t)
	fp := player.ItemStack{Name: itemname.IronChestplate, Count: 1}.WithEnchant(player.EnchantFireProtection, 4)
	for _, c := range []struct {
		pieces int
		want   int32
	}{{0, 100}, {1, 40}, {2, 0}} {
		o := w.Settled(t, entityname.Zombie)
		var got int32
		w.Run(func(*world.Region) {
			for i := range c.pieces {
				playertest.Mob(o).Wear(mob.EquipHead+i, fp)
			}
			playertest.Mob(o).Brain.SetFireTicks(0)
			o.SetOnFire(5)
			got = playertest.Mob(o).Brain.FireTicks()
		})
		w.Run(func(*world.Region) { o.Remove() })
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
	w := playertest.OpenFloor(t)
	p := w.Player
	w.HostIn.Difficulty(player.DifficultyNormal) // normal: a mob's damage to a player is not scaled
	o := w.Settled(t, entityname.Zombie)
	var before, after float32
	var wear int32
	w.Run(func(*world.Region) {
		playertest.Mob(o).Wear(mob.EquipChest, player.ItemStack{Name: itemname.IronChestplate, Count: 1}.WithEnchant(player.EnchantThorns, 12))
		p.Inventory().SetItem(p.HeldSlot(), player.ItemStack{Name: itemname.IronSword, Count: 1})
		before = p.Health()
		w.In.AttackMob(o)
		after = p.Health()
		wear = playertest.Mob(o).Worn(mob.EquipChest).Damage()
	})
	if before-after != 2 || wear != 4 {
		t.Errorf("Thorns XII on a zombie: player lost %v (want 2), chestplate wore %d (want 1 + 3)", before-after, wear)
	}
}

// TestMobArrowEnchants: an arrow a skeleton shoots takes its bow's Power, Punch and Flame,
// and a pillager's Piercing.
func TestMobArrowEnchants(t *testing.T) {
	t.Parallel()
	w := playertest.OpenFloor(t)
	o := w.Settled(t, entityname.Skeleton)
	var a, b player.Projectile
	bow, crossbow := playertest.Projectile(&a), playertest.Projectile(&b)
	w.Run(func(*world.Region) {
		playertest.Mob(o).Wear(mob.EquipMainhand, player.ItemStack{Name: itemname.Bow, Count: 1}.
			WithEnchant(w.EnchantID(t, enchantname.Power), 5).WithEnchant(w.EnchantID(t, enchantname.Punch), 2).WithEnchant(w.EnchantID(t, enchantname.Flame), 1))
		playertest.Mob(o).EnchantArrow(&a)
		playertest.Mob(o).Wear(mob.EquipMainhand, player.ItemStack{Name: itemname.Crossbow, Count: 1}.WithEnchant(player.EnchantPiercing, 4))
		playertest.Mob(o).EnchantArrow(&b)
	})
	if *bow.Power != 5 || *bow.Punch != 2*1.6 || *bow.FireTicks != 5*20 {
		t.Errorf("bow: power %d punch %v fire %d", *bow.Power, *bow.Punch, *bow.FireTicks)
	}
	if *crossbow.Pierce != 4 || *crossbow.Power != 0 || *crossbow.FireTicks != 0 {
		t.Errorf("crossbow: pierce %d power %d fire %d", *crossbow.Pierce, *crossbow.Power, *crossbow.FireTicks)
	}
}

// TestMobKnockback: a mob's Knockback L sword pushes a still player L x 0.4 level and
// L x 0.1 up, the upward speed capped at 0.4; none without the enchantment.
func TestMobKnockback(t *testing.T) {
	t.Parallel()
	w := playertest.OpenFloor(t)
	p := w.Player
	o := w.Settled(t, entityname.Zombie)
	push := func(level int16) (v mgl32.Vec3) {
		w.Run(func(*world.Region) {
			s := player.ItemStack{Name: itemname.IronSword, Count: 1}
			if level > 0 {
				s = s.WithEnchant(player.EnchantKnockback, level)
			}
			playertest.Mob(o).Wear(mob.EquipMainhand, s)
			p.SetVelocity(mgl32.Vec3{})
			playertest.Mob(o).PushWithWeapon(p)
			v = p.Velocity()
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
	w := playertest.OpenFloor(t)
	o := w.Settled(t, entityname.Zombie)
	var boots, chest int32
	w.Run(func(*world.Region) {
		ds := player.ItemStack{Name: itemname.IronBoots, Count: 1}.WithEnchant(w.EnchantID(t, enchantname.DepthStrider), 3)
		playertest.Mob(o).Wear(mob.EquipChest, ds)
		chest = o.DepthStrider(playertest.Mob(o).Brain)
		playertest.Mob(o).Wear(mob.EquipFeet, ds)
		boots = o.DepthStrider(playertest.Mob(o).Brain)
	})
	if boots != 3 || chest != 0 {
		t.Errorf("Depth Strider III: boots %d (want 3), chest only %d (want 0)", boots, chest)
	}
}
