package player_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/enchantname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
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

// meleeHit spawns typ next to the player, waits for it to settle, hits it once with held,
// and reads what the hit did.
func meleeHit(t *testing.T, w *playertest.World, typ string, held player.ItemStack) meleeResult {
	t.Helper()
	return meleeHitWhen(t, w, typ, held, func(*player.Mob) bool { return true })
}

// meleeHitWhen is meleeHit that hits in a tick in which ready holds for the mob.
func meleeHitWhen(t *testing.T, w *playertest.World, typ string, held player.ItemStack, ready func(*player.Mob) bool) meleeResult {
	t.Helper()
	p := w.Player
	var o *player.Mob
	var ok bool
	w.Run(func(*world.Region) {
		o, ok = w.Host.SpawnMobEvent(w.Dim, typ, p.Entity().Position().Add(mgl32.Vec3{1.5, 0, 0}), 0, "")
	})
	if !ok {
		t.Fatalf("no %s", typ)
	}
	w.WaitTicks(t, 3)
	var res meleeResult
	var before float32
	w.Wait(t, func(*world.Region) bool {
		if !ready(o) {
			return false
		}
		p.Inventory().SetItem(p.HeldSlot(), held)
		playertest.Mob(o).Brain.SetPersistent()
		before = playertest.Mob(o).Brain.HealthValue()
		// The mob may be walking by now, which is not the hit's push.
		was := playertest.Mob(o).Brain.Velocity()
		w.In.AttackMob(o)
		res.lost = before - playertest.Mob(o).Brain.HealthValue()
		res.fire = playertest.Mob(o).Brain.FireTicks()
		v := playertest.Mob(o).Brain.Velocity()
		res.speed = mgl32.Vec2{v.X - was.X, v.Z - was.Z}.Len()
		return true
	})
	w.Run(func(*world.Region) {
		if e, ok := playertest.Mob(o).Brain.Effects().Get(player.EffectSlowness); ok {
			res.slow = e.Duration
		}
	})
	w.Run(func(*world.Region) { o.Remove() })
	return res
}

// TestMeleeEnchantments hits fresh mobs with enchanted swords.
func TestMeleeEnchantments(t *testing.T) {
	t.Parallel()
	w := playertest.OpenFloor(t)
	w.Freeze()
	sword := player.ItemStack{Name: itemname.IronSword, Count: 1}
	// An iron sword does 7. Melee enchantments add their sum floored: Sharpness V 6.25 to 6,
	// Smite V 12.5 to 12 on the undead only, Bane I 2.5 to 2 on arthropods only. A zombie
	// burns in the sun, which has just taken 1: only what is above that counts, less what its own 2 armour
	// points take.
	for _, c := range []struct {
		name, mob string
		item      player.ItemStack
		lost      float32
		fireMin   int32
		slowMin   int32
		slowMax   int32
		// push is the least push, 0 for none at all.
		push float32
	}{
		{"plain golem", entityname.IronGolem, sword, 7, 0, 0, 0, 0},
		{"Sharpness V golem", entityname.IronGolem, sword.WithEnchant(player.EnchantSharpness, 5), 13, 0, 0, 0, 0},
		{"Smite V golem", entityname.IronGolem, sword.WithEnchant(player.EnchantSmite, 5), 7, 0, 0, 0, 0},
		{"plain zombie", entityname.Zombie, sword, 5.904, 0, 0, 0, 0.3},
		{"Smite V zombie", entityname.Zombie, sword.WithEnchant(player.EnchantSmite, 5), 17.712, 0, 0, 0, 0.3},
		// Slowness for 20 ticks plus under 10 a level; a tick has passed when it is read.
		{"Bane I spider", entityname.Spider, sword.WithEnchant(player.EnchantBane, 1), 9, 0, 19, 29, 0.3},
		// 4 seconds a level.
		{"Fire Aspect II cow", entityname.Cow, sword.WithEnchant(player.EnchantFireAspect, 2), 7, 159, 0, 0, 0.3},
		// The push of 0.4, plus 0.4 a level.
		{"Knockback II cow", entityname.Cow, sword.WithEnchant(player.EnchantKnockback, 2), 7, 0, 0, 0, 0.9},
		// An iron golem resists every push: measured on BDS 1.26.70 with a plain hit's 0.4 and with this one.
		{"Knockback II golem", entityname.IronGolem, sword.WithEnchant(player.EnchantKnockback, 2), 7, 0, 0, 0, 0},
	} {
		r := meleeHit(t, w, c.mob, c.item)
		ok := mgl32.FloatEqualThreshold(r.lost, c.lost, 1e-3) && r.fire >= c.fireMin && r.slow >= c.slowMin && r.slow <= c.slowMax && (c.push == 0 && r.speed == 0 || c.push > 0 && r.speed > c.push)
		if c.fireMin == 0 && c.mob == entityname.Cow && r.fire != 0 {
			ok = false
		}
		if !ok {
			t.Errorf("%s: lost %v, fire %d, slowness %d, push %.3f", c.name, r.lost, r.fire, r.slow, r.speed)
		}
	}
}

