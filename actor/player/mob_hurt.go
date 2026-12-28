package player

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/actor/mob/golem"
	"github.com/helix-bedrock/helix/block/shape"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// hurt takes damage from an attacker (nil for none), shows the hurt or death and pushes
// the mob away from the attacker. It reports whether the hit landed.
func (m *Mob) hurt(amount float32, by *Player, cause DamageCause) bool {
	return m.hurtPushed(amount, by, cause, true)
}

// hurtPushed is hurt, with the push only if push is set.
func (m *Mob) hurtPushed(amount float32, by *Player, cause DamageCause, push bool) bool {
	if m.entity == nil {
		// Not in the world yet: a plugin holding a mob its MobSpawnEvent was about.
		return false
	}
	r := m.entity.Region()
	if r == nil || m.gone {
		return false
	}
	if m.stand != nil {
		return m.standHurt(by, cause)
	}
	id := behavior.NoID
	if by != nil && by.entity != nil {
		id = behavior.ID(by.entity.UniqueID())
		m.lastPlayer = by
	}
	returned := m.fireballReturned(by)
	if returned {
		amount = returnedFireballDamage
	}
	m.joinBossParty(by)
	if id != behavior.NoID && !by.inRegion(r) {
		m.m.SetFarPlayer(id)
		defer m.m.SetFarPlayer(behavior.NoID)
	}
	_, landed := m.hurtBy(amount, id, cause)
	if returned {
		by.runFrom(r, func(by *Player) { by.awardAchievement(protocol.AchievementReturnToSender) })
	}
	if !landed {
		return false
	}
	if m.sniped(r, by, cause) {
		by.runFrom(r, func(by *Player) { by.awardAchievement(protocol.AchievementSniperDuel) })
	}
	if m.iceBalled(r, by) {
		by.runFrom(r, func(by *Player) { by.awardAchievement(protocol.AchievementWhatGoesAroundComesAround) })
	}
	if by != nil {
		id := m.m.ID()
		by.runFrom(r, func(by *Player) { by.hurtMob(id) })
	}
	if push && by != nil && by.entity != nil {
		feet, _ := by.placeFrom(r)
		m.knockAway(feet, tunedPush(by), by.Tuning(TuneKnockbackLiftScale))
	}
	return true
}

// hurtHarmless is a hit that does no damage, by a player or by the entity with ID id (behavior.NoID
// for none): the mob shows it, remembers who did it and may turn on them. It reports whether the
// hit landed. An armour stand takes none.
func (m *Mob) hurtHarmless(r *world.Region, by *Player, id behavior.ID, cause DamageCause) bool {
	if m.gone || m.stand != nil {
		return false
	}
	if by != nil && by.entity != nil {
		id, m.lastPlayer = behavior.ID(by.entity.UniqueID()), by
		if !by.inRegion(r) {
			m.m.SetFarPlayer(id)
			defer m.m.SetFarPlayer(behavior.NoID)
		}
	}
	if !m.m.HurtHarmless(id, int(cause), uint64(max(r.CurrentTick(), 0))) { //nolint:gosec // clamped
		return false
	}
	m.entity.Send(actorEventData(m.entity.RuntimeID(), packet.ActorEventHurt, int32(cause)))
	return true
}

// tuned is what holds the knockback's tuning: a player or the server.
type tuned interface {
	// Tuning is the value of one tuning.
	Tuning(t Tune) float32
}

// tunedPush is the first push of a hit with t's tuning.
func tunedPush(t tuned) hitPush {
	return hitPush{push: t.Tuning(TuneKnockbackPush), lift: t.Tuning(TuneKnockbackLift), liftCap: t.Tuning(TuneKnockbackCap), retain: t.Tuning(TuneKnockbackRetain)}
}

// knockbackLeft is knockbackLeft of the mob's knockback resistance.
func (m *Mob) knockbackLeft() (left float32, ok bool) {
	return knockbackLeft(m.m.KnockbackResistance())
}

// knockAway pushes the mob away from from by k, less what it resists. Clients learn it from the mob's next moves: BDS
// sends the speed of players only.
func (m *Mob) knockAway(from mgl32.Vec3, k hitPush, liftScale float32) {
	away := m.entity.Position().Sub(from)
	left, ok := m.knockbackLeft()
	if !ok {
		return
	}
	v := knockbackOf(mglVec(m.m.Body().Vel), away[0], away[2], k.push*left, k.lift*left, k.retain, liftScale, k.liftCap)
	m.m.Knock(vec(v))
}

// hurtBy hurts the mob by the entity with ID by (behavior.NoID for none) and shows the
// hurt, or the death and its drops. It reports the damage taken and whether the hit landed.
func (m *Mob) hurtBy(amount float32, by behavior.ID, cause DamageCause) (dealt float32, landed bool) {
	return m.hurtWith(amount, by, cause, false)
}

