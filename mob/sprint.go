package mob

import (
	"github.com/helix-bedrock/entity/attribute"
	"github.com/helix-bedrock/entity/behavior"
)

// Sneaking, sprinting and the movement attribute's modifiers (ocelotattack's Prowler).
// In BDS 1.26.60 sneaking sets actor flag 1; sprinting sets flag 3 and adds or removes the "Sprinting speed boost" modifier
// (UUID D208FC00-42AA-4AAD-9276-D5446530DE43, 0.3, multiply total, on the current value) on
// the movement attribute, which works its value out as BDS does (entity/attribute).

// flagSneaking matches BDS's actor flag.
const flagSneaking = 1

// sprintModifier matches BDS's speed boost: "Sprinting speed boost", 0.3 multiply total on
// the value, never saved.
func sprintModifier() attribute.Modifier {
	return attribute.Modifier{ID: sprintID, Name: "Sprinting speed boost", Amount: 0.3, Operation: attribute.OperationMultiplyTotal, Operand: attribute.OperandValue}
}

// SetSneaking implements behavior.Prowler.
func (m *Mob) SetSneaking(on bool) { m.SetFlag(flagSneaking, on) }

// Sneaking reports the sneaking actor flag.
func (m *Mob) Sneaking() bool { return m.flags.Has(flagSneaking) }

// SetSprinting implements behavior.Prowler.
func (m *Mob) SetSprinting(on bool) {
	m.SetFlag(behavior.FlagSprinting, on)
	if on {
		m.speedAttr.AddModifier(sprintModifier())
	} else {
		m.speedAttr.RemoveModifier(sprintID)
	}
}
