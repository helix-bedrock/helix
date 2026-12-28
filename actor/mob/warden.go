package mob

import (
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/componentname"
	"github.com/helix-bedrock/entity/state"

	"github.com/helix-bedrock/helix/world"
)

// The warden goals' hooks (entity's behavior.Warden, Digger and SonicBoomer): the
// anger_level component (entity's state.AngerLevel, BDS 1.26.60 AngerLevelComponent), the
// suspect_tracking location, and the sonic boom's hit and push, which run at Apply through
// WardenHooks. The engine listens for the vibrations and hands each to HeardNoise.

// WardenHooks is what an engine that runs the sonic boom implements on its Hooks. Both run
// in the mob's Apply.
type WardenHooks interface {
	// SonicHit hurts the entity with the sonic boom cause (31) and the mob as attacker.
	SonicHit(m *Mob, target behavior.ID, damage float32)
	// Knockback matches BDS 1.26.60 on the entity with the mob as
	// source.
	Knockback(m *Mob, target behavior.ID, k behavior.Knockback)
}

// WardenEnv is what an engine that shows the sonic boom implements on the Env.
type WardenEnv interface {
	// LevelEventXYZ broadcasts LevelEventGeneric id with x, y and z float tags.
	LevelEventXYZ(r *world.Region, id int32, p behavior.Vec3)
}

// suspicion is SuspectTrackingComponent: a block position and the tick it was set, each
// optional (BDS 1.26.60 writes both).
type suspicion struct {
	pos     behavior.Pos
	tick    uint64
	hasPos  bool
	hasTick bool
}

// anger is the mob's anger_level component, nil without one.
func (m *Mob) anger() *state.AngerLevel {
	if m.states == nil {
		return nil
	}
	return m.states.AngerLevel
}

// Suspects appends the anger_level suspects in the component's set order.
func (m *Mob) Suspects(dst []behavior.ID) []behavior.ID {
	if a := m.anger(); a != nil {
		return a.Suspects(dst)
	}
	return dst
}

// ValidSuspect is the anger_level suspect test; true without the component.
func (m *Mob) ValidSuspect(a behavior.Actor) bool {
	if g := m.anger(); g != nil {
		return g.Valid(&m.stateEnv, a)
	}
	return true
}

// Calm reports the entity is no suspect or below angry_threshold.
func (m *Mob) Calm(id behavior.ID) bool {
	if a := m.anger(); a != nil {
		return a.Calm(id)
	}
	return true
}

// AddAnger raises the anger at a by default_annoyingness or angry_boost.
func (m *Mob) AddAnger(a behavior.Actor, by behavior.Anger, sound bool) {
	g := m.anger()
	if g == nil {
		return
	}
	c := g.Config()
	amount := c.DefaultAnnoyingness
	if by == behavior.AngerBoost {
		amount = c.AngryBoost
	}
	g.Increase(&m.stateEnv, a, amount, sound)
}

// The warden's own rules, beside its goals.
const (
	// wardenMeleeSonicDelay is how long after a melee swing the warden fires no sonic boom, in
	// ticks: one that reaches its target never booms.
	wardenMeleeSonicDelay = 100
	// wardenTargetSonicDelay is the same after it takes a new target.
	wardenTargetSonicDelay = 200
	// wardenShooterReach is how near the shooter of a projectile that hits it must be for the
	// warden to go for them at once, in blocks.
	wardenShooterReach = 5
	// wardenShooterHeard is how near the shooter of a projectile it hears must be to annoy the
	// warden, in blocks, and wardenShotMemory how soon after one projectile the next gives the
	// shooter away, in ticks.
	wardenShooterHeard = 60
	wardenShotMemory   = 100
	// wardenTouchDelay is the time between two touches that make it angry, in ticks.
	wardenTouchDelay = 20
)

// wardenHurt makes the warden angry enough at once at who hurt it, and has it go for them
// without the roar when it has no target. A shooter further off only makes it angry, and a hit
// that takes nothing, as a snowball's, does neither.
func (m *Mob) wardenHurt(attacker behavior.Actor, dealt float32, _ bool) {
	g := m.anger()
	if g == nil || attacker == nil || dealt <= 0 {
		return
	}
	c := g.Config()
	g.Increase(&m.stateEnv, attacker, c.AngryThreshold+c.AngryBoost, false)
	if m.target != behavior.NoID {
		return
	}
	if m.lastCause != CauseProjectile || dist(m.Pos(), attacker.Pos()) <= wardenShooterReach {
		m.SetTarget(attacker.ID())
	}
}

// inGround reports a mob climbing out of the ground or digging into it, which nothing but /kill
// hurts.
func (m *Mob) inGround(cause int) bool {
	return cause != CauseSelfDestruct && (m.flags.Has(behavior.FlagEmerging) || m.flags.Has(behavior.FlagDigging))
}

// wardenStruck keeps the warden from firing a sonic boom soon after a melee swing.
func (m *Mob) wardenStruck() {
	m.SetSonicCooldown(m.stateEnv.World.CurrentTick() + wardenMeleeSonicDelay)
}

// wardenTargeted keeps the warden from starting on a new target with a sonic boom.
func (m *Mob) wardenTargeted() {
	m.SetSonicCooldown(m.stateEnv.World.CurrentTick() + wardenTargetSonicDelay)
}

// HearsNoise reports that vibrations make the mob angry, as they do the warden.
func (m *Mob) HearsNoise() bool { return m.class.hears }

// CanSuspect reports whether the entity may make the mob angry; one that is not there may not.
func (m *Mob) CanSuspect(id behavior.ID) bool {
	a := m.actor(id)
	return a != nil && m.ValidSuspect(a)
}

