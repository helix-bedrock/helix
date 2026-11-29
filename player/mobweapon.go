package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/direction"
	"github.com/helix-bedrock/helix/mob"
	"github.com/helix-bedrock/protocol/packet"
)

// A mob's weapon as BDS uses it when the mob hits: the damage is in meleeDamage; this file
// has the rest of BDS's mob attack. The held item's Knockback adds 1.15 per level to the
// push (1 more while sprinting), and its after-attack enchantments (Fire Aspect, Bane of
// Arthropods) act on the target. BDS runs those on a copy of the item, so the weapon does
// not wear.

// heldEnchants calls fn with each enchantment on the mob's main hand item.
func (o *Mob) heldEnchants(fn func(e *Enchantment, level int16)) {
	held := o.items.stacks[mob.EquipMainhand]
	if held.Empty() || o.s.game == nil {
		return
	}
	enchantLevels(held, func(id, level int16) {
		if e, ok := o.s.game.enchant(id); ok {
			fn(e, level)
		}
	})
}

// afterAttack runs the held item's after-attack enchantments on target, after a hit that
// hurt it.
func (o *Mob) afterAttack(target Living) {
	o.heldEnchants(func(e *Enchantment, level int16) {
		if e.AfterAttack != nil {
			e.AfterAttack(target, level)
		}
	})
}

// knockbackExtra is the extra push of the mob's hit: its weapon's Knockback level, plus
// sprinting.
func (o *Mob) knockbackExtra() float32 {
	var level int16
	o.heldEnchants(func(e *Enchantment, l int16) {
		if e.Knockback {
			level = l
		}
	})
	v := float32(level) * o.s.Tuning(TuneKnockbackPerLevel)
	if o.m.Flag(behavior.FlagSprinting) {
		v += o.s.Tuning(TuneKnockbackSprint)
	}
	return v
}

// pushExtra is the extra knockback of a hit on the mob: extra along the attacker's yaw (in
// degrees), on top of the push away it already took, as a player's extra knockback.
func (o *Mob) pushExtra(yaw, extra float32) {
	if extra <= 0 || o.entity == nil || o.Dead() {
		return
	}
	s, u := o.s, direction.Units(yaw)
	v := knockbackOf(mglVec(o.m.Body().Vel), -direction.Sin(u), direction.Cos(u),
		extra*s.Tuning(TuneKnockbackExtraPush), extra*s.Tuning(TuneKnockbackExtraLift),
		s.Tuning(TuneKnockbackRetain), s.Tuning(TuneKnockbackLiftScale), s.Tuning(TuneKnockbackCap))
	o.m.Knock(vec(v))
	o.entity.Send(&packet.SetActorMotion{EntityRuntimeID: o.entity.RuntimeID(), Velocity: v, Tick: o.entity.Tick()})
}

// pushPlayerExtra is the extra knockback of the mob's hit on p, along the mob's yaw, with
// resist the player's knockback resistance share. It returns p's new velocity.
func (o *Mob) pushPlayerExtra(p *Player, vel mgl32.Vec3, resist float32) mgl32.Vec3 {
	extra := o.knockbackExtra()
	if extra <= 0 {
		return vel
	}
	u := direction.Units(o.yawOf())
	return p.knockbackStep(vel, -direction.Sin(u), direction.Cos(u), extra*p.Tuning(TuneKnockbackExtraPush)*resist, extra*p.Tuning(TuneKnockbackExtraLift)*resist)
}

// yawOf is the mob's body yaw in degrees.
func (o *Mob) yawOf() float32 {
	_, yaw, _, _ := o.m.Rotation()
	return yaw
}
