package mob

import (
	"encoding/json"
	"math"

	"github.com/helix-bedrock/entity/attribute"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/componentname"
)

// Rolled attributes, as BDS 1.26.60 sets a mob's attributes from its definition when it is
// spawned, born or its definition changes (not when loaded): the attribute's limits are the
// component's (a range value's range_min and range_max, then max when given), the value is
// range_min + nextFloat × (range_max − range_min) clamped to them, and health is rounded and
// becomes the maximum too. So no two horses run, jump or take hits alike. Helix rolls the
// attributes it keeps per mob (health, movement, horse jump strength) when their component
// first appears or changes; BDS also reapplies them on every definition change, which is
// not done (refine later). A saved or inherited value replaces the roll (RestoreAttribute).

// The rolled attributes, by index.
const (
	rollHealth = iota
	rollMovement
	rollJump
	rollCount
)

// rollName is the attribute's name by index.
func rollName(k int) string {
	switch k {
	case rollHealth:
		return attribute.Health
	case rollMovement:
		return attribute.Movement
	default:
		return attribute.JumpStrength
	}
}

// rollIndex is the index of an attribute's name, -1 for one that is not rolled.
func rollIndex(name string) int {
	for k := range rollCount {
		if rollName(k) == name {
			return k
		}
	}
	return -1
}

// rolledAttr is one rolled attribute's component and a value waiting to replace its roll.
type rolledAttr struct {
	def     json.RawMessage
	pending float32
	has     bool
}

// attrLimits are an attribute component's value range and its limits.
type attrLimits struct{ lo, hi, min, max float32 }

// limits reads an attribute component: the value (a number or a range) and its limits,
// the range's ends, with max replacing the upper one when given.
func limits(raw json.RawMessage) (attrLimits, bool) {
	var a struct {
		Value json.RawMessage `json:"value"`
		Max   *float32        `json:"max"`
	}
	if raw == nil || json.Unmarshal(raw, &a) != nil || a.Value == nil {
		return attrLimits{}, false
	}
	var rg behavior.Range[float32]
	if rg.UnmarshalJSON(a.Value) != nil {
		return attrLimits{}, false
	}
	l := attrLimits{lo: rg.Min, hi: rg.Max, min: 0, max: math.MaxFloat32}
	if rg.Min != rg.Max {
		l.min, l.max = rg.Min, rg.Max
	}
	if a.Max != nil {
		l.max = *a.Max
	}
	l.min, l.max = min(l.min, l.max), max(l.min, l.max)
	return l, true
}

// roll gives attribute k its value when its component is new or changed: the pending value
// when there is one, else a draw. False when nothing changed.
func (m *Mob) roll(k int, raw json.RawMessage) (float32, bool) {
	a := &m.rolled[k]
	if raw == nil {
		a.def = nil
		return 0, false
	}
	if string(raw) == string(a.def) && !a.has {
		return 0, false
	}
	a.def = raw
	l, ok := limits(raw)
	if !ok {
		return 0, false
	}
	if a.has {
		a.has = false
		return a.pending, true
	}
	v := min(max(l.lo+m.NextFloat()*(l.hi-l.lo), l.min), l.max)
	if k == rollHealth {
		v = float32(math.Round(float64(v)))
	}
	if bl := m.blends[k]; bl.on {
		m.blends[k] = attrBlend{}
		v = m.blended(bl, v, l)
	}
	return v, true
}

// RestoreAttribute puts a saved value of a rolled attribute (movement, horse jump strength;
// health goes through Restore) in place of the roll at the mob's next read of its
// components. Runs: before the mob is in the world, or from its region.
func (m *Mob) RestoreAttribute(name string, v float32) {
	if k := rollIndex(name); k >= 0 {
		m.rolled[k] = rolledAttr{def: m.rolled[k].def, pending: v, has: true}
	}
}

// BaseSpeed is the movement attribute before its modifiers, as saves keep it.
func (m *Mob) BaseSpeed() float32 { return m.speedAttr.Base() }

// attrValue is the mob's value of a rolled attribute, false when it has none.
func (m *Mob) attrValue(k int) (float32, bool) {
	if a := m.rolled[k]; a.has {
		return a.pending, true
	}
	if m.rolled[k].def == nil {
		return 0, false
	}
	switch k {
	case rollHealth:
		return m.hp.DefaultMax(), true
	case rollMovement:
		return m.speedAttr.Base(), true
	default:
		return m.jumpStrength, true
	}
}

