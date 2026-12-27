package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/physics"
	"github.com/helix-bedrock/helix/actor/vehicle"
	"github.com/helix-bedrock/helix/block/circuit"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// EntityBox is what pressure plates see of an entity: players, dropped items and lit TNT, not
// experience orbs. Runs: owner of the entity's region.
func (s *Host) EntityBox(e *world.Entity) (lo, hi mgl32.Vec3, mob, ok bool) {
	at := e.Position()
	switch o := e.Owner().(type) {
	case *Player:
		lo, hi = o.box(at)
		return lo, hi, true, true
	case *Mob:
		if o.gone {
			return lo, hi, false, false
		}
		bx := o.m.Box()
		return mglVec(bx.Min), mglVec(bx.Max), true, true
	case *ItemActor:
		// An item's position is the middle of its box, as its own moves take it.
		half := mgl32.Vec3{ItemHalfSize, ItemHalfSize, ItemHalfSize}
		return at.Sub(half), at.Add(half), false, true
	case *PrimedTNT:
		half := mgl32.Vec3{TNTHalfSize, TNTHalfSize, TNTHalfSize}
		return at.Sub(half), at.Add(half), false, true
	case *Minecart:
		lo, hi = vehicle.CartBox(at)
		return lo, hi, false, true
	case *Boat:
		lo, hi = vehicle.BoatBox(at)
		return lo, hi, false, true
	}
	return lo, hi, false, false
}

// PlateBox is what plates and buttons see of an entity: EntityBox, and projectiles, which pistons
// and carts do not take. Their box is taken as centred on their position. Runs: owner of the
// entity's region.
func (s *Host) PlateBox(e *world.Entity) (lo, hi mgl32.Vec3, mob, ok bool) {
	if t, isProjectile := e.Owner().(*Projectile); isProjectile {
		at, half := e.Position(), mgl32.Vec3{t.spec.Width / 2, t.spec.Height / 2, t.spec.Width / 2}
		return at.Sub(half), at.Add(half), false, true
	}
	return s.EntityBox(e)
}

// IsArrow says e is an arrow, what presses wood buttons.
func (s *Host) IsArrow(e *world.Entity) bool {
	t, isProjectile := e.Owner().(*Projectile)
	return isProjectile && t.spec.ID == nameArrow
}

// PistonBox is what pistons see of an entity: EntityBox, falling blocks, experience orbs
// and end crystals. Runs: owner of the entity's region.
func (s *Host) PistonBox(e *world.Entity) (lo, hi mgl32.Vec3, mob, ok bool) {
	switch o := e.Owner().(type) {
	case *EndCrystal:
		// Its definition's pushable has is_pushable_by_piston, so pistons move it, as BDS.
		lo, hi, ok = o.BlastBox()
		return lo, hi, false, ok
	case *FallingBlock:
		lo, hi, ok = o.BuildBox()
		return lo, hi, false, ok
	case *XPOrb:
		lo, hi, ok = o.BlastBox()
		return lo, hi, false, ok
	case *Projectile:
		// Those with minecraft:pushable_by_block, as BDS: all but shulker bullets.
		if o.gone || !o.spec.PushableByBlock {
			return lo, hi, false, false
		}
		lo, hi = o.box(e)
		return lo, hi, false, true
	}
	return s.EntityBox(e)
}

// MovedShape is the box around the collision shape of a block a piston moves, in the
// block's own space; false for a block with no shape, which pushes nothing. Runs: owner of
// the block's region.
func (s *Host) MovedShape(r *world.Region, pos cube.Pos, block uint32) (lo, hi mgl32.Vec3, ok bool) {
	return s.shapes().Bounds(r, pos, block)
}

// PistonPush moves an entity a piston runs into, stopped by blocks as BDS's actor move is,
// and throws it when slime pushed it. A player's position is the client's, so the server
// moves it and corrects the client. True for a falling block an arm pushed, which pushes on
// what is behind it. Runs: owner of the entity's region.
func (s *Host) PistonPush(r *world.Region, e *world.Entity, p circuit.Push) bool {
	throw, thrown := mgl32.Vec3{}, p.Launch && p.By.Len() >= 1e-4
	if thrown {
		throw = p.By.Normalize()
	}
	switch o := e.Owner().(type) {
	case *Mob:
		o.pistonPush(r, e, p.By, throw, thrown)
		return false
	case *Player:
		o.pistonPush(r, p.By, throw, thrown)
		return false
	case *Projectile:
		switch {
		case o.gone:
		default:
			o.pistonPush(r, e, p.By, throw, thrown)
		}
		return false
	}
	moved, ok := s.clipBoxMove(r, e, p.By)
	if ok {
		e.Apply(world.Movement{Pos: e.Position().Add(moved), Rot: e.Rotation(), OnGround: e.OnGround(), Tick: e.Tick()})
	}
	switch o := e.Owner().(type) {
	case *FallingBlock:
		if thrown {
			o.vel = throw
		}
		return p.Arm
	case *ItemActor:
		if thrown {
			o.vel = throw
			pushed(e, throw)
		}
	case *XPOrb:
		if thrown {
			o.body.vel = throw
			pushed(e, throw)
		}
	case *PrimedTNT:
		if thrown {
			o.vel = throw
		}
	}
	return false
}

