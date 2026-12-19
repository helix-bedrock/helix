package player

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/game/direction"
	"github.com/helix-bedrock/helix/mob"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// A mob's weapon as BDS uses it when the mob hits: the damage is in meleeDamage; this file
// has the rest of BDS's mob attack. The held item's Knockback adds one flat push at any
// level, and its after-attack enchantments (Fire Aspect, Bane of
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

// afterAttack runs the held item's after-attack enchantments on target. As BDS, the mob
// runs them before the hurt, so they act even on a hit the target then refuses.
func (o *Mob) afterAttack(target Living) {
	o.heldEnchants(func(e *Enchantment, level int16) {
		if e.AfterAttack != nil {
			e.AfterAttack(target, level)
		}
	})
}

// knockbackExtra is the extra push of the mob's hit, in units of the extra-knockback tuning:
// 1 when its weapon has Knockback at any level, as BDS's mob hit gives one flat push (0.4)
// whatever the level and with no sprint bonus, else 0. A mob that pushes this way loses 40%
// of its own level speed, as BDS's.
func (o *Mob) knockbackExtra() float32 {
	var level int16
	o.heldEnchants(func(e *Enchantment, l int16) {
		if e.Knockback {
			level = l
		}
	})
	if level <= 0 {
		return 0
	}
	v := o.m.Velocity()
	o.m.SetVelocity(behavior.Vec3{X: v.X * mobKnockbackKeep, Y: v.Y, Z: v.Z * mobKnockbackKeep})
	return 1
}

// mobKnockbackKeep is the share of its level speed a mob keeps after a Knockback push.
const mobKnockbackKeep = 0.6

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

// hitPush is the first push of a mob's hit: the power away from the mob, the vertical cap and
// the share of the old velocity kept.
type hitPush struct {
	push, lift, liftCap, retain float32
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
	h := hitPush{push: k.HorizontalPower, lift: k.VerticalPower, liftCap: k.VerticalVelocityCap, retain: min(max(k.SlowdownScale, 0), 1)}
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