// hurtWith is hurtBy, with the mob's hurt time skipped when ignoreCooldown is set.
func (m *Mob) hurtWith(amount float32, by behavior.ID, cause DamageCause, ignoreCooldown bool) (dealt float32, landed bool) {
	r := m.entity.Region()
	if r == nil || m.gone {
		return 0, false
	}
	m.spikes(r, by, cause)
	tick := uint64(max(r.CurrentTick(), 0)) //nolint:gosec // clamped
	wasDying := m.m.DragonDying()
	hurt := m.m.Hurt
	if ignoreCooldown {
		hurt = m.m.HurtIgnoringCooldown
	}
	if dealt, landed = hurt(amount, by, int(cause), tick); !landed {
		return 0, false
	}
	if cause == DamageFall && m.m.Type() == entityname.Pig {
		m.awardPigFall(r)
	}
	// BDS takes Absorption away once its health is used up.
	if m.absorption <= 0 {
		m.removeEffect(EffectAbsorption)
	}
	switch {
	case m.m.DragonDying() && !wasDying:
		// The hit that sends the dragon to die at the podium shows as its death already.
		m.entity.Send(actorEvent(m.entity.RuntimeID(), packet.ActorEventDeath))
		m.bossFact(r)
	case m.m.Dead():
		// What kills it, such as /kill, is no hurt: only the death event below is sent.
	default:
		m.entity.Send(actorEventData(m.entity.RuntimeID(), packet.ActorEventHurt, int32(cause)))
	}
	if m.isGolem() {
		m.golemCracked(dealt)
	}
	m.effectsHurt(cause)
	m.thornsHurt(r, by, cause)
	m.witherHurt(r, dealt, by)
	if m.m.Dead() && !m.died {
		m.died = true
		m.effectsDied()
		if m.witherDied(cause) {
			m.bossFact(r)
			return dealt, true
		}
		m.entity.Send(actorEvent(m.entity.RuntimeID(), packet.ActorEventDeath))
		m.dropsOfDeath(r, cause)
		m.postDeathEvent(r)
		m.s.witherRose(r, m.entity.Position(), m.dealer(r, by))
		m.killFact(r, int64(by), cause)
		m.leaveVillage(r, m.killer())
		if k := m.killerMob(r); k != nil {
			k.CelebrateKill(r, m.m)
		}
		m.helpKiller(r, by)
	}
	return dealt, true
}

// --- mob.Hooks ---

// Attack is the mob's melee hit: on a player its attack damage through the TakeHit system
// (scaled by the difficulty there), after its weapon's Knockback push and after-attack
// enchantments, then a push away from the mob; on another mob, attackMob.
func (m *Mob) Attack(_ *mob.Mob, target behavior.ID) (hit, killed bool) {
	// BDS swings and broadcasts ActorEvent 4 before it
	// looks at the target.
	m.swingEvent()
	r := m.entity.Region()
	if r == nil {
		return false, false
	}
	if m.isGolem() {
		defer m.golemSound(golem.SoundThrow)
	}
	if o, ok := m.s.entityByID(r, target).(*Mob); ok {
		hit, killed = m.attackMob(o)
		if hit && m.isGolem() {
			m.golemThrowMob(o)
		}
		return hit, killed
	}
	p, ok := m.s.entityByID(r, target).(*Player)
	if !ok || p.entity == nil || p.dead() {
		return false, false
	}
	// BDS runs the weapon's after-attack enchantments (Fire Aspect, Bane) before the hurt, so
	// they land even when the hurt is refused; its Knockback push comes first.
	m.weaponKnockback(p)
	m.afterAttack(p)
	if !m.hitPlayer(r, p, m.meleeDamage(p), true) {
		return false, false
	}
	if m.isGolem() {
		m.golemThrowPlayer(p)
	}
	return true, p.dead()
}

// hitPlayer hurts p by damage through the TakeHit system, then, when knock is set, pushes it
// away from the mob with the weapon's extra knockback. False if the hit did not land: one that the
// hurt time took whole did, as on BDS.
func (m *Mob) hitPlayer(r *world.Region, p *Player, damage float32, knock bool) bool {
	return m.hitPlayerCause(r, p, damage, DamageCause(m.m.SwingCause()), knock)
}

// hitPlayerCause is hitPlayer with another cause than an entity attack (an evoker's fangs).
func (m *Mob) hitPlayerCause(r *world.Region, p *Player, damage float32, cause DamageCause, knock bool) bool {
	h := NewHit(p, damage, DamageSource{Cause: cause, Mob: m.m.Type(), By: m, Name: m.displayName()})
	if !p.s.game.sys.TakeHit(h) {
		return h.swallowed
	}
	p.hurtByMob(m.m.ID())
	if knock {
		m.knockPlayer(r, p, damage)
	}
	return true
}

