package mob

import (
	"encoding/json"
	"math"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/helix/world"
)

// The event responses that show or sound something, as a creaking's events use them.
const (
	responsePlaySound     = "play_sound"
	responseEmitVibration = "emit_vibration"
	responseEmitParticle  = "emit_particle"
)

// ParticleTypeEnv is what an engine that shows BDS's particle types by name implements on its
// Env, for the emit_particle response.
type ParticleTypeEnv interface {
	// ParticleType shows the named particle type ("creakingcrumble") at p. Runs: Apply.
	ParticleType(r *world.Region, name string, p behavior.Vec3)
}

// respondEffect runs play_sound, emit_vibration and emit_particle. BDS plays the sound at the
// block the mob is in, as one of the mob's own sounds; the vibration and the particle are at
// the mob.
func (m *Mob) respondEffect(r definition.Response) {
	var j struct {
		Sound     string `json:"sound"`
		Vibration string `json:"vibration"`
		Particle  string `json:"particle"`
	}
	if json.Unmarshal(r.Data, &j) != nil {
		return
	}
	p := m.body.Pos
	switch r.Name {
	case responsePlaySound:
		at := behavior.Vec3{
			X: float32(math.Floor(float64(p.X))), Y: float32(math.Floor(float64(p.Y))), Z: float32(math.Floor(float64(p.Z))),
		}
		m.PlaySoundAt(resolver{m}.Sound(j.Sound), at)
	case responseEmitVibration:
		if j.Vibration != "" {
			m.postGameEvent(j.Vibration, p)
		}
	case responseEmitParticle:
		if j.Particle != "" {
			m.do(op{kind: opParticleType, name: j.Particle, at: behavior.Vec3{X: p.X, Y: p.Y + m.body.Height/2, Z: p.Z}})
		}
	}
}
