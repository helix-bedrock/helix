package mob

import (
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/state"
)

// Pushing, as BDS (entity's state.PushActors) after each
// mob's movement, and players pushing the mobs they walk into. It changes other mobs'
// velocity, so it runs in Apply, which runs one mob at a time in runtime-ID order. Mobs and
// the projectiles with minecraft:pushable_by_entity are pushed (PushedActor): items, boats and
// minecarts keep their own push code, and a mob never pushes a player (the client moves its
// own player, as BDS's skips players too).

// pushActors pushes the mobs around this one, then lets each player that touches it push it.
func (m *Mob) pushActors() {
	if m.v.r == nil || m.Dead() || m.states == nil || m.stateEnv.Self == nil {
		return
	}
	w := pushWorld{m}
	// BDS's push finds every actor near: the world the push asks finds the projectiles too.
	m.pushQuery.World, m.pushQuery.m = m.stateEnv.World, m
	m.stateEnv.World = &m.pushQuery
	m.pushNear = m.states.AfterMove(&m.stateEnv, w, m.pushNear)
	m.stateEnv.World = m.pushQuery.World
	p := m.states.PushableByEntity
	if p == nil {
		m.dropNear()
		return
	}
	reach := p.Config().Reach
	box := m.body.Box
	m.dropNear()
	m.pushNear = m.rt.Env.Players(m.v.r, m.pushNear)
	for _, a := range m.pushNear {
		if l, ok := a.(VehicleLeaver); ok && l.LeftVehicle() == m.id && !StillNear(a.Box(), box) {
			l.ForgetVehicle()
		}
		// Pickable leaves out dead players and spectators.
		if !a.Pickable() || !touches(a.Box(), box, reach) {
			continue
		}
		p.PushedBy(&m.stateEnv, w, m, a)
	}
	m.dropNear()
}

// PushedActor is an actor of the engine that is not a mob but that mobs push, as BDS pushes
// every actor with minecraft:pushable_by_entity: the projectiles whose definition has it.
type PushedActor interface {
	behavior.Actor
	// PushableByEntity is its component, nil when it cannot be pushed now.
	PushableByEntity() *state.PushableByEntity
	// Velocity and SetVelocity are its motion.
	Velocity() behavior.Vec3
	SetVelocity(v behavior.Vec3)
}

// pushQuery is the world a mob's push asks for the actors near it: the mob's own, whose
// Entities finds players and mobs, and the PushedActors the engine finds (Env.Pushables).
type pushQuery struct {
	behavior.World
	m *Mob
}

// Entities appends the players and mobs and then the PushedActors whose boxes touch b.
func (q *pushQuery) Entities(dst []behavior.Actor, self behavior.ID, b behavior.Box) []behavior.Actor {
	dst = q.World.Entities(dst, self, b)
	return q.m.rt.Env.Pushables(q.m.v.r, dst, b)
}

// dropNear empties pushNear: a mob in it that left with its chunk would stay in memory, and the
// mobs that one had near it, and so on.
func (m *Mob) dropNear() {
	clear(m.pushNear)
	m.pushNear = m.pushNear[:0]
}

// VehicleLeaver is an actor of the engine, a player, that knows the vehicle it last got off:
// BDS's previous vehicle, which neither pushes the other until they part.
type VehicleLeaver interface {
	// LeftVehicle is that vehicle's ID, NoID for none.
	LeftVehicle() behavior.ID
	// ForgetVehicle is called once the two have parted.
	ForgetVehicle()
}

// StillNear reports that a player with box a has not parted from the vehicle with box b that
// it left: BDS grows the player's box by 0.5 at the sides and 1 up and down.
func StillNear(a, b behavior.Box) bool {
	return a.Min.X-0.5 < b.Max.X && a.Max.X+0.5 > b.Min.X &&
		a.Min.Y-1 < b.Max.Y && a.Max.Y+1 > b.Min.Y &&
		a.Min.Z-0.5 < b.Max.Z && a.Max.Z+0.5 > b.Min.Z
}

// touches reports a, grown by reach on x and z as BDS grows the pusher's box,
// overlapping b.
func touches(a, b behavior.Box, reach float32) bool {
	return a.Min.X-reach < b.Max.X && a.Max.X+reach > b.Min.X &&
		a.Min.Y < b.Max.Y && a.Max.Y > b.Min.Y &&
		a.Min.Z-reach < b.Max.Z && a.Max.Z+reach > b.Min.Z
}

// pushWorld is state.PushWorld for one mob's push. Of riding only pulling in is hooked up:
// nothing shares a vehicle yet.
type pushWorld struct{ m *Mob }

