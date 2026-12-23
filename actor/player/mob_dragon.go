package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/actor/projectile"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
)

// The ender dragon's side of the engine: the end crystals it heals from, the push of its
// wings and the breath it leaves where it breathes fire (mob.DragonHooks).

// dragonBreath is the cloud the dragon's flame leaves, as the dragon fireball's
// spawn_aoe_cloud in the definition: harming (potion 23), the dragonbreath particle, a
// player touched again every 20 ticks, never its owner.
const (
	dragonBreathPotion  = 23
	dragonBreathReapply = 20
	dragonBreathName    = "dragonbreath"
)

var _ mob.DragonHooks = (*Mob)(nil)

// EndCrystals implements mob.DragonHooks: the live end crystals whose boxes touch b. It only
// reads, so it is safe while mobs think.
func (m *Mob) EndCrystals(r *world.Region, dst []mob.Crystal, b behavior.Box) []mob.Crystal {
	sc := m.s.scratch()
	defer sc.done()
	sc.list = r.AppendEntitiesIn(sc.list, b.Min.X-crystalSize, b.Min.Z-crystalSize, b.Max.X+crystalSize, b.Max.Z+crystalSize)
	for _, e := range sc.list {
		c, ok := e.Owner().(*EndCrystal)
		if !ok || c.gone {
			continue
		}
		p := e.Position()
		h := float32(crystalSize) / 2
		if p[0]+h <= b.Min.X || p[0]-h >= b.Max.X || p[1]+crystalSize <= b.Min.Y || p[1] >= b.Max.Y ||
			p[2]+h <= b.Min.Z || p[2]-h >= b.Max.Z {
			continue
		}
		dst = append(dst, mob.Crystal{ID: behavior.ID(e.UniqueID()), Pos: vec(p)})
	}
	return dst
}

// PushEntity implements mob.DragonHooks: v is added to the player's or mob's velocity.
func (m *Mob) PushEntity(_ *mob.Mob, id behavior.ID, v behavior.Vec3) {
	r := m.entity.Region()
	if r == nil {
		return
	}
	switch e := m.s.entityByID(r, id).(type) {
	case *Mob:
		if e.entity == nil || e.Dead() {
			return
		}
		vel := e.m.Body().Vel
		vel.X, vel.Y, vel.Z = vel.X+v.X, vel.Y+v.Y, vel.Z+v.Z
		e.m.Knock(vel)
		e.entity.Send(&packet.SetActorMotion{EntityRuntimeID: e.entity.RuntimeID(), Velocity: mglVec(vel), Tick: e.entity.Tick()})
	case *Player:
		if e.entity == nil || e.dead() {
			return
		}
		e.move.velocity = e.move.velocity.Add(mglVec(v))
		e.send(&packet.SetActorMotion{EntityRuntimeID: e.runtimeID, Velocity: e.move.velocity, Tick: e.entity.Tick()})
		e.flush()
	}
}

// SpawnDragonBreath implements mob.DragonHooks: the breath cloud, radius wide for duration
// ticks.
func (m *Mob) SpawnDragonBreath(_ *mob.Mob, p behavior.Vec3, radius float32, duration int32) {
	r := m.entity.Region()
	if r == nil || m.gone {
		return
	}
	spec := CloudSpec{Duration: duration, Radius: radius, ReapplicationDelay: dragonBreathReapply,
		Particle: projectile.CloudParticle(dragonBreathName)}
	m.s.SpawnCloud(r.Dimension(), mgl32.Vec3{p.X, p.Y, p.Z}, dragonBreathPotion, spec, nil)
}
