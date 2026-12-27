package mob

import (
	"encoding/json"
	"math"

	"github.com/helix-bedrock/entity/attribute"
	"github.com/helix-bedrock/entity/behavior"
)

// A mob's attributes as entity/attribute instances: base, range, modifiers and the value
// worked out from them, as BDS keeps them (helix-memory research note
// attributes-modifiers-1.26.70). BDS gives every mob health, absorption, knockback
// resistance, movement, underwater and lava movement, luck and follow range before its
// components are read; the ones held here are health, movement, follow range, knockback
// resistance, luck and attack damage (for a mob with the attack component). Absorption is
// held by the engine's mob (actor/player/mob_save.go); underwater, lava and flying speed and horse
// jump strength take no modifiers in vanilla and stay plain values.

// Attribute names held as instances.
const (
	// AttrAttackDamage is minecraft:attack_damage, which Strength and Weakness put their
	// modifiers on.
	AttrAttackDamage = attribute.AttackDamage
)

// BDS's ranges and defaults for the attributes every mob carries (research note, section 3).
// Helix keeps its own default health of 10 for a mob without the component.
const (
	// defaultMovementBase is movement's base before the mob's minecraft:movement component is
	// read, BDS's default for every mob: a mob whose definition has no such component (an
	// armor stand) keeps it.
	defaultMovementBase = 0.7
	// followRangeMax is follow_range's maximum; its default is DefaultFollowRange.
	followRangeMax = 2048
	// knockbackMax is knockback_resistance's maximum: 1 cancels every push.
	knockbackMax = 1
	// luckMin and luckMax are luck's range; its base is 0. Nothing in vanilla changes or reads
	// a mob's luck: only a player's luck counts, in the loot of what it kills and fishes.
	luckMin, luckMax = -1024, 1024
)

// The UUIDs of the modifiers the mob package puts on its attributes.
var (
	// sprintID is BDS's "Sprinting speed boost" on movement.
	sprintID = attribute.MustUUID("D208FC00-42AA-4AAD-9276-D5446530DE43")
	// healthBoostID is BDS's "HealthBoost" (the Health Boost effect) on health's maximum.
	healthBoostID = attribute.MustUUID("5D6F0BA2-1186-46AC-B896-C61C5CEE99CC")
	// freezeID is BDS's "Freeze effect" movement modifier. BDS saves it; Helix does not, as
	// the freezing it comes from is not saved (see Rebuilt).
	freezeID = attribute.MustUUID("F1800C58-22AA-11EB-ADC1-0242AC120002")
	// boostID is BDS's "Boosting speed boost" movement modifier (minecraft:boostable). BDS
	// saves it; Helix does not, as the boost's timer is not saved (see Rebuilt).
	boostID = attribute.MustUUID("D984A847-60C7-423F-94C5-D2F902057847")
)

// healthBoostName is the Health Boost modifier's name, as BDS labels it.
const healthBoostName = "HealthBoost"

// newHealth is the health attribute at full health hp: free (hurts and heals set it).
func newHealth(hp float32) attribute.Instance {
	return attribute.New(attribute.Health, 0, hp, hp, true)
}

// newBoundlessHealth is the health attribute of a mob no health component can come to, such as an NPC.
func newBoundlessHealth() attribute.Instance {
	return attribute.New(attribute.Health, 0, boundlessHealth, math.MaxFloat32, true)
}

// newMovement is the movement attribute before the mob's component is read: BDS's base of
// 0.7.
func newMovement() attribute.Instance {
	return attribute.New(attribute.Movement, 0, defaultMovementBase, math.MaxFloat32, false)
}

// newFollowRange is follow_range at BDS's default.
func newFollowRange() attribute.Instance {
	return attribute.New(attribute.FollowRange, 0, DefaultFollowRange, followRangeMax, false)
}

// newKnockback is knockback_resistance at none.
func newKnockback() attribute.Instance {
	return attribute.New(attribute.KnockbackResistance, 0, 0, knockbackMax, false)
}

// newAttack is attack_damage before the attack component is read: 0, its range that one
// value. BDS's player registers attack damage with its minimum, default and maximum the
// same; a mob's range is taken to be its damage the same way (BDS reads the value and then
// runs Strength and Weakness on it, so a wider range would apply them twice: not seen).
func newAttack() attribute.Instance {
	return attribute.New(AttrAttackDamage, 0, 0, 0, false)
}

// newLuck is luck at BDS's base of 0.
func newLuck() attribute.Instance {
	return attribute.New(attribute.Luck, luckMin, 0, luckMax, false)
}

// setHealthRange sets the health attribute from a component or roll: full health v and the
// maximum v before Health Boost. As in BDS a mob at full health gets the new full health,
// and a hurt one keeps its health, cut to the new maximum: taming a hurt wolf does not heal
// it.
func (m *Mob) setHealthRange(v float32) {
	was, full := m.hp.Value(), m.hp.Value() == m.hp.Max()
	m.hp.SetRange(0, v, v)
	if !full {
		m.hp.SetValue(was)
	}
}

// setHealthMax sets health's maximum before Health Boost to v without healing: health above
// the new maximum is cut to it.
func (m *Mob) setHealthMax(v float32) {
	was := m.hp.Value()
	m.hp.SetRange(0, v, v)
	m.hp.SetValue(was)
}

// KnockbackResistance is the knockback_resistance attribute's value: 0 takes every push,
// 1 none.
func (m *Mob) KnockbackResistance() float32 { return m.knockback.Value() }

// readKnockback sets knockback_resistance's base from the component's value (its lowest,
// as BDS reads a range there), 0 without the component.
func (m *Mob) readKnockback(raw json.RawMessage) {
	base := float32(0)
	if raw != nil {
		var a struct {
			Value json.RawMessage `json:"value"`
		}
		var rg behavior.Range[float32]
		if json.Unmarshal(raw, &a) == nil && a.Value != nil && rg.UnmarshalJSON(a.Value) == nil {
			base = rg.Min
		}
	}
	m.knockback.SetBase(base)
}

// AttributeInstance is the mob's attribute with the name, for the engine's save, its debug
// views and its own sources of modifiers: health, movement, follow range, knockback
// resistance, luck and attack damage (only with the attack component). Nil for any other. The instance stays the mob's: change it only
// from the mob's region, outside its think.
func (m *Mob) AttributeInstance(name string) *attribute.Instance {
	switch name {
	case attribute.Health:
		return &m.hp
	case attribute.Movement:
		return &m.speedAttr
	case attribute.FollowRange:
		return &m.followRange
	case attribute.KnockbackResistance:
		return &m.knockback
	case attribute.Luck:
		return &m.luck
	case AttrAttackDamage:
		if m.hasAttack {
			return &m.attack
		}
	}
	return nil
}

// InstanceNames are the names AttributeInstance answers, in the order BDS lists a mob's
// attributes in its save (luck first, as the bastion structure files hold them; where attack
// damage goes in that order was not seen, it is written last).
func InstanceNames() []string {
	return []string{attribute.Luck, attribute.Health, attribute.KnockbackResistance, attribute.Movement, attribute.FollowRange, AttrAttackDamage}
}

// Rebuilt reports a movement modifier the mob puts back from its own state each tick and
// never saves: freezing and boosting, whose freeze strength and boost timer are not saved. A
// save's modifier with one of these IDs (BDS saves both) is dropped at load, so a mob that
// loads thawed or unboosted is not left slowed or sped up for good.
func Rebuilt(id attribute.UUID) bool { return id == freezeID || id == boostID }