// mobOf is the mob behind an actor: itself, or the mob a snapshot was taken of.
func mobOf(a behavior.Actor) *Mob {
	switch v := a.(type) {
	case *Mob:
		return v
	case *Snapshot:
		return v.mob
	}
	return nil
}

func (pushWorld) PushableByEntity(a behavior.Actor) *state.PushableByEntity {
	if o := mobOf(a); o != nil && o.states != nil && !o.Dead() {
		return o.states.PushableByEntity
	}
	if p, ok := a.(PushedActor); ok {
		return p.PushableByEntity()
	}
	return nil
}

func (pushWorld) PushThrough(behavior.Actor) float32   { return 0 }
func (pushWorld) SameVehicle(_, _ behavior.Actor) bool { return false }

// PrevVehicle is the vehicle the actor got off and still touches.
func (pushWorld) PrevVehicle(a behavior.Actor) behavior.ID {
	if o := mobOf(a); o != nil {
		return o.ride.left
	}
	if l, ok := a.(VehicleLeaver); ok {
		return l.LeftVehicle()
	}
	return behavior.NoID
}

func (pushWorld) ClearPrevVehicle(a behavior.Actor) {
	if o := mobOf(a); o != nil {
		o.ride.left = behavior.NoID
	}
}
func (pushWorld) Controlled(behavior.Actor) bool { return false }

// PullIn lets a mob with pull_in_entities take the mob it touches as a rider, whichever of
// the two is the vehicle. Players are never pulled in.
func (pushWorld) PullIn(a, b behavior.Actor) {
	x, y := mobOf(a), mobOf(b)
	if x == nil || y == nil || x == y {
		return
	}
	if !x.pullIn(y) {
		y.pullIn(x)
	}
}

// pullIn seats p on the mob when its rideable pulls entities in and lets p on.
func (m *Mob) pullIn(p *Mob) bool {
	if m.states == nil || m.states.Rideable == nil || m.stateEnv.Self == nil || m.Dead() || p.Dead() {
		return false
	}
	if !m.states.Rideable.PullIn(&m.stateEnv, p, true) {
		return false
	}
	p.startRiding(m)
	return p.ride.vehicle == m.id
}

func (pushWorld) IsMinecart(behavior.Actor) bool { return false }

func (pushWorld) OnGround(a behavior.Actor) bool {
	if o := mobOf(a); o != nil {
		return o.body.OnGround
	}
	return false
}

func (pushWorld) Velocity(a behavior.Actor) behavior.Vec3 {
	if o := mobOf(a); o != nil {
		return o.body.Vel
	}
	if p, ok := a.(PushedActor); ok {
		return p.Velocity()
	}
	return behavior.Vec3{}
}

// Moved is how far a player or mob moved in its last tick, for the kick of a sulfur cube.
func (pushWorld) Moved(a behavior.Actor) behavior.Vec3 {
	if o := mobOf(a); o != nil {
		p, q := o.body.Pos, o.body.PrevPos
		return behavior.Vec3{X: p.X - q.X, Y: p.Y - q.Y, Z: p.Z - q.Z}
	}
	mv, ok := a.(MovingActor)
	if !ok {
		return behavior.Vec3{}
	}
	p, q := a.Pos(), mv.PrevPos()
	return behavior.Vec3{X: p.X - q.X, Y: p.Y - q.Y, Z: p.Z - q.Z}
}

func (pushWorld) SetVelocity(a behavior.Actor, v behavior.Vec3) {
	if o := mobOf(a); o != nil {
		o.traceVel("set by push", v)
		o.body.Vel = v
	} else if p, ok := a.(PushedActor); ok {
		p.SetVelocity(v)
	}
}

// Push adds the push to the mob's or projectile's velocity; it moves by it on its next tick.
func (pushWorld) Push(a, _ behavior.Actor, v behavior.Vec3) {
	if o := mobOf(a); o != nil {
		o.traceVel("pushed", v)
		o.body.Vel.X += v.X
		o.body.Vel.Y += v.Y
		o.body.Vel.Z += v.Z
	} else if p, ok := a.(PushedActor); ok {
		u := p.Velocity()
		p.SetVelocity(behavior.Vec3{X: u.X + v.X, Y: u.Y + v.Y, Z: u.Z + v.Z})
	}
}

func (w pushWorld) PlaySound(a behavior.Actor, event int, p behavior.Vec3) {
	if o := mobOf(a); o != nil && o.hooks != nil {
		o.hooks.Sound(o, SoundName(event), p)
	}
}

var _ state.PushWorld = pushWorld{}
