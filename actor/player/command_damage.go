package player

import (
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/world"
)

// DamageCauseNamed is the damage cause with BDS's name for it, such as entity_attack.
func DamageCauseNamed(name string) (DamageCause, bool) {
	c, ok := mob.DamageCauseNamed(name)
	return DamageCause(c), ok //nolint:gosec // a cause's number is small
}

// DamageTarget hurts a command's target as /damage does, by the entity by (nil for none), and
// reports whether BDS counts it as hurt: a target the cause can hurt counts even when its
// resistance or its hurt time leaves nothing of the damage, and no damage at all always
// counts. An attacker on another region hurts without a push. Runs: the target's region.
func DamageTarget(t command.Target, amount float32, cause DamageCause, by command.Target) bool {
	hurt := false
	switch t := t.(type) {
	case *Player:
		hurt = t.commandHurt(amount, cause, by)
	case EntityTarget:
		if r := t.e.Region(); r != nil {
			hurt = hurtEntity(r, t.e, amount, cause, by)
		}
	}
	return hurt || amount == 0
}

// attackerOn is the player or mob behind a command's damage, nil for both when it is another
// kind of entity or not on the region r.
func attackerOn(r *world.Region, by command.Target) (*Player, *Mob) {
	switch by := by.(type) {
	case *Player:
		if by.State().Region == r {
			return by, nil
		}
	case EntityTarget:
		if by.e == nil {
			return nil, nil
		}
		if m, ok := by.e.Owner().(*Mob); ok && by.e.Region() == r {
			return nil, m
		}
	}
	return nil, nil
}

// commandHurt is /damage on a player.
func (p *Player) commandHurt(amount float32, cause DamageCause, by command.Target) bool {
	if p.entity == nil || p.dead() || p.abilities.Flag(AbilityInvulnerable) || p.s.spares(cause) {
		return false
	}
	if _, ok := by.(*Player); ok && !p.s.rules().PVP && cause != DamageSelfDestruct {
		return false
	}
	if _, ok := p.Effect(EffectFireResistance); ok && fireCause(cause) {
		return false
	}
	r := p.entity.Region()
	if r == nil {
		return false
	}
	attacker, m := attackerOn(r, by)
	if m != nil {
		m.hitPlayerCause(r, p, amount, cause, true)
		return true
	}
	p.TakeDamage(amount, DamageSource{Cause: cause, Attacker: attacker, Knockback: attacker != nil})
	return true
}

// hurtEntity is /damage on an entity other than a player: mobs, vehicles and what one hit
// breaks. Orbs, arrows and lit TNT take none.
func hurtEntity(r *world.Region, e *world.Entity, amount float32, cause DamageCause, by command.Target) bool {
	attacker, m := attackerOn(r, by)
	switch o := e.Owner().(type) {
	case *Mob:
		return o.commandHurt(r, amount, cause, attacker, m)
	case *Boat:
		o.Hurt(r, amount, attacker)
	case *Minecart:
		o.Hurt(r, amount, attacker)
	case *EndCrystal:
		o.Hurt(amount, attacker) // even no damage sets it off
	case *ItemActor:
		// As on BDS it is hurt, and the command says that it failed.
		o.loseHealth(e, amount)
		return false
	case *Painting:
		return o.Hurt(r, attacker)
	case *Cushion:
		return o.Hurt(r, attacker)
	default:
		return false
	}
	return true
}

// commandHurt is /damage on a mob, by a player, a mob or neither.
func (m *Mob) commandHurt(r *world.Region, amount float32, cause DamageCause, player *Player, attacker *Mob) bool {
	if m.Dead() {
		return false
	}
	recent := false
	if m.stand == nil {
		if fireCause(cause) {
			if _, ok := m.m.Effects().Amplifier(EffectFireResistance); ok || m.FireImmune() {
				return false
			}
		}
		recent = m.m.InHurtTime() && !m.isDragon()
	}
	switch attacker {
	case nil:
		return m.hurt(amount, player, cause) > 0 || recent
	case m:
		return m.hurtBy(amount, m.m.ID(), cause) > 0 || recent
	}
	return attacker.hitMobCause(r, m, amount, cause, true) || recent
}