// TestResistedHitKeepsSpeed hits an iron golem that is on the move. On BDS 1.26.70 its knockback resistance
// of 1 leaves the whole knockback out, so it goes on as fast as before.
func TestResistedHitKeepsSpeed(t *testing.T) {
	t.Parallel()
	w := playertest.OpenFloor(t)
	golem := w.Settled(t, entityname.IronGolem)
	w.Run(func(*world.Region) {
		moving := mgl32.Vec3{0.1, 0, 0.05}
		golem.SetVelocity(moving)
		health := playertest.Mob(golem).Brain.HealthValue()
		w.In.AttackMob(golem)
		if playertest.Mob(golem).Brain.HealthValue() >= health {
			t.Fatal("the hit did not land")
		}
		if v := playertest.Mob(golem).Brain.Velocity(); v.X != moving[0] || v.Y != moving[1] || v.Z != moving[2] {
			t.Errorf("the hit left it a speed of %v, want %v", v, moving)
		}
	})
}

// bowDraw is how many ticks the bow is drawn: a part draw, so no critical, and one that keeps
// the damage before it is rounded up well between two whole numbers. The arrow's speed is a
// little random; after 15 ticks one shot in a few hundred did a point less.
const bowDraw = 13

// bowShot spawns typ 4 blocks in front of the player (who looks along +z), shoots it
// with bow at full draw, and reads what the arrow did once it landed.
func bowShot(t *testing.T, w *playertest.World, typ string, bow player.ItemStack) (meleeResult, int) {
	return bowShotAt(t, w, typ, bow, 4)
}

// bowShotAt is bowShot with the mob dist blocks away.
func bowShotAt(t *testing.T, w *playertest.World, typ string, bow player.ItemStack, dist float32) (meleeResult, int) {
	t.Helper()
	p := w.Player
	var o *player.Mob
	var ok bool
	at := p.Entity().Position()
	event := ""
	if typ == entityname.Pig {
		event = "minecraft:spawn_adult" // one in twenty is a baby, which the shot passes over
	}
	w.Run(func(*world.Region) {
		o, ok = w.Host.SpawnMobEvent(w.Dim, typ, at.Add(mgl32.Vec3{0, 0, dist}), 0, event)
	})
	if !ok {
		t.Fatalf("no %s", typ)
	}
	w.WaitTicks(t, 3)
	var before float32
	w.Run(func(*world.Region) {
		p.Inventory().SetItem(p.HeldSlot(), bow)
		p.Inventory().SetItem(p.HeldSlot()+1, player.ItemStack{Name: itemname.Arrow, Count: 10})
		playertest.Mob(o).Brain.SetPersistent()
		before = playertest.Mob(o).Brain.HealthValue()
		w.Draw(t, bowDraw)
	})
	var res meleeResult
	n := 0
	w.Wait(t, func(*world.Region) bool {
		n++
		res.lost = before - playertest.Mob(o).Brain.HealthValue()
		return res.lost > 0 || n > 40
	})
	w.Run(func(*world.Region) {
		res.fire = playertest.Mob(o).Brain.FireTicks()
		v := playertest.Mob(o).Brain.Velocity()
		res.speed = mgl32.Vec2{v.X, v.Z}.Len()
	})
	var arrows int
	w.Run(func(*world.Region) {
		arrows = int(p.Inventory().Item(p.HeldSlot() + 1).Count)
		o.Remove()
	})
	return res, arrows
}

