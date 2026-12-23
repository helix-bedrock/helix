package mob

import (
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/path"

	"github.com/helix-bedrock/helix-data/entityname"
)

// The numbers of a water animal out of water.
const (
	surfacePull  = 0.1 // the fall speed gained a tick with no water a block above the feet
	flopSound    = 114
	flopTurn     = 360
	flopUp       = 0.5
	flopSide     = 0.2
	tadpoleUp    = 0.8
	tadpoleSide  = 0.1
	surfaceCheck = 1 // how far above the feet that water is looked for
)

// flopOf gives how far a water animal flops up and sideways on land; ok is false for the
// mobs BDS does not count as water animals (squids and guardians among them).
func flopOf(typ string) (up, side float32, ok bool) {
	switch typ {
	case "minecraft:cod", "minecraft:salmon", entityname.Tropicalfish, "minecraft:pufferfish", entityname.Dolphin:
		return flopUp, flopSide, true
	case entityname.Tadpole:
		return tadpoleUp, tadpoleSide, true
	}
	return 0, 0, false
}

// fishPreStep is a water animal's step before its AI, matching BDS: on land it flops about,
// and with no water a block above its feet it is pulled down, whatever its gravity.
func (m *Mob) fishPreStep() {
	up, side, ok := flopOf(m.typ)
	if !ok || m.v.r == nil {
		return
	}
	b := &m.body
	if !b.OnGround || b.WasInWater {
		above := path.Pos{X: floor32(b.Pos.X), Y: floor32(b.Pos.Y + surfaceCheck), Z: floor32(b.Pos.Z)}
		w := pathWorld{&m.v}
		if w.Info(w.Liquid(above)).Material != path.MaterialWater && !m.HasEffect(behavior.EffectLevitation) {
			b.Vel.Y -= surfacePull
		}
		return
	}
	r := m.v.rnd
	b.Vel.Y += b.JumpMultiplier(physWorld{&m.v}) * up
	b.Vel.X += (r.NextFloat()*2 - 1) * side
	b.Vel.Z += (r.NextFloat()*2 - 1) * side
	m.yaw = r.NextFloat() * flopTurn
	m.PlaySoundAt(flopSound, m.Pos())
	b.OnGround = false
}
