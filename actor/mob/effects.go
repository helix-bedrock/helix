package mob

import (
	"encoding/json"
	"math"
	"strings"

	"github.com/helix-bedrock/entity/attribute"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/commandword"
	"github.com/helix-bedrock/helix/game/effect"
)

// A mob's effects (Actor's effects vector in BDS 1.26.60). The mob keeps the list; the
// engine gives, removes and ticks effects through EffectHooks, since what each effect does
// is the engine's. Goals and components read the list while the mob thinks and ask for
// changes, which land at Apply; the list changes only on the region's goroutine.

// EffectHooks is what an engine with mob effects implements on its Hooks.
type EffectHooks interface {
	// EffectID is the ID of the effect with the name, with or without "minecraft:". Runs:
	// any goroutine.
	EffectID(name string) (int32, bool)
	// GiveEffect gives the entity with the ID (m itself, another mob or a player) the
	// effect, as BDS. Runs: m's Apply.
	GiveEffect(m *Mob, target behavior.ID, e effect.Instance)
	// RemoveEffect takes effect id away from the entity with the ID. Runs: m's Apply.
	RemoveEffect(m *Mob, target behavior.ID, id int32)
	// ClearEffects takes all of m's effects away. Runs: m's Apply.
	ClearEffects(m *Mob)
	// EffectTicks is the ticks left of effect id on the entity with the ID, 0 for none.
	// Runs: m's think.
	EffectTicks(m *Mob, target behavior.ID, id int32) int32
	// CanReceiveEffect matches BDS of the entity with the
	// ID and its not being invulnerable to an attack by the entity by. Runs: m's think.
	CanReceiveEffect(m *Mob, target, by behavior.ID) bool
	// MeleeEffect gives the entity with the ID m's attack effect after a melee goal's hit,
	// unless it is not a mob or player or it blocks the hit (as in BDS: a
	// raised shield). Runs: m's Apply.
	MeleeEffect(m *Mob, target behavior.ID, e effect.Instance)
}

// Effects is the mob's effect list, for the engine. Runs: the region's goroutine, outside
// the think phase.
func (m *Mob) Effects() *effect.List { return &m.effects }

// HasEffect implements behavior.Mob.
func (m *Mob) HasEffect(id int) bool {
	_, ok := m.effects.Get(int32(id)) //nolint:gosec // effect IDs are small
	return ok
}

// EffectAmplifier implements behavior.Jumper and behavior.BlockJumper.
func (m *Mob) EffectAmplifier(id int) (int32, bool) {
	return m.effects.Amplifier(int32(id)) //nolint:gosec // effect IDs are small
}

// AddEffect implements behavior.PlayDeader: the effect lands at Apply.
func (m *Mob) AddEffect(id int, ticks, amplifier int32) {
	m.do(op{kind: opGiveEffect, id: m.id, n: int32(id), effect: effect.Instance{Amplifier: amplifier, Duration: ticks}}) //nolint:gosec // effect IDs are small
}

// RemoveAllEffects implements behavior drink's milk: the effects go at Apply.
func (m *Mob) RemoveAllEffects() { m.do(op{kind: opClearEffects}) }

// LastDamage implements behavior.PlayDeader: Mob's last hurt timestamp, cause and amount.
func (m *Mob) LastDamage() (stamp uint64, cause int, amount float32) {
	return m.hurtAt, m.lastCause, m.lastHurtAmount
}

// Health implements behavior.PlayDeader: the health attribute rounded up, as the health
// component's integer value.
func (m *Mob) Health() int32 { return int32(math.Ceil(float64(m.hp.Value()))) }

// effectHooks are the mob's EffectHooks, false if its engine has none.
func (m *Mob) effectHooks() (EffectHooks, bool) {
	h, ok := m.hooks.(EffectHooks)
	return h, ok
}