// TestBowEnchantments shoots mobs with enchanted bows.
func TestBowEnchantments(t *testing.T) {
	t.Parallel()
	w := playertest.OpenFloor(t)
	w.Freeze()
	bow := player.ItemStack{Name: itemname.Bow, Count: 1}
	// A part draw (no critical) does 4 here; Power multiplies by 1.25 + 0.25 a level before
	// rounding up, Punch pushes 1.6 a level more along the flight, Flame burns 5 seconds,
	// and Infinity keeps the arrow.
	for _, c := range []struct {
		name       string
		item       player.ItemStack
		lost       float32
		fire       bool
		arrowsLeft int
		pushAbove  float32
	}{
		{"plain", bow, 4, false, 9, 0},
		{"Power V", bow.WithEnchant(w.EnchantID(t, enchantname.Power), 5), 9, false, 9, 0},
		{"Punch II", bow.WithEnchant(w.EnchantID(t, enchantname.Punch), 2), 4, false, 9, 0.7},
		{"Flame", bow.WithEnchant(w.EnchantID(t, enchantname.Flame), 1), 4, true, 9, 0},
		{"Infinity", bow.WithEnchant(w.EnchantID(t, enchantname.Infinity), 1), 4, false, 10, 0},
	} {
		r, left := bowShot(t, w, entityname.IronGolem, c.item)
		k, _ := bowShot(t, w, entityname.Pig, c.item)
		if r.lost != c.lost || (r.fire > 0) != c.fire || left != c.arrowsLeft || k.speed <= c.pushAbove || (c.pushAbove == 0 && k.speed > 0.5) {
			t.Errorf("%s: golem lost %v, fire %d, arrows %d; pig push %.3f", c.name, r.lost, r.fire, left, k.speed)
		}
	}
}

// TestThornsHurtsMob: Thorns hurts a mob that hits its wearer.
func TestThornsHurtsMob(t *testing.T) {
	t.Parallel()
	w := playertest.OpenFloor(t)
	p := w.Player
	var o *player.Mob
	w.Run(func(*world.Region) {
		o, _ = w.Host.SpawnMobEvent(w.Dim, entityname.Zombie, p.Entity().Position().Add(mgl32.Vec3{1.5, 0, 0}), 0, "")
	})
	w.WaitTicks(t, 3)
	w.HostIn.Difficulty(player.DifficultyNormal)
	w.Run(func(*world.Region) {
		p.Armour().SetItem(mob.EquipChest-mob.EquipHead, player.ItemStack{Name: itemname.IronChestplate, Count: 1}.WithEnchant(player.EnchantThorns, 12))
		before := playertest.Mob(o).Brain.HealthValue()
		// Thorns from level 11 always strikes, for level - 10: 2, less the 1 the sun has just taken and the zombie's armour.
		hurt := w.HostIn.Systems().Hurt(p, 4, player.DamageSource{Cause: player.DamageEntityAttack, By: o, Mob: playertest.Mob(o).Brain.Type()})
		if lost := before - playertest.Mob(o).Brain.HealthValue(); !hurt || lost < 0.9 {
			t.Errorf("player hurt %v, zombie lost %v", hurt, lost)
		}
	})
}

// crossbowLoad holds the use on a crossbow until it loads by itself, and reports after how
// many ticks it loaded and whether the use stopped then.
func crossbowLoad(t *testing.T, w *playertest.World, bow player.ItemStack) (ticks int, stopped bool) {
	t.Helper()
	p := w.Player
	w.Run(func(*world.Region) {
		p.Inventory().SetItem(p.HeldSlot(), bow)
		p.Inventory().SetItem(p.HeldSlot()+1, player.ItemStack{Name: itemname.Arrow, Count: 10})
		w.UseHeld(t, false)
		for ticks = 1; ticks <= 40; ticks++ {
			w.In.TickUsing()
			if !w.HostIn.Charged(p.Held()).Empty() {
				break
			}
		}
		stopped = !w.In.Using()
	})
	return ticks, stopped
}