// knockPlayer knocks a player the mob hurt by damage back from it.
func (m *Mob) knockPlayer(r *world.Region, p *Player, damage float32) {
	resist, ok := p.knockbackLeft()
	if p.dead() || !ok {
		return
	}
	feet := p.feet()
	away := feet.Sub(m.entity.Position())
	resist *= p.Tuning(TuneKnockbackTakenScale)
	def := hitPush{push: p.Tuning(TuneKnockbackPush), lift: p.Tuning(TuneKnockbackLift), liftCap: p.Tuning(TuneKnockbackCap), retain: p.Tuning(TuneKnockbackRetain)}
	k := m.hitKnockback(r, behavior.ID(p.entity.UniqueID()), feet, playerHeight, damage, def)
	vel := knockbackOf(p.move.velocity, away[0], away[2], k.push*resist, k.lift*resist, k.retain, p.Tuning(TuneKnockbackLiftScale), k.liftCap)
	p.move.velocity = vel
	p.send(&packet.SetActorMotion{EntityRuntimeID: p.runtimeID, Velocity: vel, Tick: p.entity.Tick()})
	p.flush()
}

// attackMob is the mob's melee hit on another mob (a zombie on a villager): its attack
// damage as an entity attack from the mob, with the server's knockback tuning, as a
// player's hit on a mob pushes it; difficulty scales only hits on players.
func (m *Mob) attackMob(o *Mob) (hit, killed bool) {
	r := m.entity.Region()
	if o == m || o.entity == nil || o.Dead() || o.stand != nil || r == nil {
		return false, false
	}
	m.weaponKnockback(o) // before the hurt, as for a player target
	m.afterAttack(o)
	if !m.hitMob(r, o, m.meleeDamage(o), true) {
		return false, false
	}
	return true, o.Dead()
}

// hitMob hurts o by damage as an entity attack from the mob, then, when knock is set, pushes
// it with the server's knockback tuning. False if the hit did not land, as hitPlayer.
func (m *Mob) hitMob(r *world.Region, o *Mob, damage float32, knock bool) bool {
	return m.hitMobCause(r, o, damage, DamageCause(m.m.SwingCause()), knock)
}

// hitMobCause is hitMob with another cause than an entity attack (an evoker's fangs).
func (m *Mob) hitMobCause(r *world.Region, o *Mob, damage float32, cause DamageCause, knock bool) bool {
	dealt, landed := o.hurtBy(damage, behavior.ID(m.entity.UniqueID()), cause)
	if !landed {
		return o.m.HurtSwallowed()
	}
	if knock && !o.Dead() {
		s := m.s
		b := o.m.Box()
		k := m.hitKnockback(r, o.m.ID(), mgl32.Vec3{o.entity.Position()[0], b.Min.Y, o.entity.Position()[2]}, b.Max.Y-b.Min.Y, dealt, tunedPush(s))
		o.knockAway(m.entity.Position(), k, s.Tuning(TuneKnockbackLiftScale))
	}
	return true
}

// hurtFrom hurts the mob by another mob, pushed away from it as by its melee; what a mob does to
// itself only hurts.
func (m *Mob) hurtFrom(r *world.Region, attacker *Mob, amount float32, cause DamageCause) bool {
	if attacker == m {
		_, landed := m.hurtBy(amount, m.m.ID(), cause)
		return landed
	}
	return attacker.hitMobCause(r, m, amount, cause, true)
}

// Hurt is damage the mob's own state deals it (drowning, burning, hurt_on_condition).
func (m *Mob) Hurt(_ *mob.Mob, amount float32, cause int) {
	if m.entity == nil {
		return
	}
	m.hurt(amount, nil, DamageCause(cause))
}

// attackMob is the player's melee attack on a mob, BDS's player attack: the abilities rule,
// the hit's parts, the mob's hurt, then the mace's smash and what the hit costs the attacker
// and its item, and the sound.
func (p *Player) attackMob(o *Mob) {
	if !p.abilities.Flag(AbilityAttackMobs) {
		return
	}
	r := p.entity.Region()
	if r == nil {
		return
	}
	pos := p.entity.Position()
	h := p.s.game.sys.AttackParts(p, o)
	sound := packet.SoundEventAttackNoDamage
	if h != nil {
		critical := h.Critical()
		if o.hurt(h.addBonuses(h.Base), p, DamageEntityAttack) {
			sound = packet.SoundEventAttackStrong
			if critical {
				sound = packet.SoundEventAttackCritical
				o.entity.Send(&packet.Animate{ActionType: packet.AnimateActionCriticalHit, EntityRuntimeID: o.entity.RuntimeID(), Data: critEventData})
			}
			if k := h.Part(PartKnockback, 0); k != nil && !k.Off {
				o.pushExtra(p.entity.Rotation().Yaw, k.Value*k.Scale)
			}
			p.maceSmash(r, o.entity)
			h.attackerAfter(o)
		}
	}
	playSound(r, p.eyeBlock(), soundEvent{name: sound, pos: pos, extra: -1, entity: entityname.Player}, p.viewer)
	p.flush()
}

