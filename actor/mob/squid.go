package mob

import (
	"math"

	"github.com/helix-bedrock/helix/game/direction"
)

// The squid motion numbers.
const (
	squidSteer    = 0.22 // the velocity moves this share of the way to the swim direction a tick
	squidTurn     = 0.1  // the body turns this share of the way to the movement a tick
	squidGravity  = 0.08 // out of water
	squidAirDrag  = 0.98
	squidParticle = 3 // random floats the move particle draws after its chance
)

// squidPreStep is SquidPreAiStepSystem: a squid's strafe and up input are cleared before
// its AI runs, so only the swim direction moves it sideways.
func (m *Mob) squidPreStep() {
	if m.body.Squid {
		m.body.Input.X, m.body.Input.Y = 0, 0
	}
}

// squidStep is the server half of BDS's squid movement: in water the
// velocity eases toward the swim direction, out of it the squid stops and sinks; the body
// then turns toward the movement. Levitation (effect 24) counts as out of water for the
// velocity; mobs have no effects yet, so it never applies. The tentacle animation is the
// client's.
func (m *Mob) squidStep() {
	if !m.body.Squid {
		return
	}
	in := m.body.WasInWater
	v := &m.body.Vel
	if in {
		v.X += (m.swimDir.X - v.X) * squidSteer
		v.Y += (m.swimDir.Y - v.Y) * squidSteer
		v.Z += (m.swimDir.Z - v.Z) * squidSteer
	} else {
		v.X, v.Z = 0, 0
		m.swimDir.Y = 0
		v.Y = (v.Y - squidGravity) * squidAirDrag
	}
	dir := m.swimDir
	if in {
		dir = *v
	}
	h := float32(math.Sqrt(float64(dir.X*dir.X + dir.Z*dir.Z)))
	yaw := m.bodyYaw + (float32(-math.Atan2(float64(dir.X), float64(dir.Z)))*direction.RadToDeg-m.bodyYaw)*squidTurn
	m.bodyYaw, m.yaw = yaw, yaw
	m.squidPitch += (float32(-math.Atan2(float64(h), float64(dir.Y)))*direction.RadToDeg - m.squidPitch) * squidTurn
	m.pitch = m.squidPitch
	if in {
		m.squidMoveParticle(h)
	}
}

// squidMoveParticle makes the move particle's draws on the level's random: its chance is
// the horizontal speed. The particle itself (minecraft:squid_move_particle) is not sent.
func (m *Mob) squidMoveParticle(speed float32) {
	r := m.v.rnd
	if speed <= r.NextFloat() {
		return
	}
	for range squidParticle {
		r.NextFloat()
	}
}