// giveEffectNamed queues the named effect for target.
func (m *Mob) giveEffectNamed(target behavior.ID, name string, ticks, amplifier int32, ambient bool) {
	m.do(op{kind: opGiveEffect, id: target, name: name, effect: effect.Instance{Amplifier: amplifier, Duration: ticks, Ambient: ambient}})
}

// runEffectOp does an effect op at Apply.
func (m *Mob) runEffectOp(o *op) {
	if o.kind == opDrinkPotion {
		if h, ok := m.hooks.(PotionHooks); ok && !m.Dead() {
			h.DrinkPotion(m, int16(o.n)) //nolint:gosec // carried from an int16
		}
		return
	}
	h, ok := m.effectHooks()
	if !ok {
		return
	}
	switch o.kind {
	case opGiveEffect:
		e := o.effect
		e.ID = o.n
		if o.name != "" {
			if e.ID, ok = h.EffectID(o.name); !ok {
				return
			}
		}
		h.GiveEffect(m, o.id, e)
	case opRemoveEffect:
		if o.name == "" {
			h.RemoveEffect(m, o.id, o.n)
		} else if id, ok := h.EffectID(o.name); ok {
			h.RemoveEffect(m, o.id, id)
		}
	case opClearEffects:
		h.ClearEffects(m)
	}
}

// AddEffect implements state.Mob: healable's feed effects.
func (s stateMob) AddEffect(name string, duration, amplifier int32) {
	s.giveEffectNamed(s.id, name, duration, amplifier, false)
}

// CanReceiveEffect implements state.Actions.
func (a stateActions) CanReceiveEffect(target behavior.Actor, by behavior.ID) bool {
	h, ok := a.m.effectHooks()
	return ok && target != nil && h.CanReceiveEffect(a.m, target.ID(), by)
}

// GiveEffect implements state.Actions: the effect lands at Apply.
func (a stateActions) GiveEffect(target behavior.Actor, name string, ticks, amplifier int32, ambient bool) {
	if target != nil {
		a.m.giveEffectNamed(target.ID(), name, ticks, amplifier, ambient)
	}
}

// EffectTicks implements state.Actions.
func (a stateActions) EffectTicks(target behavior.Actor, name string) int32 {
	h, ok := a.m.effectHooks()
	if !ok || target == nil {
		return 0
	}
	id, ok := h.EffectID(name)
	if !ok {
		return 0
	}
	if target.ID() == a.m.id {
		if e, ok := a.m.effects.Get(id); ok {
			return e.Duration
		}
		return 0
	}
	return h.EffectTicks(a.m, target.ID(), id)
}

// RemoveEffect implements state.Actions: the effect goes at Apply.
func (a stateActions) RemoveEffect(target behavior.Actor, name string) {
	if target != nil {
		a.m.do(op{kind: opRemoveEffect, id: target.ID(), name: name})
	}
}

// PotionHooks is what an engine with potions implements on its Hooks, for drink_potion.
type PotionHooks interface {
	// UseDuration matches BDS of the stack, 0 for none. Runs: m's think.
	UseDuration(m *Mob, it behavior.Item) int32
	// DrinkPotion gives m the effects of the potion with the aux value. Runs: m's Apply.
	DrinkPotion(m *Mob, aux int16)
}

// drinkSpeedPenalty is DrinkPotionGoal's "Drinking speed penalty" modifier (UUID from BDS
// 1.26.60's static init, made): an addition on the movement value,
// its amount the goal's speed_modifier.
var drinkSpeedPenalty = attribute.MustUUID("5CD17E52-A79A-43D3-A529-90FDE04B181E")

// UseDuration implements behavior.PotionDrinker.
func (m *Mob) UseDuration(it behavior.Item) int32 {
	if h, ok := m.hooks.(PotionHooks); ok {
		return h.UseDuration(m, it)
	}
	return 0
}

// DrinkPotion implements behavior.PotionDrinker: the effects land at Apply.
func (m *Mob) DrinkPotion(aux int16) { m.do(op{kind: opDrinkPotion, n: int32(aux)}) }

