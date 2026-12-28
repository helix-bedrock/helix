package vehicle

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/block/shape"
	"github.com/helix-bedrock/helix/game/direction"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// The numbers of a cart's movement, from BDS.
const (
	// CartHalfWidth is half its 0.98 box, CartHeight its height, CartOffset how far above
	// the bottom of its box its position is.
	CartHalfWidth = 0.49
	CartHeight    = 0.7
	CartOffset    = 0.35
	// cartAboveRail lifts it clear of what the rail stands on.
	cartAboveRail = 0.00001

	cartGravity = 0.04
	// CartMaxSpeed is rail_movement's default, in blocks a tick along one axis.
	CartMaxSpeed = 0.4
	// cartRailSpeedCap stops it gaining speed for ever on the rail.
	cartRailSpeedCap = 2
	// cartRiddenScale slows the move of a cart with a rider, not its speed.
	cartRiddenScale = 0.75
	// SlowRidden and SlowEmpty are the slowdowns on rails; a cart with slots
	// slows by cartSlowFull plus cartSlowPerSignal for each signal below full.
	SlowRidden        = 0.997
	SlowEmpty         = 0.96
	cartSlowFull      = 0.98
	cartSlowPerSignal = 0.001
	// cartSlopePush is what a slope adds a tick.
	cartSlopePush = 0.0078125
	// cartBrake halves the speed on a powered rail with no power, down to cartBrakeMin,
	// below which it stops. Those are squared lengths.
	cartBrake    = 0.5
	cartBrakeMin = 0.0009
	// cartBoost is what a powered rail adds, cartBoostFrom the speed it needs to add it,
	// cartKick what it gives a cart at rest against a block.
	cartBoost     = 0.06
	cartBoostFrom = 0.01
	cartKick      = 0.02
	// cartHillGain is the speed gained for each block fallen along the rail.
	cartHillGain = 0.05
	// cartGroundDrag is off rails on the ground.
	cartGroundDrag = 0.5
	// cartBounceKeep is what a cart keeps of a bounce in the tick it lands.
	cartBounceKeep = 0.95
	// cartPushInput is a rider's push when it walks forward, up to cartPushInputLimit
	// (a squared speed).
	cartPushInput      = 0.1
	cartPushInputLimit = 0.01
	// cartPush is pushable_by_entity's legacy_minecart strength times its push_scale_self;
	// cartPushMin a squared min_distance.
	cartPush    = 0.05
	cartPushMin = 0.0001
	// CartPushReach is how far the box grows for what pushes; cartPushAlong how far along
	// its rail a cart pushes others; cartPushAligned how straight two carts must meet to
	// push each other; cartPushKeep what is left of their speed when they do.
	CartPushReach   = 0.2
	cartPushAlong   = 0.2
	cartPushAligned = 0.8
	cartPushKeep    = 0.2
	// cartTurnFlip is how many degrees of turn in a tick means it now runs backwards.
	cartTurnFlip = 170
	// cartMoved is the squared distance it needs to move to turn.
	cartMoved = 0.001
)

// Cart is what moves a minecart. The zero value stands still: set MaxSpeed (CartMaxSpeed).
type Cart struct {
	// Vel is its speed in blocks a tick.
	Vel mgl32.Vec3
	// MaxSpeed is the most it moves along one axis in a tick.
	MaxSpeed float32
	// OnGround is whether its last move landed it.
	OnGround bool
	// Flipped is whether it runs backwards.
	Flipped bool
}

// Rider is what a cart's rider does to its move.
type Rider struct {
	// On is whether there is a player on it at all.
	On bool
	// Forward is how far forward the player steers; more than 0 pushes a cart at rest.
	Forward float32
	// Yaw is where the player looks, in degrees.
	Yaw float32
}

// CartStep is one tick's move of a cart between Start and Finish.
type CartStep struct {
	// Pos is where the move starts: on the line of the rail when there is one.
	Pos mgl32.Vec3
	// by is the move; from is where the cart was before the rail took it.
	by, from mgl32.Vec3
	rail     cube.Pos
	dir      int
	// onRail is whether it moves along rail; boost whether that rail speeds it up.
	onRail, boost bool
}

