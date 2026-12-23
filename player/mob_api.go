package player

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/world"
)

// Position is where the mob's feet are. Runs: the mob's region.
func (m *Mob) Position() mgl32.Vec3 { return mglVec(m.m.Pos()) }

// Dimension is the dimension the mob is in, nil once it is gone. Runs: the mob's region.
func (m *Mob) Dimension() *world.Dimension {
	if m.entity == nil {
		return nil
	}
	if r := m.entity.Region(); r != nil {
		return r.Dimension()
	}
	return nil
}

// MaxHealth is the most health the mob has. Runs: the mob's region.
func (m *Mob) MaxHealth() float32 { return m.m.MaxHealth() }

// SetHealth sets the mob's health, kept within 1 and its most: Kill kills it. Runs: the mob's
// region.
func (m *Mob) SetHealth(h float32) {
	if m.Dead() {
		return
	}
	m.m.SetHealth(max(h, 1))
}

// Kill kills the mob as /kill does: a self destruct hurt no health survives, with the mob's
// death, its drops and the MobHurtEvent and MobDeathEvent. Nothing for a mob not in the world.
// Runs: the mob's region.
func (m *Mob) Kill() {
	if m.entity == nil {
		return
	}
	m.TakeDamage(math.MaxFloat32, DamageSource{Cause: DamageSelfDestruct})
}

// Remove takes the mob out of the world with no death, drops or experience, as a despawn.
// Runs: the mob's region.
func (m *Mob) Remove() {
	if m.entity != nil && !m.gone {
		m.s.entityRemoved(m.entity, RemoveCommand)
		m.remove(m.entity)
	}
}

// NameTag is the mob's name, "" for none. Runs: the mob's region.
func (m *Mob) NameTag() string { return m.m.NameTag() }

// SetNameTag names the mob, as a name tag does but without keeping it from despawning; "" takes
// the name off. Runs: the mob's region.
func (m *Mob) SetNameTag(name string) { m.m.SetNameTag(name) }

// SetNameTagAlwaysShown shows the mob's name even when no one looks at it. Runs: the mob's
// region.
func (m *Mob) SetNameTagAlwaysShown(on bool) { m.m.SetNameVisible(on) }

// Persistent reports whether the mob never despawns. Runs: the mob's region.
func (m *Mob) Persistent() bool { return m.m.Persistent() }

// SetPersistent keeps the mob from ever despawning, as a name tag does. Runs: the mob's region.
func (m *Mob) SetPersistent() { m.m.SetPersistent() }

// Baby reports whether the mob is a baby. Runs: the mob's region.
func (m *Mob) Baby() bool { return m.m.Baby() }

// Target is what the mob targets: a *Player, a *Mob, or nil for none. Runs: the mob's region.
func (m *Mob) Target() any {
	if m.entity == nil {
		return nil
	}
	r := m.entity.Region()
	if r == nil {
		return nil
	}
	return m.s.entityByID(r, m.m.Target())
}

// SetTarget makes the mob target t, a *Player or a *Mob, as when it finds one itself: its goals
// decide what it does about it. Nil drops its target. False for anything else, or a target
// not in the world. Runs: the mob's region.
func (m *Mob) SetTarget(t any) bool {
	switch o := t.(type) {
	case nil:
		m.m.SetTarget(behavior.NoID)
	case *Player:
		if o == nil || o.entity == nil {
			return false
		}
		m.m.SetTarget(behavior.ID(o.entity.UniqueID()))
	case *Mob:
		if o == nil || o == m || o.entity == nil || o.gone {
			return false
		}
		m.m.SetTarget(o.m.ID())
	default:
		return false
	}
	return true
}

// Teleport moves the mob to feet in its dimension; those who see it see it snap there. A move
// the world refuses (into a chunk not loaded) leaves it where it was. Runs: the mob's region.
func (m *Mob) Teleport(feet mgl32.Vec3) {
	if m.Dead() {
		return
	}
	m.m.Teleport(vec(feet))
	if m.entity != nil {
		m.placeUnticked(m.entity)
	}
}

// placeUnticked puts the entity of a mob that was teleported where the mob now is, if it is in
// a chunk that does not tick: anywhere else the mob's own tick does. Runs: the mob's region.
func (m *Mob) placeUnticked(e *world.Entity) {
	r := e.Region()
	if r == nil {
		return
	}
	if recent, _ := r.ChunkTicked(e.Chunk()); recent {
		return
	}
	pitch, yaw, head, _ := m.m.Rotation()
	if !e.Apply(world.Movement{Pos: mglVec(m.m.Body().Pos), Rot: world.Rotation{Pitch: pitch, Yaw: yaw, HeadYaw: head}, Tick: e.Tick(), Teleport: true}) {
		m.m.SetPos(vec(e.Position()))
	}
}