// HurtOther implements mob.HurtHooks (area_attack): an entity attack from the mob hits as its
// melee does, knockback and the attack sound of a hit that hurt included, as BDS's hurt with the
// mob as the source; any other cause only hurts.
func (m *Mob) HurtOther(_ *mob.Mob, target, by behavior.ID, cause int, amount float32) {
	r := m.entity.Region()
	if r == nil {
		return
	}
	fromSelf := by == behavior.ID(m.entity.UniqueID())
	switch o := m.s.entityByID(r, target).(type) {
	case *Mob:
		if o == m || o.entity == nil || o.Dead() || o.stand != nil {
			return
		}
		if fromSelf && DamageCause(cause) == DamageEntityAttack {
			if m.hitMob(r, o, amount, true) {
				m.soundNamed(packet.SoundEventAttack, m.m.BodyCentre())
			}
			return
		}
		o.hurtBy(amount, by, DamageCause(cause))
	case *Player:
		if o.entity == nil || o.dead() {
			return
		}
		if fromSelf && DamageCause(cause) == DamageEntityAttack {
			if m.hitPlayer(r, o, amount, true) {
				m.soundNamed(packet.SoundEventAttack, m.m.BodyCentre())
			}
			return
		}
		src := DamageSource{Cause: DamageCause(cause)}
		if fromSelf {
			src.Mob, src.By = m.m.Type(), m
		}
		o.s.game.sys.TakeHit(NewHit(o, amount, src))
	}
}

// Horse and llama landings, as BDS 1.26.60: only half the fall counts.
const (
	mountFallShare = 0.5
	// llamaFallHurt is the shortest fall that hurts a llama.
	llamaFallHurt = 6
	// horseFallHeard is the fall past which a horse's landing is heard.
	horseFallHeard = 1
)

// mountFallDamage is what a fall costs a horse or llama: ceil(distance/2 - 3).
func mountFallDamage(distance float32) float32 {
	return float32(math.Ceil(float64(distance*mountFallShare - fallFree)))
}

// playBelow plays a sound of the block under the feet at at, unless that is air.
func (s *Host) playBelow(r *world.Region, sound string, feet, at mgl32.Vec3, typ string) {
	if below, ok := r.Block(shape.StandingOn(feet), 0); ok && s.reg.Blocks.Name(below) != blockname.Air {
		playSound(r, world.BlockAt(at), s.blockSound(sound, at, below).by(typ), nil)
	}
}

// horseLanded is the landing of a horse, donkey, mule, skeleton or zombie horse: it is heard
// after any fall of more than a block, and again, as the block below, when it is hurt.
func (s *Host) horseLanded(r *world.Region, l Living, feet, from mgl32.Vec3, distance float32, typ string) {
	distance = s.fallOnDistance(r, feet, distance)
	if distance > horseFallHeard {
		playSound(r, world.BlockAt(from), soundEvent{name: packet.SoundEventLand, pos: from, extra: -1, entity: typ}, nil)
	}
	damage := mountFallDamage(distance)
	if damage <= 0 || !s.fallHurts() {
		return
	}
	l.TakeDamage(damage, DamageSource{Cause: DamageFall})
	s.playBelow(r, packet.SoundEventFall, feet, from, typ)
}

// llamaLanded is a llama's landing: the step sound of the block below when the fall would
// hurt, which it does from 6 blocks. There is no fall or land sound.
func (s *Host) llamaLanded(r *world.Region, l Living, feet, from mgl32.Vec3, distance float32, typ string) {
	distance = s.fallOnDistance(r, feet, distance)
	damage := mountFallDamage(distance)
	if damage <= 0 {
		return
	}
	s.playBelow(r, packet.SoundEventStep, feet, from, typ)
	if distance >= llamaFallHurt && s.fallHurts() {
		l.TakeDamage(damage, DamageSource{Cause: DamageFall})
	}
}

// dealer is the type of the entity that dealt the hurt being run on the mob itself, BDS's damaging
// entity: the projectile that struck it, what blew up, else the mob by; "" for none.
func (m *Mob) dealer(r *world.Region, by behavior.ID) string {
	switch {
	case m.struckBy != "":
		return m.struckBy
	case m.blast != nil:
		return m.blast.dealer()
	}
	if o := m.s.Mob(r, by); o != nil {
		return o.Type()
	}
	return ""
}
