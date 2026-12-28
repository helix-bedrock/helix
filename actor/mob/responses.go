package mob

import (
	"encoding/json"
	"math"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/definition"

	"github.com/helix-bedrock/helix/game/direction"
	"github.com/helix-bedrock/helix/world"
)

// The event responses that show or sound something, as a creaking's events use them.
const (
	responsePlaySound     = "play_sound"
	responseEmitVibration = "emit_vibration"
	responseEmitParticle  = "emit_particle"
)

// responseDropItem is the event response that drops what the mob holds or wears in a slot, as
// a sheared sulfur cube drops its block.
const responseDropItem = "drop_item"

// responseStopMovement is the event response that takes a mob's motion, as a happy ghast's does when a player
// steps on it.
const responseStopMovement = "stop_movement"

// respondStopMovement runs stop_movement: level and up and down each stop unless the JSON says no.
func (m *Mob) respondStopMovement(r definition.Response) {
	j := struct {
		Horizontal bool `json:"stop_horizontal_movement"`
		Vertical   bool `json:"stop_vertical_movement"`
	}{Horizontal: true, Vertical: true}
	if len(r.Data) > 0 && json.Unmarshal(r.Data, &j) != nil {
		return
	}
	v := m.Velocity()
	if j.Horizontal {
		v.X, v.Z = 0, 0
	}
	if j.Vertical {
		v.Y = 0
	}
	m.SetVelocity(v)
}

// The numbers of an item a mob drops in front of it, those of a player's drop: it starts
// dropBelow under the mob's position, at dropForward blocks per tick the way it looks, off by
// up to dropScatter to any side.
const (
	dropBelow   = 0.5
	dropForward = 0.3
	dropScatter = 0.02
)

// respondDropItem runs drop_item: the slot is emptied and its whole stack drops in front of
// the mob. Nothing for an empty or unknown slot.
func (m *Mob) respondDropItem(r definition.Response) {
	var j struct {
		Slot string `json:"slot"`
	}
	if json.Unmarshal(r.Data, &j) != nil {
		return
	}
	slot, ok := EquipSlotByName(j.Slot)
	if !ok || m.equip[slot].Empty() {
		return
	}
	it := m.equip[slot]
	m.setEquip(slot, behavior.Item{})
	pitch, yaw := float64(m.pitch)*direction.DegToRad, float64(m.yaw)*direction.DegToRad
	turn, off := float64(m.NextFloat())*2*math.Pi, float64(m.NextFloat())*dropScatter
	p := m.body.Pos
	m.do(op{kind: opThrowItem, n: ThrownDelay, item: it, at: behavior.Vec3{X: p.X, Y: p.Y - dropBelow, Z: p.Z}, dir: behavior.Vec3{
		X: float32(-math.Sin(yaw)*math.Cos(pitch)*dropForward + math.Cos(turn)*off),
		Y: float32(-math.Sin(pitch) * dropForward),
		Z: float32(math.Cos(yaw)*math.Cos(pitch)*dropForward + math.Sin(turn)*off),
	}})
}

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
		m.PlaySoundAt(resolver{m}.Sound(j.Sound), p)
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
