package mob

import (
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/entityname"
)

// The mob's side of aquatic_charge_attack (behavior.AquaticCharger).

// defaultMovementAttribute is the speed of a mob with neither movement attribute.
const defaultMovementAttribute = 0.1

// InBoat implements behavior.AquaticCharger: a rides a boat.
func (m *Mob) InBoat(a behavior.Actor) bool {
	if a == nil {
		return false
	}
	v := a.Vehicle()
	if v == behavior.NoID || m.v.r == nil {
		return false
	}
	b := m.rt.Env.Actor(m.v.r, v)
	if b == nil {
		return false
	}
	return IsBoat(b.Type())
}

// IsBoat reports whether the entity type is a boat, with a chest or without.
func IsBoat(typ string) bool { return typ == entityname.Boat || typ == entityname.ChestBoat }

// WasInWater implements behavior.AquaticCharger: a is in water.
func (m *Mob) WasInWater(a behavior.Actor) bool {
	w, ok := a.(interface{ InWater() bool })
	return ok && w.InWater()
}

// MovementAttribute implements behavior.AquaticCharger: the mob's speed in water, its speed
// on land when it has none, and the default with neither.
func (m *Mob) MovementAttribute() float32 {
	switch {
	case m.underwaterSpeed > 0:
		return m.underwaterSpeed
	case m.speedAttr.Value() > 0:
		return m.speedAttr.Value()
	}
	return defaultMovementAttribute
}

// markerMountBreathing is minecraft:underwater_mount_breathing.
const markerMountBreathing = "minecraft:underwater_mount_breathing"

// UnderwaterMountBreathing reports minecraft:underwater_mount_breathing: the mob's riders
// lose no air under water.
func (m *Mob) UnderwaterMountBreathing() bool { return m.marker(markerMountBreathing) }