// pistonPush moves the mob, stopped by blocks as BDS's actor move is, and only one with
// pushable_by_block, as BDS, whether the arm or a moved block pushes it; slime throws any.
// The mob's body is where it is; the entity follows it at the mob's next Apply.
func (m *Mob) pistonPush(r *world.Region, e *world.Entity, by, throw mgl32.Vec3, thrown bool) {
	if m.gone {
		return
	}
	if thrown {
		m.m.SetVelocity(vec(throw))
	}
	if !m.m.PushableByBlock() {
		return
	}
	moved, ok := m.s.clipBoxMove(r, e, by)
	if !ok {
		return
	}
	if e.Apply(world.Movement{Pos: e.Position().Add(moved), Rot: e.Rotation(), OnGround: e.OnGround(), Tick: e.Tick()}) {
		m.m.SetPos(vec(e.Position()))
	}
}

// clipBoxMove is how far an entity's box gets along by before blocks stop it, as BDS's actor
// move (shape.Push, with the entity's depenetration state, see depenOf); false when it does
// not move.
func (s *Host) clipBoxMove(r *world.Region, e *world.Entity, by mgl32.Vec3) (mgl32.Vec3, bool) {
	moved, _, ok := s.clipBoxMoveGround(r, e, by, false)
	return moved, ok
}

// clipBoxMoveGround is clipBoxMove that also gives the on ground flag BDS's actor move leaves
// on the entity, which was onGround before: set when the move asked to go down and a block
// stopped it, kept when it asked for no height and got none, cleared otherwise. So a push up
// always lifts it off the ground, and a level push leaves it as it was. Only the part of a
// long push that runs into blocks is such a move; its jump is not.
func (s *Host) clipBoxMoveGround(r *world.Region, e *world.Entity, by mgl32.Vec3, onGround bool) (_ mgl32.Vec3, ground, _ bool) {
	lo, hi, _, ok := s.PistonBox(e)
	if !ok {
		return mgl32.Vec3{}, onGround, false
	}
	var moved mgl32.Vec3
	// A long push, as BDS: the box jumps all but the last
	// pistonPushTail of the way when nothing solid is where it lands, and only that tail
	// runs into blocks. A push of up to about the entity's own size moves through blocks.
	reach := max(hi[0]-lo[0], hi[1]-lo[1])*0.5 + 0.5
	if n := by.Len(); n*n >= reach*reach {
		jump := by.Mul((n - pistonPushTail) / n)
		jLo, jHi := lo.Add(jump), hi.Add(jump)
		if !s.shapes().Blocked(r, jLo, jHi) {
			moved, lo, hi, by = jump, jLo, jHi, by.Sub(jump)
		}
	}
	done, loaded := s.shapes().Push(r, lo, hi, by, depenOf(e))
	if !loaded {
		return moved, onGround, moved != (mgl32.Vec3{})
	}
	ground = by[1] < 0 && done[1] != by[1] || by[1] == 0 && done[1] == 0 && onGround
	moved = moved.Add(done)
	return moved, ground, moved != (mgl32.Vec3{})
}

// depenKeeper is an actor that keeps its own depenetration state (BDS's depenetration
// component), which its moves and a piston's push use and change.
type depenKeeper interface {
	depenetration() *physics.Depenetration
}

// depenOf is the depenetration state a piston's push of e uses, as BDS: the actor's own, or a
// new actor's for one that keeps none, such as a player, whose moves are its client's.
func depenOf(e *world.Entity) *physics.Depenetration {
	if k, ok := e.Owner().(depenKeeper); ok {
		return k.depenetration()
	}
	return new(physics.Depenetration)
}

// alwaysOneWay is the depenetration state of a new actor whose kind has always one-way
// collision, as BDS gives minecarts, end crystals and armour stands: no move pushes it out
// of a block it is in.
func alwaysOneWay() physics.Depenetration {
	var d physics.Depenetration
	d.AlwaysOneWay()
	return d
}

// pistonPushTail is how much of a long piston push still runs into blocks, as BDS.
const pistonPushTail = 0.4

// pistonPush moves the player and tells its client where it now is, and how fast it goes
// when slime threw it.
func (p *Player) pistonPush(r *world.Region, by, throw mgl32.Vec3, thrown bool) {
	if p.entity == nil || p.dead() || p.spectating() {
		return
	}
	if thrown {
		p.move.velocity = throw
	}
	moved, ok := p.s.clipBoxMove(r, p.entity, by)
	if !ok {
		return
	}
	rot, onGround, tick := p.entity.Rotation(), p.entity.OnGround(), p.entity.Tick()
	pos := p.entity.Position().Add(moved)
	p.s.handlers.movement(p, world.Movement{Pos: pos, Rot: rot, OnGround: onGround, Tick: tick})
	p.send(&packet.CorrectPlayerMovePrediction{
		PredictionType: packet.PredictionTypePlayer, Position: pos, Delta: p.move.velocity,
		Rotation: mgl32.Vec2{rot.Pitch, rot.Yaw}, OnGround: onGround, Tick: tick,
	})
	p.flush()
}
