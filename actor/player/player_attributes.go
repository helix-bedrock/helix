package player

import (
	"maps"
	"math"
	"slices"

	"github.com/helix-bedrock/entity/attribute"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/nbtkey"
)

// attributeDef is one of a player's attributes as BDS 1.26.60 defines it.
type attributeDef struct {
	// name is the attribute's name, such as "minecraft:health".
	name string
	// min, max and def are its range and default value, as BDS sends them at join.
	min, max, def float32
	// saved marks an attribute BDS keeps in the player's data.
	saved bool
	// free marks an attribute whose value changes by itself (health, hunger, experience):
	// with no modifier on its value it keeps what it is (entity/attribute's Instance).
	free bool
}

// playerAttributes are a player's attributes in the order BDS 1.26.60 sends them at join;
// saved marks the ones it keeps in the player's data.
var playerAttributes = [...]attributeDef{
	{attribute.Health, 0, 20, 20, true, true},
	{attribute.FollowRange, 0, 2048, 16, false, false},
	{attribute.KnockbackResistance, -2, 1, 0, false, false},
	{attribute.Movement, 0, math.MaxFloat32, 0.1, true, false},
	{attribute.UnderwaterMovement, 0, math.MaxFloat32, 0.02, false, false},
	{attribute.LavaMovement, 0, math.MaxFloat32, 0.02, false, false},
	{attribute.AttackDamage, 1, 1, 1, true, false},
	{attribute.Absorption, 0, 16, 0, false, true},
	{attribute.Luck, -1024, 1024, 0, false, false},
	{attribute.FrictionModifier, 0, 256, 1, false, false},
	{attribute.Bounciness, 0, 1, 0, false, false},
	{attribute.AirDragModifier, 0, 256, 1, false, false},
	{attribute.Hunger, 0, 20, 20, true, true},
	{attribute.Saturation, 0, 20, 5, true, true},
	{attribute.Exhaustion, 0, 20, 0, true, true},
	{attribute.Level, 0, 24791, 0, true, true},
	{attribute.Experience, 0, 1, 0, true, true},
}

// Indexes into playerAttributes of the attributes gameplay changes.
const (
	// attrHealth is minecraft:health.
	attrHealth = 0
	// attrKnockbackResistance is minecraft:knockback_resistance.
	attrKnockbackResistance = 2
	// attrMovement is minecraft:movement.
	attrMovement = 3
	// attrAttackDamage is minecraft:attack_damage.
	attrAttackDamage = 6
	// attrAbsorption is minecraft:absorption.
	attrAbsorption = 7
	// attrLuck is minecraft:luck: what the loot of a player's kills and catches counts.
	attrLuck = 8
	// attrFriction, attrBounciness and attrAirDrag are how the body slides, bounces and falls.
	attrFriction   = 9
	attrBounciness = 10
	attrAirDrag    = 11
	// attrHunger, attrSaturation and attrExhaustion are the food attributes.
	attrHunger     = 12
	attrSaturation = 13
	attrExhaustion = 14
)

// attrMovementName is the movement speed attribute's name.
const attrMovementName = attribute.Movement

// attrKnockbackResistanceName is the knockback resistance attribute's name, which armour
// with knockback resistance puts its modifiers on.
const attrKnockbackResistanceName = attribute.KnockbackResistance

// attrAttackDamageName is the attack damage attribute's name, which Strength and Weakness
// put their modifiers on.
const attrAttackDamageName = attribute.AttackDamage

// attributeIndex returns the index of the player attribute with the name.
func attributeIndex(name string) (int, bool) {
	for i, d := range playerAttributes {
		if d.name == name {
			return i, true
		}
	}
	return 0, false
}

// Attributes are a player's attributes, in playerAttributes' order: each an attribute
// instance with its base, range, modifiers (effects') and current value. Runs: owner of the
// player's entity.
type Attributes [len(playerAttributes)]attribute.Instance

// DefaultAttributes returns BDS's attributes of a new player.
func DefaultAttributes() Attributes {
	var a Attributes
	for i, d := range playerAttributes {
		a[i] = attribute.New(d.name, d.min, d.def, d.max, d.free)
	}
	return a
}

// load reads the values BDS saved in the player's "Attributes" list, as BDS loads them
// (entity/attribute's Restore): each key only when present, a saved maximum only lowering
// the live one, the value cut to the maximum, the saved modifiers put back. An entry without
// a Base is skipped.
func (a *Attributes) load(data map[string]any) {
	list, ok := data[nbtkey.Attributes].([]any)
	if !ok {
		return
	}
	for _, e := range list {
		m, ok := e.(map[string]any)
		if !ok {
			continue
		}
		name, _ := m[nbtkey.Name].(string)
		i, ok := attributeIndex(name)
		if !ok {
			continue
		}
		s := savedAttribute(m)
		if s.Has&attribute.HasBase == 0 {
			continue
		}
		a[i].Restore(s)
	}
}

// get returns attribute i's current value.
func (a *Attributes) get(i int) float32 { return a[i].Value() }

// set sets attribute i's current value, clamped to its range as BDS clamps it; false if
// that changed nothing.
func (a *Attributes) set(i int, v float32) bool { return a[i].SetValue(v) }

// moved reports whether attribute i's value or maximum differs from v and mx, what they
// were before a change: only then has the client anything new to be sent (Strength's
// modifier on a player's attack damage, whose range is one value, moves nothing).
func (a *Attributes) moved(i int, v, mx float32) bool {
	return a[i].Value() != v || a[i].Max() != mx
}

// maximum returns the most attribute i can be: its maximum before modifiers (the
// definition's, or the Tune limit) with what modifiers (Health Boost) add.
func (a *Attributes) maximum(i int) float32 { return a[i].Max() }

// save writes the attributes BDS saves, as it writes them, into the player's data. Entries
// already in a saved list are written over key by key, so keys Helix does not use yet
// (TemporalBuffs) are kept. The
// list is a new one: an earlier save may still be on its way to the store.
func (a *Attributes) save(data map[string]any) {
	if list, ok := data[nbtkey.Attributes].([]any); ok {
		data[nbtkey.Attributes] = a.updated(list)
		return
	}
	list := make([]any, 0, len(playerAttributes))
	for i, d := range playerAttributes {
		if d.saved {
			list = append(list, attributeEntry(&a[i]))
		}
	}
	data[nbtkey.Attributes] = list
}

// updated returns a copy of a list loaded with the player with the saved attributes in it.
func (a *Attributes) updated(list []any) []any {
	list = slices.Clone(list)
	for at, e := range list {
		m, ok := e.(map[string]any)
		if !ok {
			continue
		}
		name, _ := m[nbtkey.Name].(string)
		i, ok := attributeIndex(name)
		if !ok || !playerAttributes[i].saved {
			continue
		}
		m = maps.Clone(m)
		delete(m, attrKeyModifiers)
		maps.Copy(m, attributeEntry(&a[i]))
		list[at] = m
	}
	return list
}

// list returns the attributes as UpdateAttributes carries them.
func (a *Attributes) list() []protocol.Attribute {
	out := make([]protocol.Attribute, len(playerAttributes))
	for i := range playerAttributes {
		out[i] = a.entry(i)
	}
	return out
}

// entry returns attribute i as UpdateAttributes carries it.
func (a *Attributes) entry(i int) protocol.Attribute {
	d := playerAttributes[i]
	return protocol.Attribute{
		AttributeValue: protocol.AttributeValue{Name: d.name, Value: a[i].Value(), Min: d.min, Max: a.maximum(i)},
		DefaultMin:     d.min, DefaultMax: d.max, Default: d.def,
	}
}
