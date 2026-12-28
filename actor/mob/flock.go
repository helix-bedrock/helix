package mob

import (
	"slices"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/componentname"
	"github.com/helix-bedrock/entity/state"
)

// Fish flocks (minecraft:flocking). A leader changes the flocks of the mobs around it, so all
// of it runs with the goals, one mob at a time.

var (
	_ behavior.FlockFollower = (*Mob)(nil)
	_ behavior.RiverFollower = (*Mob)(nil)
	_ state.FlockMember      = stateMob{}
)

// Flock is the mob's flocking state, nil without minecraft:flocking.
func (m *Mob) Flock() *state.Flock {
	if m.states == nil {
		return nil
	}
	return m.states.Flocking
}

// FlockLook implements state.FlockMember.
func (m *Mob) FlockLook() state.FlockLook {
	return state.FlockLook{Variant: m.Variant(), MarkVariant: m.MarkVariant(), Color: m.Color(), Color2: m.intValue(state.DataColor2, componentname.Color2)}
}

// PathNode implements state.FlockMember.
func (m *Mob) PathNode() (behavior.Pos, bool) {
	if m.nv == nil {
		return behavior.Pos{}, false
	}
	p, i := m.nv.Path()
	if p == nil || i >= len(p.Points) {
		return behavior.Pos{}, false
	}
	return p.Points[i].Pos, true
}

// flockmate is the mob with the ID for the flocks, nil when it is gone.
func (m *Mob) flockmate(id behavior.ID) state.FlockMember {
	o := m
	if id != m.id {
		o = m.rt.Env.Mob(m.v.r, id)
	}
	if o == nil || o.states == nil || o.stateEnv.Self == nil {
		return nil
	}
	return stateMob{o}
}

// tickFlock runs minecraft:flocking before the mob's goals.
func (m *Mob) tickFlock() {
	if f := m.Flock(); f != nil {
		f.Tick(&m.stateEnv, stateMob{m})
	}
}

// ResetFlock implements behavior.Mob.
func (m *Mob) ResetFlock() {
	if f := m.Flock(); f != nil {
		f.Idle(&m.stateEnv)
	}
}

// CanJoinFlock implements behavior.FlockFollower.
func (m *Mob) CanJoinFlock() bool {
	f := m.Flock()
	return f != nil && f.CanJoin(&m.stateEnv, stateMob{m})
}

// JoinFlock implements behavior.FlockFollower.
func (m *Mob) JoinFlock() {
	if f := m.Flock(); f != nil {
		f.Join(&m.stateEnv, stateMob{m})
	}
}

// LeaveFlock implements behavior.FlockFollower.
func (m *Mob) LeaveFlock() {
	if f := m.Flock(); f != nil {
		f.Leave()
	}
}

// FollowsFlock implements behavior.FlockFollower.
func (m *Mob) FollowsFlock() bool {
	f := m.Flock()
	return f != nil && f.Following()
}

// FlockPull implements behavior.FlockFollower.
func (m *Mob) FlockPull() (dir behavior.Vec3, hurry, ok bool) {
	f := m.Flock()
	if f == nil || !m.hasMove {
		return behavior.Vec3{}, false, false
	}
	return f.Pull()
}

// Flocks implements behavior.RiverFollower.
func (m *Mob) Flocks() bool { return m.Flock() != nil }

// InFlock implements behavior.RiverFollower.
func (m *Mob) InFlock() bool {
	f := m.Flock()
	return f != nil && f.Joined()
}

// FlockHurry implements behavior.RiverFollower.
func (m *Mob) FlockHurry() bool {
	f := m.Flock()
	return f != nil && f.Hurry()
}

// LeadFlock implements behavior.RiverFollower.
func (m *Mob) LeadFlock(dir behavior.Vec3) {
	if f := m.Flock(); f != nil {
		f.Lead(&m.stateEnv, dir)
	}
}

// BiomeTagOcean is the biome tag of the oceans, where salmon follow no river.
const BiomeTagOcean = "ocean"

// InOcean implements behavior.RiverFollower.
func (m *Mob) InOcean() bool {
	tags, _ := m.rt.Env.BiomeTags(m.v.r, cellAt(m.body.Pos))
	return slices.Contains(tags, BiomeTagOcean)
}

// MoveSpeed implements behavior.FlockFollower: the speed the move control was last given.
func (m *Mob) MoveSpeed() float32 { return m.ctl.Speed }

// PrevPos implements state.FlockMember.
func (m *Mob) PrevPos() behavior.Vec3 { return m.body.PrevPos }
