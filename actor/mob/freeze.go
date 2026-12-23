package mob

import (
	"math"

	"github.com/helix-bedrock/entity/attribute"

	"github.com/helix-bedrock/entity/path"
	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/helix-data/blockname"
)

// A mob freezing in powder snow, as BDS 1.26.70's freezing system (the same one as the
// player's, actor/player/player_freeze.go): while any block its box touches (shrunk by 0.001 on each side)
// is powder snow, or it has the Freezing effect, the freeze strength climbs by 1/140 a tick to
// 1, else it falls by 2/140 to 0. minecraft:freezing_immune stops it climbing (and with the
// effect it only falls); so does being on fire. At full strength the mob shakes (actor flag
// 40) and every 40 ticks takes freezing damage: 1, 1.5 with the effect (whatever its
// amplifier), times 5 with minecraft:freezing_vulnerable. While frozen at all the movement
// attribute carries the "Freeze effect" modifier, strength times -0.05. A mob that is not
// alive and not fully frozen drops to 0 at the end of the tick. Leather armour counts for
// players only.

const (
	markerFreezeImmune     = "minecraft:freezing_immune"
	markerFreezeVulnerable = "minecraft:freezing_vulnerable"
	// freezeModifierName is the movement modifier's name.
	freezeModifierName = "Freeze effect"
	// freezeSlow is the modifier per unit of strength.
	freezeSlow = -0.05
	// effectFreezing is the Freezing effect's ID.
	effectFreezing = 38
	// damageFreezing is the damage cause of freezing.
	damageFreezing = 27
	// freezeRise and freezeFall are how much the strength moves each tick.
	freezeRise = float32(1.0 / 140)
	freezeFall = float32(2.0 / 140)
	// freezeHurtEvery is how often a fully frozen mob is hurt, in ticks.
	freezeHurtEvery = 40
	// freezeDamage and freezeEffectDamage are that hurt, without and with the Freezing effect.
	freezeDamage       = 1
	freezeEffectDamage = 1.5
	// freezeVulnerable multiplies the hurt for minecraft:freezing_vulnerable.
	freezeVulnerable = 5
	// freezeEpsilon is BDS's float compare for 0 and 1.
	freezeEpsilon = 1.1920929e-07
	// freezeInset shrinks the box before looking for powder snow.
	freezeInset = 0.001
)

// FreezeStrength is how frozen the mob is, 0 to 1.
func (m *Mob) FreezeStrength() float32 { return m.freeze }

// freezeTick is the freezing system's tick for the mob. Runs: move.
func (m *Mob) freezeTick() {
	if m.v.r == nil {
		return
	}
	effect := m.HasEffect(effectFreezing)
	immune := m.hotMarkers&hotFreezeImmune != 0
	rising := FreezeRises(effect, immune, m.OnFire(), m.inPowderSnow)
	if m.freeze == 0 && !rising {
		return
	}
	if rising {
		m.freeze = min(m.freeze+freezeRise, 1)
	} else {
		m.freeze = max(m.freeze-freezeFall, 0)
	}
	if math.Abs(float64(m.freeze)) <= freezeEpsilon {
		m.freeze = 0
		m.speedAttr.RemoveModifier(freezeID)
	} else {
		m.speedAttr.PutModifier(attribute.Modifier{ID: freezeID, Name: freezeModifierName, Amount: m.freeze * freezeSlow, Operation: attribute.OperationAdd, Operand: attribute.OperandValue})
	}
	full := math.Abs(float64(m.freeze-1)) <= freezeEpsilon
	if full && m.ticks%freezeHurtEvery == 0 {
		damage := float32(freezeDamage)
		if effect && !immune {
			damage = freezeEffectDamage
		}
		if m.marker(markerFreezeVulnerable) {
			damage *= freezeVulnerable
		}
		m.do(op{kind: opHurt, n: damageFreezing, amount: damage})
	}
	m.SetFlag(state.FlagShaking, full || m.shakingComponent())
	if m.Dead() && !full {
		m.freeze = 0
		m.speedAttr.RemoveModifier(freezeID)
	}
}

// FreezeRises reports whether a mob's freeze strength climbs this tick, in BDS 1.26.70's
// order: immune mobs thaw, then the Freezing effect or powder snow climbs unless the mob is
// on fire. inSnow is only asked when the effect is missing, as BDS only looks then.
func FreezeRises(effect, immune, onFire bool, inSnow func() bool) bool {
	if immune {
		return false
	}
	if !effect && !inSnow() {
		return false
	}
	return !onFire
}

// marker reports a marker component on the mob.
func (m *Mob) marker(name string) bool { return m.states != nil && m.states.Markers[name] }

// hotMarkerBits are the markers a mob reads every tick, cached from its state set so the
// tick does not hash the marker name.
type hotMarkerBits uint8

const (
	// hotTrust is minecraft:trust.
	hotTrust hotMarkerBits = 1 << iota
	// hotFreezeImmune is minecraft:freeze_immune.
	hotFreezeImmune
)

// readHotMarkers reads the hot markers of a state set; s may be nil.
func readHotMarkers(s *state.Set) hotMarkerBits {
	var b hotMarkerBits
	if s == nil {
		return b
	}
	if s.Markers[markerTrust] {
		b |= hotTrust
	}
	if s.Markers[markerFreezeImmune] {
		b |= hotFreezeImmune
	}
	return b
}

// shakingComponent reports minecraft:is_shaking, which keeps the flag on by itself.
func (m *Mob) shakingComponent() bool {
	_, ok := m.inst.Components()["minecraft:is_shaking"]
	return ok
}

// inPowderSnow reports powder snow in any block the mob's box touches.
func (m *Mob) inPowderSnow() bool {
	box := m.body.Box
	for x := floor32(box.Min.X + freezeInset); x <= floor32(box.Max.X-freezeInset); x++ {
		for y := floor32(box.Min.Y + freezeInset); y <= floor32(box.Max.Y-freezeInset); y++ {
			for z := floor32(box.Min.Z + freezeInset); z <= floor32(box.Max.Z-freezeInset); z++ {
				if m.rt.Blocks.reg.Name(m.v.block(path.Pos{X: x, Y: y, Z: z}, 0)) == blockname.PowderSnow {
					return true
				}
			}
		}
	}
	return false
}

// DimensionBound reports minecraft:dimension_bound: no portal takes the mob.
func (m *Mob) DimensionBound() bool { return m.marker("minecraft:dimension_bound") }
