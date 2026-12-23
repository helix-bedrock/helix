package mob

import (
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/path"
	"github.com/helix-bedrock/protocol/packet"
)

// The numbers of a water animal out of water.
const (
	surfacePull  = 0.1 // the fall speed gained a tick with no water a block above the feet
	flopTurn     = 360
	flopUp       = 0.5
	flopSide     = 0.2
	tadpoleUp    = 0.8
	tadpoleSide  = 0.1
	surfaceCheck = 1 // how far above the feet that water is looked for
)

// flop is how a mob throws itself about on dry land: up is its share of the mob's jump, side how
// far it goes sideways at most, in blocks a tick.
type flop struct{ up, side float32 }

// flopAbout throws the mob up and to a random side, facing a random way.
func (m *Mob) flopAbout() {
	b, r, f := &m.body, m.v.rnd, m.class.flop
	b.Vel.Y += b.JumpMultiplier(physWorld{&m.v}) * f.up
	b.Vel.X += (r.NextFloat()*2 - 1) * f.side
	b.Vel.Z += (r.NextFloat()*2 - 1) * f.side
	m.yaw = r.NextFloat() * flopTurn
	m.PlaySoundAt(flopSound, m.Pos())
	b.OnGround = false
}

// fishPreStep is a water animal's step before its AI, matching BDS: on land it flops about,
// and with no water a block above its feet it is pulled down, whatever its gravity. BDS counts
// neither squids nor guardians among the water animals.
func (m *Mob) fishPreStep() {
	if m.v.r == nil {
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
	m.flopAbout()
}

// The level sound events played here, by number.
var (
	// flopSound is the flop sound.
	flopSound = soundNumber(packet.SoundEventFlop)
)
