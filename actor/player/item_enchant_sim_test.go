package player

import (
	"math/rand/v2"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/block/attach"
	"github.com/helix-bedrock/helix/block/fire"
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
	var res meleeResult
	var before float32
	runIn(t, d, func(*world.Region) {
		p.inventory.main[p.inventory.held] = held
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
	t.Parallel()
	p, d := meleeScene(t)
	freeze(d)
	sword := ItemStack{Name: "minecraft:iron_sword", Count: 1}
	// An iron sword does 7. Melee enchantments add their sum floored: Sharpness V 6.25 to 6,
	// Smite V 12.5 to 12 on the undead only, Bane I 2.5 to 2 on arthropods only. A zombie's
	// 2 armour points take a little off, and the health lost is whole.
	for _, c := range []struct {
		name, mob string
		item      ItemStack
		lost      float32
		fireMin   int32
		slowMin   int32
		slowMax   int32
		// push is the least push, 0 for none at all.
		push float32
	}{
		{"plain golem", "minecraft:iron_golem", sword, 7, 0, 0, 0, 0},
		{"Sharpness V golem", "minecraft:iron_golem", sword.WithEnchant(EnchantSharpness, 5), 13, 0, 0, 0, 0},
		{"Smite V golem", "minecraft:iron_golem", sword.WithEnchant(EnchantSmite, 5), 7, 0, 0, 0, 0},
		{"plain zombie", "minecraft:zombie", sword, 6, 0, 0, 0, 0.3},
		{"Smite V zombie", "minecraft:zombie", sword.WithEnchant(EnchantSmite, 5), 18, 0, 0, 0, 0.3},
		// Slowness for 20 ticks plus under 10 a level; a tick has passed when it is read.
		{"Bane I spider", "minecraft:spider", sword.WithEnchant(EnchantBane, 1), 9, 0, 19, 29, 0.3},
		// 4 seconds a level.
		{"Fire Aspect II cow", "minecraft:cow", sword.WithEnchant(enchantFireAspect, 2), 7, 159, 0, 0, 0.3},
		// The push of 0.4, plus 0.4 a level.
		{"Knockback II cow", "minecraft:cow", sword.WithEnchant(EnchantKnockback, 2), 7, 0, 0, 0, 0.9},
		// An iron golem resists every push: measured on BDS 1.26.70 with a plain hit's 0.4 and with this one.
		{"Knockback II golem", "minecraft:iron_golem", sword.WithEnchant(EnchantKnockback, 2), 7, 0, 0, 0, 0},
	} {
		r := meleeHit(t, p, d, c.mob, c.item)
		ok := r.lost == c.lost && r.fire >= c.fireMin && r.slow >= c.slowMin && r.slow <= c.slowMax && (c.push == 0 && r.speed == 0 || c.push > 0 && r.speed > c.push)
		if c.fireMin == 0 && c.mob == "minecraft:cow" && r.fire != 0 {
			ok = false
		}
		if !ok {
			t.Errorf("%s: lost %v, fire %d, slowness %d, push %.3f", c.name, r.lost, r.fire, r.slow, r.speed)
		}
	}
}

// bowDraw is how many ticks the bow is drawn: a part draw, so no critical, and one that keeps
// the damage before it is rounded up well between two whole numbers. The arrow's speed is a
// little random; after 15 ticks one shot in a few hundred did a point less.
const bowDraw = 13

// bowShot spawns typ 4 blocks in front of the player (who looks along +z), shoots it
// with bow at full draw, and reads what the arrow did once it landed.
func bowShot(t *testing.T, p *Player, d *world.Dimension, typ string, bow ItemStack) (meleeResult, int) {
	return bowShotAt(t, p, d, typ, bow, 4)
}

// bowShotAt is bowShot with the mob dist blocks away.
func bowShotAt(t *testing.T, p *Player, d *world.Dimension, typ string, bow ItemStack, dist float32) (meleeResult, int) {
	t.Helper()
	var o *Mob
	var ok bool
	at := p.entity.Position()
	event := ""
	if typ == entityname.Pig {
		event = "minecraft:spawn_adult" // one in twenty is a baby, which the shot passes over
	}
	onRegion(d, func(*world.Region) {
		o, ok = p.s.SpawnMobEvent(d, typ, at.Add(mgl32.Vec3{0, 0, dist}), 0, event)
	})
	if !ok {
		t.Fatalf("no %s", typ)
	}
	n := 0
	waitRegion(t, d, func(*world.Region) bool { n++; return n > 3 })
	var before float32
	runIn(t, d, func(*world.Region) {
		p.inventory.main[p.inventory.held] = bow
		p.inventory.main[p.inventory.held+1] = ItemStack{Name: "minecraft:arrow", Count: 10}
		o.m.SetPersistent()
		before = o.m.HealthValue()
		p.releaseBow(bow, bowDraw)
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
	var arrows int
	onRegion(d, func(*world.Region) {
		arrows = int(p.inventory.main[p.inventory.held+1].Count)
		o.remove(o.entity)
	})
	return res, arrows
}

// TestBowEnchantments shoots mobs with enchanted bows.
func TestBowEnchantments(t *testing.T) {
	t.Parallel()
	p, d := meleeScene(t)
	freeze(d)
	bow := ItemStack{Name: "minecraft:bow", Count: 1}
	// A part draw (no critical) does 4 here; Power multiplies by 1.25 + 0.25 a level before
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
		{"plain", bow, 4, false, 9, 0},
		{"Power V", bow.WithEnchant(enchantPower, 5), 9, false, 9, 0},
		{"Punch II", bow.WithEnchant(enchantPunch, 2), 4, false, 9, 0.7},
		{"Flame", bow.WithEnchant(enchantFlame, 1), 4, true, 9, 0},
		{"Infinity", bow.WithEnchant(enchantInfinity, 1), 4, false, 10, 0},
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
	t.Parallel()
	p, d := meleeScene(t)
	var o *Mob
	onRegion(d, func(*world.Region) {
		o, _ = p.s.SpawnMobEvent(d, "minecraft:zombie", p.entity.Position().Add(mgl32.Vec3{1.5, 0, 0}), 0, "")
	})
	n := 0
	waitRegion(t, d, func(*world.Region) bool { n++; return n > 3 })
	p.s.difficulty.Store(2)
	runIn(t, d, func(*world.Region) {
		p.rng = rand.New(rand.NewPCG(1, 2))
		p.inventory.armor[armorChest] = ItemStack{Name: "minecraft:iron_chestplate", Count: 1}.WithEnchant(EnchantThorns, 12)
		before := o.m.HealthValue()
		// Thorns from level 11 always strikes, for level - 10: 2, less the zombie's armour.
		hurt := p.s.game.sys.Hurt(p, 4, DamageSource{Cause: DamageEntityAttack, By: o, Mob: o.m.Type()})
		if lost := before - o.m.HealthValue(); !hurt || lost < 1 {
			t.Errorf("player hurt %v, zombie lost %v", hurt, lost)
		}
	})
}

// crossbowLoad holds the use on a crossbow until it loads by itself, and reports after how
// many ticks it loaded and whether the use stopped then.
func crossbowLoad(t *testing.T, p *Player, d *world.Dimension, bow ItemStack) (ticks int, stopped bool) {
	t.Helper()
	runIn(t, d, func(*world.Region) {
		p.inventory.main[p.inventory.held] = bow
		p.inventory.main[p.inventory.held+1] = ItemStack{Name: "minecraft:arrow", Count: 10}
		p.useCrossbow(p.inventory.Held())
		for ticks = 1; ticks <= 40; ticks++ {
			p.tickUsing()
			if !crossbowCharged(p.inventory.Held()).Empty() {
				break
			}
		}
		stopped = !p.using.active
	})
	return ticks, stopped
}

// TestCrossbowEnchantments loads crossbows while holding the button: each loads by itself
// after 25 ticks less 5 a Quick Charge level and stays loaded while the button is held;
// a new press shoots, Multishot three arrows, Piercing through a line of mobs.
func TestCrossbowEnchantments(t *testing.T) {
	t.Parallel()
	p, d := meleeScene(t)
	bow := ItemStack{Name: "minecraft:crossbow", Count: 1}
	for _, c := range []struct {
		name  string
		item  ItemStack
		ticks int
	}{
		{"plain", bow, 25},
		{"Quick Charge I", bow.WithEnchant(enchantQuickCharge, 1), 20},
		{"Quick Charge III", bow.WithEnchant(enchantQuickCharge, 3), 10},
	} {
		ticks, stopped := crossbowLoad(t, p, d, c.item)
		if ticks != c.ticks || !stopped {
			t.Errorf("%s: loaded after %d ticks (want %d), use stopped %v", c.name, ticks, c.ticks, stopped)
		}
	}
	// The held button's repeated use does not shoot; a new press does.
	runIn(t, d, func(*world.Region) {
		p.useRepeat = true
		p.useCrossbow(p.inventory.Held())
		p.useRepeat = false
		if crossbowCharged(p.inventory.Held()).Empty() {
			t.Error("holding the button shot the loaded crossbow")
		}
	})
	count := func() (n int) {
		onRegion(d, func(r *world.Region) {
			for _, e := range r.AppendEntities(nil) {
				if a, ok := e.Owner().(*Projectile); ok && !a.gone && a.owner == p && a.spec.ID == nameArrow {
					n++
				}
			}
		})
		return n
	}
	before := count()
	runIn(t, d, func(*world.Region) { p.useCrossbow(p.inventory.Held()) })
	if n := count() - before; n != 1 || !crossbowCharged(p.inventory.Held()).Empty() {
		t.Errorf("a press shot %d arrows", n)
	}
	crossbowLoad(t, p, d, bow.WithEnchant(enchantMultishot, 1))
	before = count()
	runIn(t, d, func(*world.Region) { p.useCrossbow(p.inventory.Held()) })
	if n := count() - before; n != 3 {
		t.Errorf("Multishot shot %d arrows", n)
	}
	// Piercing II flies through two mobs into the third: all three are hurt.
	var line []*Mob
	at := p.entity.Position()
	onRegion(d, func(*world.Region) {
		for i := range 3 {
			if o, ok := p.s.SpawnMobEvent(d, "minecraft:iron_golem", at.Add(mgl32.Vec3{0, 0, float32(3 + 3*i)}), 0, ""); ok {
				line = append(line, o)
			}
		}
	})
	n := 0
	waitRegion(t, d, func(*world.Region) bool { n++; return n > 3 })
	crossbowLoad(t, p, d, bow.WithEnchant(enchantPiercing, 2))
	runIn(t, d, func(*world.Region) { p.useCrossbow(p.inventory.Held()) })
	n = 0
	hurt := 0
	waitRegion(t, d, func(*world.Region) bool {
		n++
		hurt = 0
		for _, o := range line {
			if o.m.HealthValue() < o.m.MaxHealth() {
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
	p, d := meleeScene(t)
	mace := ItemStack{Name: "minecraft:mace", Count: 1}
	hit := func(item ItemStack, fall float32) (lost, up float32) {
		var o *Mob
		onRegion(d, func(*world.Region) {
			o, _ = p.s.SpawnMobEvent(d, "minecraft:iron_golem", p.entity.Position().Add(mgl32.Vec3{1.5, 0, 0}), 0, "")
		})
		n := 0
		waitRegion(t, d, func(*world.Region) bool { n++; return n > 3 })
		runIn(t, d, func(*world.Region) {
			p.inventory.main[p.inventory.held] = item
			p.SetVelocity(mgl32.Vec3{})
			p.move.fall = fall
			before := o.m.HealthValue()
			p.attackMob(o)
			lost = before - o.m.HealthValue()
			up = p.Velocity()[1]
		})
		onRegion(d, func(*world.Region) { o.remove(o.entity) })
		return lost, up
	}
	base, _ := hit(mace, 0)
	smash, _ := hit(mace, 4)
	dense, _ := hit(mace.WithEnchant(EnchantDensity, 5), 4)
	_, up := hit(mace.WithEnchant(enchantWindBurst, 1), 4)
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
	p, d := meleeScene(t)
	bow := ItemStack{Name: "minecraft:bow", Count: 1}
	place := func(pos cube.Pos, name string) {
		onRegion(d, func(r *world.Region) { setNamed(t, p, r, pos, name, nil) })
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
	row("minecraft:fire")
	r, _ := bowShotAt(t, p, d, "minecraft:iron_golem", bow, 6)
	if r.lost <= 0 || r.fire <= 0 {
		t.Errorf("arrow through fire: golem lost %v, fire %d", r.lost, r.fire)
	}
	row("minecraft:water")
	r, _ = bowShotAt(t, p, d, "minecraft:iron_golem", bow.WithEnchant(enchantFlame, 1), 6)
	if r.lost <= 0 || r.fire != 0 {
		t.Errorf("Flame arrow through water: golem lost %v, fire %d", r.lost, r.fire)
	}
	row("minecraft:air")
	// A Flame arrow lights the unlit campfires it flies through.
	support, err := attach.New(p.s.reg.Blocks)
	if err != nil {
		t.Fatal(err)
	}
	p.s.fire = fire.NewTicker(p.s.reg, support, fire.Rules{}, nil, nil)
	for x := 3; x <= 4; x++ {
		for z := 6; z <= 7; z++ {
			onRegion(d, func(r *world.Region) {
				setNamed(t, p, r, cube.Pos{x, -1, z}, "minecraft:campfire", map[string]any{statename.Extinguished: uint8(1)})
			})
		}
	}
	bowShotAt(t, p, d, "minecraft:iron_golem", bow.WithEnchant(enchantFlame, 1), 6)
	lit := 0
	onRegion(d, func(r *world.Region) {
		for x := 3; x <= 4; x++ {
			for z := 6; z <= 7; z++ {
				b, _ := r.Block(cube.Pos{x, -1, z}, 0)
				if v, _ := p.s.reg.Blocks.States(b)[statename.Extinguished].(uint8); v == 0 {
					lit++
				}
			}
		}
	})
	if lit == 0 {
		t.Error("Flame arrow through unlit campfires lit none")
	}
	row("minecraft:air")
	// The cow spawns at x 5.5 and stands at y -1.
	for x := 4; x <= 7; x++ {
		for z := 4; z <= 6; z++ {
			place(cube.Pos{x, -1, z}, "minecraft:water")
		}
	}
	m := meleeHit(t, p, d, "minecraft:cow", ItemStack{Name: "minecraft:iron_sword", Count: 1}.WithEnchant(enchantFireAspect, 2))
	if m.lost <= 0 || m.fire != 0 {
		t.Errorf("Fire Aspect on a cow in water: lost %v, fire %d", m.lost, m.fire)
	}
}
