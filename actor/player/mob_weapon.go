package player

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/game/direction"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// A mob's weapon as BDS uses it when the mob hits: the damage is in meleeDamage; this file
// has the rest of BDS's mob attack. The held item's Knockback pushes the target before the
// hurt (weaponKnockback), and its after-attack enchantments (Fire Aspect, Bane of
// Arthropods) act on the target. BDS runs those on a copy of the item, so the weapon does
// not wear.

// heldEnchants calls fn with each enchantment on the mob's main hand item.
func (o *Mob) heldEnchants(fn func(e *Enchantment, level int16)) {
	held := o.items.stacks[mob.EquipMainhand]
	if held.Empty() || o.s.game == nil {
		return
	}
	held.EachEnchant(func(id, level int16) {
		if e, ok := o.s.game.enchant(id); ok {
			fn(e, level)
		}
	})
}

// afterAttack runs the held item's after-attack enchantments on target. As BDS, the mob
// runs them before the hurt, so they act even on a hit the target then refuses.
func (o *Mob) afterAttack(target Living) {
	o.heldEnchants(func(e *Enchantment, level int16) {
		if e.AfterAttack != nil {
			e.AfterAttack(target, level)
		}
	})
}

// pushExtra is the extra knockback of a hit on the mob: extra along the attacker's yaw (in
// degrees), on top of the push away it already took, as a player's extra knockback, less what the
// mob resists: on BDS 1.26.70 Knockback II does not move an iron golem.
func (o *Mob) pushExtra(yaw, extra float32) {
	if extra <= 0 || o.entity == nil || o.Dead() {
		return
	}
	left, ok := o.knockbackLeft()
	if !ok {
		return
	}
	extra *= left
	s, u := o.s, direction.Units(yaw)
	v := knockbackOf(mglVec(o.m.Body().Vel), -direction.Sin(u), direction.Cos(u),
		extra*s.Tuning(TuneKnockbackExtraPush), extra*s.Tuning(TuneKnockbackExtraLift),
		s.Tuning(TuneKnockbackRetain), s.Tuning(TuneKnockbackLiftScale), s.Tuning(TuneKnockbackCap))
	o.m.Knock(vec(v))
	o.entity.Send(&packet.SetActorMotion{EntityRuntimeID: o.entity.RuntimeID(), Velocity: v, Tick: o.entity.Tick()})
}

// weaponKnockback is BDS's push from the Knockback on the mob's weapon, level L, which
// the mob's melee hit runs before the hurt, so it lands even on a refused hit: along the
// mob's yaw, a target whose knockback resistance r is under 1 keeps half its velocity and
// gains (1-r) x L x 0.4 level and (1-r) x L x 0.1 up, its upward speed then capped at 0.4;
// a player is sent its new motion. The mob then keeps 60% of its own level speed.
func (o *Mob) weaponKnockback(target Living) {
	var level int16
	o.heldEnchants(func(e *Enchantment, l int16) {
		if e.Knockback {
			level = l
		}
	})
	if level <= 0 {
		return
	}
	defer func() {
		v := o.m.Velocity()
		o.m.SetVelocity(behavior.Vec3{X: v.X * mobKnockbackKeep, Y: v.Y, Z: v.Z * mobKnockbackKeep})
	}()
	u := direction.Units(o.yawOf())
	push := func(vel mgl32.Vec3, resist, push, lift float32) mgl32.Vec3 {
		k := max(1-resist, 0) * float32(level)
		vel = vel.Mul(weaponKnockbackKeep).Add(mgl32.Vec3{-direction.Sin(u) * k * push, k * lift, direction.Cos(u) * k * push})
		vel[1] = min(vel[1], weaponKnockbackCap)
		return vel
	}
	switch t := target.(type) {
	case *Player:
		resist := t.attributes.get(attrKnockbackResistance)
		if resist >= 1 || t.entity == nil {
			return
		}
		t.move.velocity = push(t.move.velocity, resist, t.Tuning(TuneKnockbackExtraPush), t.Tuning(TuneKnockbackExtraLift))
		t.send(&packet.SetActorMotion{EntityRuntimeID: t.runtimeID, Velocity: t.move.velocity, Tick: t.entity.Tick()})
		t.flush()
	case *Mob:
		resist := t.m.KnockbackResistance()
		if resist >= 1 || t.Dead() {
			return
		}
		v := push(mglVec(t.m.Velocity()), resist, o.s.Tuning(TuneKnockbackExtraPush), o.s.Tuning(TuneKnockbackExtraLift))
		t.m.Knock(vec(v))
	}
}