// TestCrossbowEnchantments loads crossbows while holding the button: each loads by itself
// after 25 ticks less 5 a Quick Charge level and stays loaded while the button is held;
// a new press shoots, Multishot three arrows, Piercing through a line of mobs.
func TestCrossbowEnchantments(t *testing.T) {
	t.Parallel()
	w := playertest.OpenFloor(t)
	p := w.Player
	bow := player.ItemStack{Name: itemname.Crossbow, Count: 1}
	for _, c := range []struct {
		name  string
		item  player.ItemStack
		ticks int
	}{
		{"plain", bow, 25},
		{"Quick Charge I", bow.WithEnchant(w.EnchantID(t, enchantname.QuickCharge), 1), 20},
		{"Quick Charge III", bow.WithEnchant(w.EnchantID(t, enchantname.QuickCharge), 3), 10},
	} {
		ticks, stopped := crossbowLoad(t, w, c.item)
		if ticks != c.ticks || !stopped {
			t.Errorf("%s: loaded after %d ticks (want %d), use stopped %v", c.name, ticks, c.ticks, stopped)
		}
	}
	// The held button's repeated use does not shoot; a new press does.
	w.Run(func(*world.Region) {
		w.UseHeld(t, true)
		if w.HostIn.Charged(p.Held()).Empty() {
			t.Error("holding the button shot the loaded crossbow")
		}
	})
	count := func() (n int) {
		w.Run(func(r *world.Region) {
			for _, e := range r.AppendEntities(nil) {
				if a, ok := e.Owner().(*player.Projectile); ok && !playertest.Projectile(a).Gone() && a.Owner() == p && a.Spec().ID == entityname.Arrow {
					n++
				}
			}
		})
		return n
	}
	before := count()
	w.Run(func(*world.Region) { w.UseHeld(t, false) })
	if n := count() - before; n != 1 || !w.HostIn.Charged(p.Held()).Empty() {
		t.Errorf("a press shot %d arrows", n)
	}
	crossbowLoad(t, w, bow.WithEnchant(player.EnchantMultishot, 1))
	before = count()
	w.Run(func(*world.Region) { w.UseHeld(t, false) })
	if n := count() - before; n != 3 {
		t.Errorf("Multishot shot %d arrows", n)
	}
	// Piercing II flies through two mobs into the third: all three are hurt.
	var line []*player.Mob
	at := p.Entity().Position()
	w.Run(func(*world.Region) {
		for i := range 3 {
			if o, ok := w.Host.SpawnMobEvent(w.Dim, entityname.IronGolem, at.Add(mgl32.Vec3{0, 0, float32(3 + 3*i)}), 0, ""); ok {
				line = append(line, o)
			}
		}
	})
	w.WaitTicks(t, 3)
	crossbowLoad(t, w, bow.WithEnchant(player.EnchantPiercing, 2))
	w.Run(func(*world.Region) { w.UseHeld(t, false) })
	n := 0
	hurt := 0
	w.Wait(t, func(*world.Region) bool {
		n++
		hurt = 0
		for _, o := range line {
			if playertest.Mob(o).Brain.HealthValue() < playertest.Mob(o).Brain.MaxHealth() {
				hurt++
			}
		}
		return hurt == len(line) || n > 40
	})
	if len(line) != 3 || hurt != 3 {
		t.Errorf("Piercing II hurt %d of %d golems in a line", hurt, len(line))
	}
}