// CartBox is a cart's box at pos.
func CartBox(pos mgl32.Vec3) (lo, hi mgl32.Vec3) {
	lo = mgl32.Vec3{pos[0] - CartHalfWidth, pos[1] - CartOffset, pos[2] - CartHalfWidth}
	return lo, mgl32.Vec3{pos[0] + CartHalfWidth, lo[1] + CartHeight, pos[2] + CartHalfWidth}
}

// cartSolidBox is a cart's box from its lower corner, as another cart's move meets it.
var cartSolidBox = registry.Box{0, 0, 0, 2 * CartHalfWidth, CartHeight, 2 * CartHalfWidth}

// Fall is the start of the cart's tick: the current it lies in and gravity. It reports whether the cart is on a rail,
// which takes that away again and slows it: see Slow.
func (c *Cart) Fall(w World, r *world.Region, pos mgl32.Vec3) bool {
	lo, hi := CartBox(pos)
	c.Vel = c.Vel.Add(w.current(r, lo, hi))
	c.Vel[1] -= cartGravity
	return OnRail(w, r, pos)
}

// OnRail reports a rail in the block at pos or in the one below.
func OnRail(w World, r *world.Region, pos mgl32.Vec3) bool {
	at := world.BlockAt(pos)
	return w.IsRail(r, at) || w.IsRail(r, at.Side(cube.FaceDown))
}

// Slow is the natural slow down on a rail: the cart keeps scale of its speed (SlowEmpty,
// SlowRidden or SlowFilled), and nothing of what gravity gave it.
func (c *Cart) Slow(scale float32) {
	c.Vel = mgl32.Vec3{c.Vel[0] * scale, 0, c.Vel[2] * scale}
}

// SlowFilled is the scale of a cart with slots, by the comparator signal they give.
func SlowFilled(signal int32) float32 {
	return cartSlowFull + float32(fullPower-signal)*cartSlowPerSignal
}

// fullPower is the strongest signal a comparator reads.
const fullPower = 15

// Start is the rail systems before the cart's move, in BDS's order: on to the rail and the
// speed along it. The caller lists what is around the box at the step's Pos and calls Finish.
func (c *Cart) Start(w World, r *world.Region, start mgl32.Vec3, rider Rider) CartStep {
	rail, block, snapped := c.findRail(w, r, start)
	if !snapped {
		c.Vel[0] = clampAbs(c.Vel[0], c.MaxSpeed)
		c.Vel[2] = clampAbs(c.Vel[2], c.MaxSpeed)
		if c.OnGround {
			c.Vel[0] *= cartGroundDrag
			c.Vel[2] *= cartGroundDrag
		}
		return CartStep{Pos: start, by: c.Vel}
	}
	// BDS puts a cart on its rail through the world-wide position pass, which checks every
	// entity's chunk each tick a cart is on a rail (world.Dimension.CheckEntityChunks).
	r.Dimension().CheckEntityChunks()
	blocks := w.Shapes.Blocks
	states := blocks.States(block)
	dir := railDirection(states)
	golden := blocks.Name(block) == blockname.GoldenRail
	powered := golden && RailOn(states)
	brake := golden && !powered
	st := CartStep{Pos: railLine(rail, dir, start), from: start, rail: rail, dir: dir, onRail: true}
	st.by = c.railSpeed(dir, &brake, rider)
	st.boost = powered && !brake
	return st
}

// Finish is the move itself, back on to the rail and what a powered rail does. solids are
// the other boats and carts near it, which stop it as blocks do. It returns where it ends.
func (c *Cart) Finish(w World, r *world.Region, st CartStep, solids []Solid) mgl32.Vec3 {
	pos := c.moveBy(w, r, st.Pos, st.by, solids)
	if !st.onRail {
		// The current pushes it again where it ends, as measured on BDS.
		lo, hi := CartBox(pos)
		c.Vel = c.Vel.Add(w.current(r, lo, hi))
		return pos
	}
	pos = c.afterRail(w, r, st.rail, st.from, st.dir, pos)
	if st.boost {
		c.boost(w, r, st.rail, st.dir)
	}
	return pos
}