// SpeedModifier implements behavior.PotionDrinker.
func (m *Mob) SpeedModifier(on bool, amount float32) {
	if !on {
		m.speedAttr.RemoveModifier(drinkSpeedPenalty)
		return
	}
	m.speedAttr.AddModifier(attribute.Modifier{ID: drinkSpeedPenalty, Name: "Drinking speed penalty", Amount: amount, Operation: attribute.OperationAdd, Operand: attribute.OperandValue})
}

// SetEffectSpeed puts an effect's modifier on the movement attribute (multiply total, as
// BDS's Speed and Slowness), or takes it off at amount 0. Runs: the region's goroutine.
func (m *Mob) SetEffectSpeed(id attribute.UUID, name string, amount float32) {
	if amount == 0 {
		m.speedAttr.RemoveModifier(id)
		return
	}
	m.speedAttr.PutModifier(attribute.Modifier{ID: id, Name: name, Amount: amount, Operation: attribute.OperationMultiplyTotal, Operand: attribute.OperandValue})
}

// EffectImmune reports that minecraft:mob_effect_immunity keeps the named effect off the
// mob.
func (m *Mob) EffectImmune(name string) bool {
	return m.states != nil && m.states.MobEffectImmunity != nil && m.states.MobEffectImmunity.Immune(name)
}

// attackEffect is the effect minecraft:attack gives (AttackDescription, parser in
// BDS 1.26.60).
type attackEffect struct {
	name             string
	ticks, amplifier int32
}

// attackEffectDefault is effect_duration's default, one second.
const attackEffectDefault = 1

// parseAttackEffect reads effect_name, effect_duration and effect_amplifier. The duration is
// seconds, commandword.Infinite, or 0 when negative, turned into ticks as BDS's duration reader
// does (seconds * 20, truncated, at least 0).
func parseAttackEffect(raw json.RawMessage) attackEffect {
	var a struct {
		Name      string          `json:"effect_name"`
		Duration  json.RawMessage `json:"effect_duration"`
		Amplifier int32           `json:"effect_amplifier"`
	}
	if json.Unmarshal(raw, &a) != nil || a.Name == "" {
		return attackEffect{}
	}
	return attackEffect{name: a.Name, ticks: effectTicks(a.Duration), amplifier: a.Amplifier}
}

// effectTicks is an effect duration in seconds as ticks.
func effectTicks(raw json.RawMessage) int32 {
	if len(raw) == 0 {
		return attackEffectDefault * ticksPerSecond
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		if strings.EqualFold(s, commandword.Infinite) {
			return effect.Infinite
		}
		return 0
	}
	var secs float32
	if json.Unmarshal(raw, &secs) != nil || secs < 0 {
		return 0
	}
	return int32(secs * ticksPerSecond)
}

// meleeEffect is the attack effect of the melee goals' hit (MeleeAttackBaseGoal's
// _attemptAttackTarget, in BDS 1.26.60): after the attack, whether it landed or
// not, a target that is a mob or player and does not block it gets the effect. Runs: Apply.
func (m *Mob) meleeEffect(target behavior.ID) {
	a := m.attackEffect
	if a.name == "" {
		return
	}
	h, ok := m.effectHooks()
	if !ok {
		return
	}
	id, ok := h.EffectID(a.name)
	if !ok {
		return
	}
	h.MeleeEffect(m, target, effect.Instance{ID: id, Amplifier: a.amplifier, Duration: a.ticks})
}

// effectComponent is the prefix of the component names an active effect gives a mob for
// has_component filters, such as "minecraft:effect.weakness": vanilla's zombie villager cure
// tests it, so BDS counts a mob's effects as components.
const effectComponent = "minecraft:effect."

// hasEffectNamed reports whether the mob has the effect with the name.
func (m *Mob) hasEffectNamed(name string) bool {
	h, ok := m.effectHooks()
	if !ok {
		return false
	}
	id, ok := h.EffectID(name)
	return ok && m.HasEffect(int(id))
}
