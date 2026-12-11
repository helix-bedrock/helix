package player

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/protocol/packet"

	"github.com/helix-bedrock/helix-data/entityname"
)

// The iron golem's own attack and hurt, matching BDS:
//
//   - every attack, hit or not, plays the throw sound at the golem;
//   - a hit also throws the target up by 0.4, scaled by what its knockback
//     resistance lets through, on top of the normal knockback;
//   - when a hurt moves its health into another quarter (under 25, 50, 75 or
//     above), it plays the crack sound; the client draws the cracks from its health.
//
// The damage (7 to 21) is its minecraft:attack, as vanilla's data has it.

const (
	golemLift       = 0.4
	soundGolemThrow = "throw"
	soundGolemCrack = "irongolem.crack"
)

// golemCrackLevel is which crack a golem shows at health h.
func golemCrackLevel(h int32) int32 {
	switch {
	case h < 25:
		return 0
	case h < 50:
		return 1
	case h < 75:
		return 2
	}
	return 3
}

// isGolem reports an iron golem.
func (m *Mob) isGolem() bool { return m.m.Type() == entityname.IronGolem }

// golemSound plays one of the golem's sounds at it.
func (m *Mob) golemSound(name string) {
	if m.entity == nil || m.entity.Region() == nil {
		return
	}
	m.entity.Send(soundEvent{name: name, pos: m.entity.Position(), extra: -1, entity: m.m.Type(), actor: m.entity.UniqueID()}.packet())
}

// golemThrowPlayer throws a hit player up.
func (m *Mob) golemThrowPlayer(p *Player) {
	if p.dead() {
		return
	}
	p.move.velocity[1] += golemLift * max(1-p.attributes.get(attrKnockbackResistance), 0)
	p.send(&packet.SetActorMotion{EntityRuntimeID: p.runtimeID, Velocity: p.move.velocity, Tick: p.entity.Tick()})
	p.flush()
}

// golemThrowMob throws a hit mob up.
func (m *Mob) golemThrowMob(o *Mob) {
	if o.Dead() || o.entity == nil {
		return
	}
	v := o.m.Body().Vel
	v.Y += golemLift * max(1-o.m.KnockbackResistance(), 0)
	o.m.Knock(v)
	o.entity.Send(&packet.SetActorMotion{EntityRuntimeID: o.entity.RuntimeID(), Velocity: mgl32.Vec3{v.X, v.Y, v.Z}, Tick: o.entity.Tick()})
}

// golemCracked plays the crack sound when a hurt of dealt changed the golem's crack.
func (m *Mob) golemCracked(dealt float32) {
	now := m.m.Health()
	before := int32(math.Ceil(float64(m.m.HealthValue() + dealt)))
	if golemCrackLevel(now) != golemCrackLevel(before) {
		m.golemSound(soundGolemCrack)
	}
}