// moveBy is the actor move: stopped by the blocks' collision boxes, Y first.
func (c *Cart) moveBy(w World, r *world.Region, pos, step mgl32.Vec3, solids []Solid) mgl32.Vec3 {
	lo, hi := CartBox(pos)
	hitY := false
	for _, axis := range [...]int{1, 0, 2} {
		d := w.Shapes.Sweep(r, lo, hi, axis, step[axis])
		for _, o := range solids {
			d = shape.Clip(lo, hi, o.At, o.Box, axis, d)
		}
		if d != step[axis] {
			c.Vel[axis] = 0
			if axis == 1 {
				hitY = true
			}
		}
		lo[axis] += d
		hi[axis] += d
		pos[axis] += d
	}
	c.OnGround = hitY && step[1] < 0
	if c.OnGround {
		c.Vel[1] = w.Shapes.Bounce(r, mgl32.Vec3{pos[0], lo[1], pos[2]}, step[1]) * cartBounceKeep
	}
	return pos
}

// Turn is the cart's rotation after a move, as BDS: it faces the way it moves, and flips over rather
// than turn right round.
func (c *Cart) Turn(from, to mgl32.Vec3, rot world.Rotation) world.Rotation {
	yaw := rot.Yaw
	dx, dz := from[0]-to[0], from[2]-to[2]
	if dx*dx+dz*dz > cartMoved {
		yaw = float32(direction.Degrees(math.Atan2(float64(dz), float64(dx))))
		if c.Flipped {
			yaw += 180
		}
	}
	d := direction.WrapDegrees(yaw - rot.Yaw)
	if d < -cartTurnFlip || d >= cartTurnFlip {
		yaw += 180
		c.Flipped = !c.Flipped
	}
	yaw = direction.WrapDegrees(yaw)
	return world.Rotation{Yaw: yaw, HeadYaw: yaw}
}

// PushedByWalker is the push of someone at the point at walking into the cart at pos.
func (c *Cart) PushedByWalker(pos, at mgl32.Vec3) {
	if v, ok := cartPushVec(pos, mgl32.Vec3{at[0], pos[1], at[2]}); ok {
		c.Vel = c.Vel.Sub(v)
	}
}

// PushedBy is the push between carts: c is at pos and faces facing, o at
// oPos: only when they meet along the way this one faces, and then they mostly share their speed.
func (c *Cart) PushedBy(o *Cart, pos mgl32.Vec3, facing float32, oPos mgl32.Vec3) {
	v, ok := cartPushVec(pos, oPos)
	if !ok {
		return
	}
	yaw := direction.Radians(float64(facing))
	dir := v.Normalize()
	if abs32(dir[0]*float32(math.Cos(yaw))+dir[2]*float32(math.Sin(yaw))) < cartPushAligned {
		return
	}
	c.Vel[0], c.Vel[2] = c.Vel[0]*cartPushKeep, c.Vel[2]*cartPushKeep
	o.Vel[0], o.Vel[2] = o.Vel[0]*cartPushKeep, o.Vel[2]*cartPushKeep
	avgX, avgZ := (c.Vel[0]+o.Vel[0])/2, (c.Vel[2]+o.Vel[2])/2
	c.Vel[0] += avgX - v[0]
	c.Vel[2] += avgZ - v[2]
	o.Vel[0] += avgX + v[0]
	o.Vel[2] += avgZ + v[2]
}

// PushAlong is how far along its rail a cart at pos pushes others: nothing on a curve or off
// rails.
func (w World) PushAlong(r *world.Region, pos mgl32.Vec3) mgl32.Vec3 {
	at := world.BlockAt(pos)
	if !w.IsRail(r, at) && w.IsRail(r, at.Side(cube.FaceDown)) {
		at = at.Side(cube.FaceDown)
	}
	b, ok := r.Block(at, 0)
	if !ok || !isRailName(w.Shapes.Blocks.Name(b)) {
		return mgl32.Vec3{}
	}
	switch railDirection(w.Shapes.Blocks.States(b)) {
	case 1, 2, 3:
		return mgl32.Vec3{cartPushAlong, 0, 0}
	case 0, 4, 5:
		return mgl32.Vec3{0, 0, cartPushAlong}
	}
	return mgl32.Vec3{}
}

// cartPushVec is the legacy_minecart push between two positions: BDS's direction, scaled
// down within a block.
func cartPushVec(self, other mgl32.Vec3) (mgl32.Vec3, bool) {
	d := mgl32.Vec3{other[0] - self[0], 0, other[2] - self[2]}
	d2 := d.Dot(d)
	if d2 < cartPushMin {
		return mgl32.Vec3{}, false
	}
	length := float32(math.Sqrt(float64(d2)))
	return d.Mul(min(1, 1/length) / length * cartPush), true
}
