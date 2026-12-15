package mob

import (
	"github.com/helix-bedrock/entity/attribute"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/entity/state"
)

// Read-only views of the mob's live state for the engine's mob info debug view: the same
// numbers the mob's own logic uses, gathered without allocating.

// Attribute names the mob info view lists that are not read elsewhere in this package.
const (
	// attrUnderwater, attrLava, attrFlying and attrFollow are the attribute components of
	// the mob's speed under water, in lava, in the air and its follow range.
	attrUnderwater = "minecraft:underwater_movement"
	attrLava       = "minecraft:lava_movement"
	attrFlying     = "minecraft:flying_speed"
	attrFollow     = "minecraft:follow_range"
	// attrAttack is the attack component, whose damage range the view lists as the attack
	// damage.
	attrAttack = "minecraft:attack"
	// attrStrength is minecraft:strength, kept in actor data 75 and 76 (horse.go).
	attrStrength = "minecraft:strength"
)

// AttributeInfo is one attribute of a mob as its logic uses it now.
type AttributeInfo struct {
	// Name is the attribute's component name, such as "minecraft:movement".
	Name string
	// Value is the attribute's current value (with modifiers, such as effects); Base the
	// value before modifiers (Value when the attribute takes none; for health, the health
	// at full before Health Boost).
	Value, Base float32
	// Min and Max are the attribute's range; HasMax is false when it has no finite maximum
	// (Min is then 0).
	Min, Max float32
	// HasMax says Min and Max are a real range.
	HasMax bool
	// Modifiers are the modifiers on the attribute, nil for one Helix keeps as a plain
	// value. Shared with the mob: read them before the mob changes again, never change them.
	Modifiers []attribute.Modifier
}

// AppendAttributes appends the attributes the mob has, as its logic uses them: health and
// movement, underwater, lava and flying speed when its components list them, follow range
// and knockback resistance (which every mob carries, as in BDS), the attack's damage range,
// jump strength and strength when it has them, and luck last. Health, movement, follow
// range, knockback resistance and luck carry their modifiers. Runs: the mob's region;
// allocates only when dst grows.
func (m *Mob) AppendAttributes(dst []AttributeInfo) []AttributeInfo {
	dst = append(dst,
		instanceInfo(&m.hp, true),
		instanceInfo(&m.speedAttr, false),
	)
	var listed map[string]state.AttributeConfig
	if m.states != nil {
		listed = m.states.Attributes
	}
	if cfg, ok := listed[attrUnderwater]; ok {
		dst = append(dst, attributeOf(attrUnderwater, m.underwaterSpeed, cfg))
	}
	if cfg, ok := listed[attrLava]; ok {
		dst = append(dst, attributeOf(attrLava, m.lavaSpeed, cfg))
	}
	if cfg, ok := listed[attrFlying]; ok {
		dst = append(dst, attributeOf(attrFlying, m.body.AirSpeed, cfg))
	}
	dst = append(dst, instanceInfo(&m.followRange, true), instanceInfo(&m.knockback, true))
	if m.hasAttack {
		dst = append(dst, AttributeInfo{Name: attrAttack, Value: m.attack.Value(), Base: m.attack.Base(), Min: m.attackMin, Max: m.attack.Max(), HasMax: true})
	}
	if m.hasJumpStrength {
		dst = append(dst, AttributeInfo{Name: attrJump, Value: m.jumpStrength, Base: m.jumpStrength, Max: m.jumpStrengthMax, HasMax: m.jumpStrengthMax > 0})
	}
	if v, ok := m.lookupInt(dataStrength); ok {
		mx, _ := m.lookupInt(dataStrengthMax)
		dst = append(dst, AttributeInfo{Name: attrStrength, Value: float32(v), Base: float32(v), Max: float32(mx), HasMax: mx > 0})
	}
	return append(dst, instanceInfo(&m.luck, true))
}

// instanceInfo is an attribute instance as the view lists it; hasMax false for one whose
// maximum is unbounded (movement).
func instanceInfo(a *attribute.Instance, hasMax bool) AttributeInfo {
	return AttributeInfo{Name: a.Name(), Value: a.Value(), Base: a.Base(), Min: a.Min(), Max: a.Max(), HasMax: hasMax, Modifiers: a.Modifiers()}
}

// AppendStack appends the mob's definition group stack after its base components (Stack's
// entries) to dst and returns it, allocating only when dst grows. Runs: the mob's region.
func (m *Mob) AppendStack(dst []definition.StackEntry) []definition.StackEntry {
	return m.inst.AppendStack(dst)
}

// attributeOf is an attribute that takes no modifiers in Helix: its value is its base, its
// maximum the component's max when it gives one.
func attributeOf(name string, v float32, cfg state.AttributeConfig) AttributeInfo {
	return AttributeInfo{Name: name, Value: v, Base: v, Max: cfg.Max, HasMax: cfg.Max > 0}
}

// Age is the mob's minecraft:ageable age in ticks (below 0 for a baby, counting up to 0 as
// it grows) and whether growth is paused; false when the mob is not ageable.
func (m *Mob) Age() (age int32, paused, ok bool) {
	if m.states == nil || m.states.Ageable == nil {
		return 0, false, false
	}
	return m.states.Ageable.Age(), m.states.Ageable.Paused(), true
}

// SkinID is the mob's skin ID, found as Variant is: its actor data, else minecraft:skin_id's
// value, 0 without either.
func (m *Mob) SkinID() int32 { return m.intValue(state.DataSkinID, "minecraft:skin_id") }