// Noise is a vibration that reached a mob.
type Noise struct {
	// From is the block it came from.
	From behavior.Pos
	// Maker is the entity that made it, behavior.NoID for none or for a projectile, and
	// Shooter who shot that projectile.
	Maker, Shooter behavior.ID
}

// HeardNoise makes the mob angry at who made the noise and, while it is not angry enough at
// anyone to attack, has it look where the noise came from, unless it suspects another more. A
// first projectile only annoys it a little and draws it to where that was; more of them soon
// after give the shooter away. Runs: apply.
func (m *Mob) HeardNoise(n Noise) {
	now := m.stateEnv.World.CurrentTick()
	m.heardTick, m.hasHeard = now, true
	g := m.anger()
	if g == nil {
		return
	}
	from := n.From
	shooter := m.actor(n.Shooter)
	if shooter != nil {
		again := m.hasShot && now-m.shotTick < wardenShotMemory
		m.shotTick, m.hasShot = now, true
		amount := g.Config().ProjectileAnnoyance
		if again {
			amount, from = g.Config().DefaultAnnoyingness, blockOf(shooter.Pos())
		}
		if dist(m.Pos(), shooter.Pos()) <= wardenShooterHeard {
			g.Increase(&m.stateEnv, shooter, amount, true)
		}
	} else if a := m.actor(n.Maker); a != nil {
		m.AddAnger(a, behavior.AngerAnnoyingness, true)
	}
	top := m.topSuspect()
	if m.Calm(top) && (shooter != nil || top == behavior.NoID || top == n.Maker) {
		m.SetSuspicion(from, now)
	}
}

// topSuspect is the first suspect that still may be one, behavior.NoID for none.
func (m *Mob) topSuspect() behavior.ID {
	for _, id := range m.Suspects(nil) {
		if m.CanSuspect(id) {
			return id
		}
	}
	return behavior.NoID
}

// wardenTouched makes the warden angry at who touches it and look into where they stand.
func (m *Mob) wardenTouched(by behavior.Actor) {
	now := m.stateEnv.World.CurrentTick()
	if now < m.nextTouch {
		return
	}
	m.nextTouch = now + wardenTouchDelay
	m.SetSuspicion(blockOf(by.Pos()), now)
	m.AddAnger(by, behavior.AngerAnnoyingness, true)
}

// hasSuspectTracking reports minecraft:suspect_tracking.
func (m *Mob) hasSuspectTracking() bool {
	return m.states != nil && m.states.Markers[componentname.SuspectTracking]
}

// Suspicion is the suspect_tracking location.
func (m *Mob) Suspicion() (behavior.Pos, bool) {
	if !m.hasSuspectTracking() || !m.suspect.hasPos {
		return behavior.Pos{}, false
	}
	return m.suspect.pos, true
}

// SuspicionTick is the tick the location was last set.
func (m *Mob) SuspicionTick() (uint64, bool) {
	if !m.hasSuspectTracking() || !m.suspect.hasTick {
		return 0, false
	}
	return m.suspect.tick, true
}

// SetSuspicion sets the location and its tick.
func (m *Mob) SetSuspicion(p behavior.Pos, tick uint64) {
	if m.hasSuspectTracking() {
		m.suspect = suspicion{pos: p, tick: tick, hasPos: true, hasTick: true}
	}
}

// ClearSuspicion unsets the location and keeps its tick.
func (m *Mob) ClearSuspicion() { m.suspect.hasPos = false }

// Named reports a name tag.
func (m *Mob) Named() bool { return m.nameTag != "" }

// InDaylight stands for BDS's daylight check: day with the sky above
// the eyes. BDS's brightness test (above 0.5 after the rain's darkening) is not ported.
func (m *Mob) InDaylight() bool { return stateMob{m}.CanSeeDaylight() }

// SonicHit hurts the entity with the sonic boom cause at Apply.
func (m *Mob) SonicHit(a behavior.Actor, damage float32) {
	m.do(op{kind: opSonicHit, id: a.ID(), amount: damage})
}

// Knockback pushes the entity at Apply.
func (m *Mob) Knockback(t behavior.Actor, k behavior.Knockback) {
	m.do(op{kind: opKnockback, id: t.ID(), knock: k})
}

// SonicCooldown is the warden's shared sonic boom cooldown.
func (m *Mob) SonicCooldown() (uint64, bool) { return m.sonicCooldown, m.hasSonicCooldown }

// SetSonicCooldown sets it.
func (m *Mob) SetSonicCooldown(until uint64) { m.sonicCooldown, m.hasSonicCooldown = until, true }

// LevelEventXYZ broadcasts the level event with x, y and z tags at Apply.
func (m *Mob) LevelEventXYZ(id int32, p behavior.Vec3) {
	m.do(op{kind: opLevelEventXYZ, n: id, at: p})
}

// runWardenOp runs a sonic boom op at Apply.
func (m *Mob) runWardenOp(o *op) {
	switch o.kind {
	case opSonicHit:
		if h, ok := m.hooks.(WardenHooks); ok && !m.Dead() {
			h.SonicHit(m, o.id, o.amount)
		}
	case opKnockback:
		if h, ok := m.hooks.(WardenHooks); ok {
			h.Knockback(m, o.id, o.knock)
		}
	case opLevelEventXYZ:
		if e, ok := m.rt.Env.(WardenEnv); ok {
			e.LevelEventXYZ(m.v.r, o.n, o.at)
		}
	}
}

// AngerNuisances are the anger_level suspects for saving; ok is false without the component.
func (m *Mob) AngerNuisances() ([]state.Nuisance, bool) {
	if a := m.anger(); a != nil {
		return a.Nuisances(), true
	}
	return nil, false
}
