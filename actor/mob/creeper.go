package mob

import (
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/protocol/packet"
)

// The creeper: BDS 1.26.60 writes it as its own class. Its tick
// runs before the mob's own: while alive, the swell direction follows the
// ignited flag (+1 lit, -1 not), the swell moves by it and stays in 0..30, and a lit creeper
// whose swell was 0 hisses (LevelSoundEvent 51, fuse) at its head (attach point 3). The
// explosion itself is minecraft:explode, the definition's component.
const (
	creeperSwell = 30
)

// ExplodeHooks is what an engine that runs mob explosions implements on its Hooks: an
// explosion caused by m at at, which minecraft:explode asked for. It runs in m's Apply,
// before the mob is removed.
type ExplodeHooks interface {
	Explode(m *Mob, at behavior.Vec3, e state.Explosion)
}

// TransformHooks is what an engine that turns mobs into other mobs implements on its Hooks:
// minecraft:transformation came due. The engine
// makes the new entity from c and removes m. It runs in m's Apply.
type TransformHooks interface {
	Transform(m *Mob, c state.TransformationConfig)
}

// creeperTick is the creeper's own tick. Runs: think.
func (m *Mob) creeperTick() {
	old := m.swell
	m.swellDir = -1
	if m.flags.Has(behavior.FlagIgnited) {
		m.swellDir = 1
	}
	m.swell = min(max(m.swell+m.swellDir, 0), creeperSwell)
	if m.swellDir > 0 && old == 0 {
		m.do(op{kind: opSound, n: int32(soundFuse), at: m.Eyes()})
	}
}

// stateActions are the state components' hands (state.Actions). What they do to anything
// but the mob is queued for Apply. Teleports, trail blocks and spawn_entity are in
// actions.go.
type stateActions struct{ m *Mob }

// Hurt hurts the target: the mob itself at once in its queue, anything else (area_attack)
// through the engine's HurtHooks in Apply.
func (a stateActions) Hurt(target behavior.Actor, by behavior.ID, cause int, amount float32) {
	if target == nil {
		return
	}
	if target.ID() == a.m.id {
		a.m.do(op{kind: opHurt, n: int32(cause), amount: amount}) //nolint:gosec // causes are small
		return
	}
	a.m.do(op{kind: opHurtOther, id: target.ID(), other: by, n: int32(cause), amount: amount}) //nolint:gosec // causes are small
}

// HurtHooks is what an engine that lets mobs hurt others outside melee (area_attack)
// implements on its Hooks: hurt the entity with the ID by amount with the BDS damage cause,
// from by (NoID for no attacker). It runs in the mob's Apply.
type HurtHooks interface {
	HurtOther(m *Mob, target, by behavior.ID, cause int, amount float32)
}

// Explode queues the explosion for Apply. A mob explodes at most once (it despawns).
func (a stateActions) Explode(at behavior.Vec3, e state.Explosion) {
	a.m.blast = e
	a.m.do(op{kind: opExplode, at: at})
}

// TNTExplodes is the tntexplodes game rule.
func (a stateActions) TNTExplodes() bool { return a.m.rt.Env.TNTExplodes() }

// SetInitOther makes a the "other" of the mob's init event: the mob it transformed from,
// whose families and components minecraft:entity_transformed tests (a cured villager keeps
// its profession). Call it before the mob is first ticked. Runs: owner.
func (m *Mob) SetInitOther(a behavior.Actor) { m.initOther = a }

// SetTransformTimer sets the ticks left of the mob's minecraft:transformation, such as a
// zombie villager's cure; false without one. Runs: owner, outside think.
func (m *Mob) SetTransformTimer(ticks int32) bool {
	if m.states == nil || m.states.Transformation == nil {
		return false
	}
	m.states.Transformation.SetTimer(ticks)
	return true
}

// The level sound events played here, by number.
var (
	// soundFuse is the fuse sound.
	soundFuse = soundNumber(packet.SoundEventFuse)
)