// TestMaceEnchantments smashes golems with maces after a fall of 4 blocks. The smash
// bonus is 2 a block + 6 up to 8 blocks: 14. Density adds 0.5 a block a level, floored
// with the other melee enchantments: Density V +10. Wind Burst throws the attacker up.
func TestMaceEnchantments(t *testing.T) {
	t.Parallel()
	w := playertest.OpenFloor(t)
	p := w.Player
	mace := player.ItemStack{Name: itemname.Mace, Count: 1}
	hit := func(item player.ItemStack, fall float32) (lost, up float32) {
		var o *player.Mob
		w.Run(func(*world.Region) {
			o, _ = w.Host.SpawnMobEvent(w.Dim, entityname.IronGolem, p.Entity().Position().Add(mgl32.Vec3{1.5, 0, 0}), 0, "")
		})
		w.WaitTicks(t, 3)
		w.Run(func(*world.Region) {
			p.Inventory().SetItem(p.HeldSlot(), item)
			p.SetVelocity(mgl32.Vec3{})
			p.SetFallDistance(fall)
			before := playertest.Mob(o).Brain.HealthValue()
			w.In.AttackMob(o)
			lost = before - playertest.Mob(o).Brain.HealthValue()
			up = p.Velocity()[1]
		})
		w.Run(func(*world.Region) { o.Remove() })
		return lost, up
	}
	base, _ := hit(mace, 0)
	smash, _ := hit(mace, 4)
	dense, _ := hit(mace.WithEnchant(player.EnchantDensity, 5), 4)
	_, up := hit(mace.WithEnchant(w.EnchantID(t, enchantname.WindBurst), 1), 4)
	_, still := hit(mace, 4)
	if smash-base != 14 || dense-smash != 10 {
		t.Errorf("mace: no fall %v, fall 4 %v, Density V %v", base, smash, dense)
	}
	if up <= 0.3 || still != 0 {
		t.Errorf("Wind Burst threw the attacker up at %v (plain mace %v)", up, still)
	}
}

// TestArrowFire: an arrow shot through fire catches fire and lights what it hits; a Flame
// arrow shot through water is put out and lights nothing; Fire Aspect does not light a
// mob standing in water.
func TestArrowFire(t *testing.T) {
	t.Parallel()
	w := playertest.OpenFloor(t)
	bow := player.ItemStack{Name: itemname.Bow, Count: 1}
	place := func(pos cube.Pos, name string) {
		w.Run(func(r *world.Region) { w.Set(t, r, pos, name, nil) })
	}
	// The arrow flies at y -1 just under x 4 from z 5, ending its ticks near z 7, 9 and 11;
	// the golem stands clear at z 11.
	row := func(name string) {
		for x := 3; x <= 4; x++ {
			for z := 6; z <= 7; z++ {
				place(cube.Pos{x, -1, z}, name)
			}
		}
	}
	row(blockname.Fire)
	r, _ := bowShotAt(t, w, entityname.IronGolem, bow, 6)
	if r.lost <= 0 || r.fire <= 0 {
		t.Errorf("arrow through fire: golem lost %v, fire %d", r.lost, r.fire)
	}
	row(blockname.Water)
	r, _ = bowShotAt(t, w, entityname.IronGolem, bow.WithEnchant(w.EnchantID(t, enchantname.Flame), 1), 6)
	if r.lost <= 0 || r.fire != 0 {
		t.Errorf("Flame arrow through water: golem lost %v, fire %d", r.lost, r.fire)
	}
	row(blockname.Air)
	// A Flame arrow lights the unlit campfires it flies through.
	for x := 3; x <= 4; x++ {
		for z := 6; z <= 7; z++ {
			w.Run(func(r *world.Region) {
				w.Set(t, r, cube.Pos{x, -1, z}, blockname.Campfire, map[string]any{statename.Extinguished: uint8(1)})
			})
		}
	}
	bowShotAt(t, w, entityname.IronGolem, bow.WithEnchant(w.EnchantID(t, enchantname.Flame), 1), 6)
	lit := 0
	w.Run(func(r *world.Region) {
		for x := 3; x <= 4; x++ {
			for z := 6; z <= 7; z++ {
				b, _ := r.Block(cube.Pos{x, -1, z}, 0)
				if v, _ := w.Blocks.States(b)[statename.Extinguished].(uint8); v == 0 {
					lit++
				}
			}
		}
	})
	if lit == 0 {
		t.Error("Flame arrow through unlit campfires lit none")
	}
	row(blockname.Air)
	// The cow spawns at x 5.5 and floats in the water. It bobs out of it for some ticks and can
	// be lit then, so it is hit in a tick it is in.
	for x := 4; x <= 7; x++ {
		for z := 4; z <= 6; z++ {
			place(cube.Pos{x, -1, z}, blockname.Water)
		}
	}
	m := meleeHitWhen(t, w, entityname.Cow, player.ItemStack{Name: itemname.IronSword, Count: 1}.WithEnchant(player.EnchantFireAspect, 2), (*player.Mob).Wet)
	if m.lost <= 0 || m.fire != 0 {
		t.Errorf("Fire Aspect on a cow in water: lost %v, fire %d", m.lost, m.fire)
	}
}
