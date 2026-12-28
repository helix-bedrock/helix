package mob

import (
	"maps"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/component"
	"github.com/helix-bedrock/entity/componentname"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/entity/sensor"
	"github.com/helix-bedrock/protocol/packet"
)

// Sensors: the definition's timers, scheduler, environment, entity, target and damage sensors,
// run by the entity library's sensor package, and the event components (on_hurt, on_death and
// the rest) the mob fires at their moments. Their events run on the mob's own definition;
// triggers aimed at another subject wait for Trigger to reach other mobs (see host.go).

// readSensors builds the sensors from the definition's components. A sensor whose JSON did not
// change keeps its state, so a group change does not restart an unrelated timer.
func (m *Mob) readSensors(c component.Context, comps definition.Group) {
	if m.sensorEnv.Self == nil {
		m.sensorEnv = sensor.Env{
			World: goalWorld{&m.v}, Self: m, Events: m.inst,
			Tester: func(other behavior.Actor) definition.Tester { return m.tester(other) },
		}
	}
	s, errs := component.Sensors(c, &m.sensorEnv, m.sensors, m.sensorComps, comps)
	for _, err := range errs {
		m.rt.Log.Debug("mob sensor", "type", m.typ, "err", err)
	}
	m.sensors = s
	if t := m.savedTimer; t != nil {
		m.savedTimer = nil
		if s != nil && s.Timer != nil {
			s.Timer.SetProgress(*t)
		}
	}
	m.bushHurts = nil
	if s != nil && s.Damage != nil {
		m.bushHurts = m.sensorHurt
	}
	m.sensorComps = maps.Clone(comps)
}

// sensorTick runs the sensors once. Runs: think.
func (m *Mob) sensorTick() {
	m.sensors.Tick(&m.sensorEnv)
}

// fire runs an event component's trigger with other as the other subject.
func (m *Mob) fire(name string, other behavior.Actor) {
	m.sensors.Fire(&m.sensorEnv, name, other)
}

// damageSensed runs the damage sensor on damage of a cause from other (nil for none): the
// damage its trigger leaves, and whether it is dealt at all.
func (m *Mob) damageSensed(amount float32, cause int, other behavior.Actor) (float32, bool) {
	if m.sensors == nil || m.sensors.Damage == nil {
		return amount, true
	}
	ctx := m.tester(other)
	amount = m.sensors.Damage.Adjust(cause, amount, ctx)
	return amount, m.sensors.Damage.Damage(&m.sensorEnv, cause, amount, m.hp.Value(), ctx, false) == sensor.DealsYes
}

// damageDealt fires the damage sensor's trigger for damage now dealt.
func (m *Mob) damageDealt(cause int, other behavior.Actor) {
	if m.sensors == nil || m.sensors.Damage == nil {
		return
	}
	m.sensors.Damage.Dealt(&m.sensorEnv, cause, m.tester(other))
}

// SetTarget changes the mob's target and fires on_target_acquired or on_target_escape.
func (m *Mob) SetTarget(id behavior.ID) {
	if id == behavior.NoID {
		// BDS forgets who hurt the mob when it drops its
		// target, so a mob that calmed down does not take its attacker back.
		m.lastHurtBy, m.lastHurtByTime = behavior.NoID, 0
	}
	if id == m.target {
		return
	}
	m.traceTarget(id)
	old := m.target
	m.target = id
	// BDS writes the target's unique ID to actor data 6, which
	// the client's query.has_target reads: a skeleton raises its bow by it.
	m.flagsChanged()
	switch {
	case id != behavior.NoID:
		if own := m.class.targeted; own != nil {
			own(m)
		}
		m.fire(componentname.OnTargetAcquired, m.actor(id))
		m.warn()
	case old != behavior.NoID:
		m.fire(componentname.OnTargetEscape, m.actor(old))
	}
}

// warn plays the warning every mob gives when it turns on a new target.
func (m *Mob) warn() {
	sound := packet.SoundEventMobWarning
	if m.Flag(behavior.FlagBaby) {
		sound = packet.SoundEventMobWarningBaby
	}
	m.playSoundNamed(sound, m.AttachPos(attachHead))
}

// dropInvalidTarget drops a target that is gone, dead or a player who cannot be hurt, each tick
// whatever the mob's goals do, as BDS 1.26.60's mob tick does. Without it a mob whose target
// no goal or minecraft:angry looks after (a zombified piglin without its groups, alerted by
// its friends) keeps chasing a player who went to creative. Runs: think.
func (m *Mob) dropInvalidTarget() {
	if m.target == behavior.NoID {
		return
	}
	t := m.actor(m.target)
	if t != nil && !t.IsPlayer() && !t.Alive() && m.states != nil && m.states.Angry != nil {
		// Hits land once every mob has thought, so minecraft:angry has not seen this death in the tick
		// it happened, as BDS's does. It calms the mob down before a goal drops the target.
		m.states.Angry.Tick(&m.stateEnv)
		return
	}
	if t == nil || !t.Alive() || t.IsPlayer() && t.Invulnerable() {
		m.SetTarget(behavior.NoID)
	}
}

// actor is the entity with the ID as the mob sees it, nil when gone.
func (m *Mob) actor(id behavior.ID) behavior.Actor {
	if id == behavior.NoID || m.v.r == nil {
		return nil
	}
	return m.rt.Env.Actor(m.v.r, id)
}

// StruckByLightning is a lightning bolt reaching the mob, before it is hurt: BDS 1.26.60
// runs the mob's damage sensor first with
// the bolt as the attacker, cause entity_attack, no damage and the event always fired, so a
// trigger filtering on the "lightning" family fires (a creeper becomes charged, a pig turns
// into a zombified piglin). It reports whether the trigger stops the damage, in which case
// the bolt neither hurts nor lights the mob. Runs: the mob's region, outside its think.
func (m *Mob) StruckByLightning(bolt behavior.Actor) (stopped bool) {
	if m.sensors == nil || m.sensors.Damage == nil || m.Dead() {
		return false
	}
	return m.sensors.Damage.Damage(&m.sensorEnv, CauseEntityAttack, 0, m.hp.Value(), m.tester(bolt), true) != sensor.DealsYes
}

// alertFriend is minecraft:angry alerting a friend (state.Env.Alert): the friend is only a
// snapshot while this mob thinks, so it is angered at Apply.
func (m *Mob) alertFriend(friend behavior.Actor, target behavior.ID) {
	m.do(op{kind: opAlertFriend, id: friend.ID(), other: target})
}

// alerted is the friend's side of alertFriend, at the angry mob's Apply: it takes the target
// unless it found one since it was seen (as BDS's alert loop skips a friend with a target),
// then fires its on_friendly_anger. The forced attack check that the snapshot could not
// answer runs here.
func (m *Mob) alerted(target behavior.ID, by behavior.Actor) {
	if m.target != behavior.NoID || m.Dead() || !(stateMob{m}).CanAttack(m.actor(target), true) {
		return
	}
	m.SetTarget(target)
	m.FriendlyAnger(by)
}

// FriendlyAnger implements state.Alerted: the mob's minecraft:on_friendly_anger, with the
// angry mob as the other subject.
func (m *Mob) FriendlyAnger(angry behavior.Actor) { m.fire(componentname.OnFriendlyAnger, angry) }