const (
	// mobKnockbackKeep is the share of its level speed a mob keeps after its Knockback hit.
	mobKnockbackKeep = 0.6
	// weaponKnockbackKeep is the share of its velocity the target of a mob's Knockback
	// weapon keeps before the push is added.
	weaponKnockbackKeep = 0.5
	// weaponKnockbackCap is the most upward speed a mob's Knockback weapon leaves.
	weaponKnockbackCap = 0.4
)

// yawOf is the mob's body yaw in degrees.
func (o *Mob) yawOf() float32 {
	_, yaw, _, _ := o.m.Rotation()
	return yaw
}

// hitPush is the first push of a mob's hit: the power away from the mob, the vertical cap and
// the share of the old velocity kept.
type hitPush struct {
	push, lift, liftCap, retain float32
}

// presetPush is the push a preset of apply_knockback_rules gives.
func presetPush(k state.KnockbackPreset) hitPush {
	return hitPush{push: k.HorizontalPower, lift: k.VerticalPower, liftCap: k.VerticalVelocityCap, retain: min(max(k.SlowdownScale, 0), 1)}
}

// hitKnockback is the first push of the mob's hit on target, whose box runs from feet up by
// height, with dealt the damage taken: its apply_knockback_rules preset (the drowned pulls a
// swimmer down), or def without one. As BDS, a preset with check_if_target_is_immersed_in_water
// is used only while the target's feet and head are both in a block that is not air, and
// scale_with_damage multiplies the power by the square root of the damage, at least 1.
//
// Not done: the hit_direction mode and the extra knockback approaches (only the player's
// rules for the sulfur cube use them).
func (o *Mob) hitKnockback(r *world.Region, target behavior.ID, feet mgl32.Vec3, height, dealt float32, def hitPush) hitPush {
	k, ok := o.m.KnockbackPreset(target)
	if !ok || k.CheckImmersed && !o.s.immersed(r, feet, height) {
		return def
	}
	h := presetPush(k)
	if k.ScaleWithDamage {
		f := max(float32(math.Sqrt(float64(max(dealt, 0)))), 1)
		h.push, h.lift = h.push*f, h.lift*f
	}
	return h
}

// immersed is BDS's test for check_if_target_is_immersed_in_water: the blocks at the bottom
// and the top of the box are both not air (water, or anything solid).
func (s *Host) immersed(r *world.Region, feet mgl32.Vec3, height float32) bool {
	air := s.reg.Blocks.Air()
	for _, y := range [...]float32{feet[1], feet[1] + height} {
		b, ok := r.Block(cube.Pos{itemFloor(feet[0]), itemFloor(y), itemFloor(feet[2])}, 0)
		if !ok || b == air {
			return false
		}
	}
	return true
}

// witchSpellChance is the chance each tick that a witch shows its spell particles, matching
// BDS's witch tick (ActorEvent 24, which the client draws as witchspell particles).
const witchSpellChance = 0.00075

// tickWitch is the witch's own tick: now and then its spell particles.
func (m *Mob) tickWitch() {
	if m.m.Type() != entityname.Witch || m.entity == nil {
		return
	}
	if (mobRand{}).Float32() < witchSpellChance {
		m.actorEvent(packet.ActorEventWitchHatMagic)
	}
}

// actorEvent sends an ActorEvent with data 0 from the mob to those who see it.
func (m *Mob) actorEvent(event uint8) {
	if m.entity == nil || m.entity.Region() == nil {
		return
	}
	m.entity.Send(&packet.ActorEvent{EntityRuntimeID: m.entity.RuntimeID(), EventType: event})
}
