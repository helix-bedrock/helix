package player

import (
	"math"
	"testing"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/game/effect"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// TestHurtLandsWithoutDamage hits mobs whose Resistance takes everything away: the hit lands all
// the same, but for a fall.
func TestHurtLandsWithoutDamage(t *testing.T) {
	t.Parallel()
	p, d := meleeScene(t)
	o := spawnSettled(t, p, d, entityname.Cow)
	runIn(t, d, func(*world.Region) {
		o.giveEffect(effect.Instance{ID: EffectResistance, Amplifier: 255, Duration: 1000})
		for _, c := range []struct {
			cause DamageCause
			lands bool
		}{{DamageFall, false}, {causeStalagmite, false}, {DamageSuffocation, false}, {DamageContact, true}} {
			dealt, landed := o.hurtBy(2, behavior.NoID, c.cause)
			if dealt != 0 || landed != c.lands {
				t.Errorf("cause %v: dealt %v, landed %v, want %v", c.cause, dealt, landed, c.lands)
			}
		}
	})
}

// TestBareArmour hits a zombie that wears nothing: it has armour of its own, a cow has none.
func TestBareArmour(t *testing.T) {
	t.Parallel()
	p, d := meleeScene(t)
	for typ, want := range map[string]float32{entityname.Zombie: 1.92, entityname.Husk: 1.92, entityname.Cow: 2} {
		o := spawnSettled(t, p, d, typ)
		runIn(t, d, func(*world.Region) {
			if got := o.armourShare(2, DamageContact); math.Abs(float64(got-want)) > 1e-5 {
				t.Errorf("%s takes %v of 2, want %v", typ, got, want)
			}
		})
	}
}

// TestMobHarmPushes lets a witch's harming reach a cow: it is pushed away from the witch.
func TestMobHarmPushes(t *testing.T) {
	t.Parallel()
	p, d := meleeScene(t)
	cow, witch := spawnSettled(t, p, d, entityname.Cow), spawnSettled(t, p, d, entityname.Witch)
	runIn(t, d, func(*world.Region) {
		cow.takeInstant(EffectInstantDamage, 0, 1, DamageSource{By: witch})
		if v := cow.m.Body().Vel; v.Y <= 0 {
			t.Errorf("the cow moves at %v", v)
		}
	})
}

// TestSuffocates puts a block around a creeper's head, which has no small young: it is hurt.
func TestSuffocates(t *testing.T) {
	t.Parallel()
	p, d := meleeScene(t)
	o := spawnSettled(t, p, d, entityname.Creeper)
	full := o.m.HealthValue()
	runIn(t, d, func(r *world.Region) {
		at := world.BlockAt(o.entity.Position()).Side(cube.FaceUp)
		for x := -1; x <= 1; x++ {
			for z := -1; z <= 1; z++ {
				setNamed(t, p, r, cube.Pos{at[0] + x, at[1], at[2] + z}, blockname.Stone, nil)
			}
		}
	})
	waitRegion(t, d, func(*world.Region) bool { return o.m.HealthValue() <= full-mob.WallDamage })
}

// TestPlayerHurtLandsWithoutDamage hits a player for nothing: the hit lands, but for a fall.
func TestPlayerHurtLandsWithoutDamage(t *testing.T) {
	t.Parallel()
	p, d := meleeScene(t)
	runIn(t, d, func(*world.Region) {
		hit := func(c DamageCause) bool { return p.s.game.sys.TakeHit(NewHit(p, 0, DamageSource{Cause: c})) }
		if hit(DamageFall) || !hit(DamageEntityAttack) {
			t.Error("a fall for nothing landed, or a hit for nothing did not")
		}
	})
}