// attrBlend is what a baby keeps of its parents for one attribute until its components are
// read and the attribute is rolled (blended).
type attrBlend struct {
	on, ranged bool
	// a and b are the parents' values, has the ones they have.
	a, b       float32
	hasA, hasB bool
}

// blendSpread is the part of the attribute's range a ranged blend may move the baby by on
// each side, past the gap between its parents.
const blendSpread = 0.15

// blended is BDS 1.26.60's createBornActor blend of attribute k into own, the baby's rolled
// value. A parent-centric attribute (minecraft:offspring's
// parent_centric_attribute_blending) is drawn around the parents' mean, clamped into the
// baby's limits: mean + ((r1+r2+r3)/3 − 0.5) × (|a−b| + 2 × 0.15 × (max−min)), reflected back
// inside when past an end, unchanged when the limits are one value. Any other is the mean of
// the parents' and the baby's own (of one parent's and its own with one parent).
func (m *Mob) blended(bl attrBlend, own float32, l attrLimits) float32 {
	a, b := bl.a, bl.b
	switch {
	case !bl.hasA && !bl.hasB:
		return own
	case !bl.hasA:
		a = b
	case !bl.hasB:
		b = a
	}
	if !bl.ranged {
		if bl.hasA && bl.hasB {
			return (a + b + own) / 3
		}
		return (a + own) * 0.5
	}
	lo, hi := l.min, l.max
	if math.Abs(float64(hi-lo)) <= 1.0/(1<<23) {
		return own
	}
	a, b = min(max(a, lo), hi), min(max(b, lo), hi)
	spread := (hi - lo) * blendSpread
	r := (m.NextFloat() + m.NextFloat() + m.NextFloat()) / 3
	v := (r-0.5)*(spread+spread+float32(math.Abs(float64(a-b)))) + (a+b)*0.5
	if v > hi {
		return hi - (v - hi)
	}
	if v < lo {
		return lo + (lo - v)
	}
	return v
}

// The zombie family's random spawn bonus, BDS 1.26.70 (helix-memory research note
// attributes-modifiers-1.26.70, section 6.1): a zombie, husk or drowned that the world spawns
// gets a little knockback resistance and, sometimes, a longer follow range, both saved with
// it. Zombie villagers and piglins get none. BDS has no leader or reinforcement bonus.

// spawnBonusID is BDS's UUID of the "RandomSpawnBonus" modifiers, one on each attribute.
var spawnBonusID = attribute.MustUUID("C30FCD33-1E56-46A0-B46E-D73DDF6972FD")

// SpawnBonusName is the spawn bonus modifiers' name, as BDS labels them.
const SpawnBonusName = "RandomSpawnBonus"

// The spawn bonus numbers.
const (
	// SpawnBonusKnockback is the most knockback resistance the bonus adds (times a random
	// 0 to 1).
	SpawnBonusKnockback = 0.05
	// SpawnBonusRange is the follow range roll's scale: a random 0 to 1 times it, kept only
	// above spawnBonusRangeMin, multiplies the range by one plus itself.
	SpawnBonusRange    = 1.5
	spawnBonusRangeMin = 1.0
)

// AddSpawnBonus gives a zombie, husk or drowned BDS's random spawn bonus: knockback
// resistance plus a random 0 to 0.05 (add, on the value), then a roll of 0 to 1.5 that, when
// above 1, multiplies the follow range by one plus the roll (multiply total). Both modifiers
// are saved. Other types are left as they are. BDS gives it when a mob is initialised as
// spawned; Helix gives it to the world's natural spawns only (whether /summon and spawn
// eggs count in BDS was not read). Runs: the mob's region, before it is in the world.
func (m *Mob) AddSpawnBonus() {
	if !m.class.spawnBonus {
		return
	}
	m.knockback.PutModifier(attribute.Modifier{
		ID: spawnBonusID, Name: SpawnBonusName, Amount: m.rnd.NextFloat() * SpawnBonusKnockback,
		Operation: attribute.OperationAdd, Operand: attribute.OperandValue, Saved: true,
	})
	if r := m.rnd.NextFloat() * SpawnBonusRange; r > spawnBonusRangeMin {
		m.followRange.PutModifier(attribute.Modifier{
			ID: spawnBonusID, Name: SpawnBonusName, Amount: r,
			Operation: attribute.OperationMultiplyTotal, Operand: attribute.OperandValue, Saved: true,
		})
	}
}

// HasSpawnEggInteraction reports minecraft:spawn_egg_interaction.
func (m *Mob) HasSpawnEggInteraction() bool {
	return m.states != nil && m.states.Markers[componentname.SpawnEggInteraction]
}
