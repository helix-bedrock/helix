package vehicle

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/game/direction"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// railExits are BDS's rail table: for each direction, the two ends of a rail, as x, y, z.
var railExits = [10][6]int32{
	{0, 0, -1, 0, 0, 1},
	{-1, 0, 0, 1, 0, 0},
	{-1, -1, 0, 1, 0, 0},
	{-1, 0, 0, 1, -1, 0},
	{0, 0, -1, 0, -1, 1},
	{0, -1, -1, 0, 0, 1},
	{0, 0, 1, 1, 0, 0},
	{0, 0, 1, -1, 0, 0},
	{0, 0, -1, -1, 0, 0},
	{0, 0, -1, 1, 0, 0},
}

// IsRail reports whether the block at pos is a rail.
func (w World) IsRail(r *world.Region, pos cube.Pos) bool {
	b, ok := r.Block(pos, 0)
	return ok && isRailName(w.Shapes.Blocks.Name(b))
}

func isRailName(name string) bool {
	return name == blockname.Rail || name == blockname.GoldenRail || name == blockname.DetectorRail || name == blockname.ActivatorRail
}

// findRail is the rail under the cart, looking as far down as
// it will fall this tick, stopped by anything solid.
func (c *Cart) findRail(w World, r *world.Region, pos mgl32.Vec3) (cube.Pos, uint32, bool) {
	at := world.BlockAt(pos)
	n := int32(1)
	if c.Vel[1] < 0 {
		n = int32(math.Ceil(float64(-c.Vel[1])))
	}
	for range n + 1 {
		b, ok := r.Block(at, 0)
		if !ok {
			break
		}
		if isRailName(w.Shapes.Blocks.Name(b)) {
			return at, b, true
		}
		if w.solid(b) {
			break
		}
		at = at.Side(cube.FaceDown)
	}
	return cube.Pos{}, 0, false
}

// railDirection is the direction of a rail state, held to the table.
func railDirection(states map[string]any) int {
	v, _ := states[statename.RailDirection].(int32)
	if v < 0 || int(v) >= len(railExits) {
		return 0
	}
	return int(v)
}

// RailOn is whether a rail state is on.
func RailOn(states map[string]any) bool {
	v, _ := states[statename.RailDataBit].(uint8)
	return v != 0
}

// railLine is BDS's position before a rail move: on the line of the rail, above it.
func railLine(rail cube.Pos, dir int, pos mgl32.Vec3) mgl32.Vec3 {
	ex := railExits[dir]
	y := float32(rail[1])
	if dir >= 2 && dir <= 5 {
		y++
	}
	cx, cz := float32(rail[0])+0.5, float32(rail[2])+0.5
	ax, az := float32(ex[0])*0.5+cx, float32(ex[2])*0.5+cz
	dx, dz := float32(ex[3])*0.5+cx-ax, float32(ex[5])*0.5+cz-az
	t := railAlong(dx, dz, pos, rail, ax, az)
	return mgl32.Vec3{dx*t + ax, y + CartOffset + cartAboveRail, dz*t + az}
}

// railAlong is how far along a rail's line a position is.
func railAlong(dx, dz float32, pos mgl32.Vec3, rail cube.Pos, ax, az float32) float32 {
	switch {
	case dx == 0:
		return pos[2] - float32(rail[2])
	case dz == 0:
		return pos[0] - float32(rail[0])
	}
	v := (pos[0]-ax)*dx + (pos[2]-az)*dz
	return v + v
}

// railSpeed is, as BDS: slopes, the speed turned along the rail, a
// rider's push, the brake of a rail with no power. It returns the move, which may be
// slower than the cart's speed.
func (c *Cart) railSpeed(dir int, brake *bool, rider Rider) mgl32.Vec3 {
	switch dir {
	case 2:
		c.Vel[0] -= cartSlopePush
	case 3:
		c.Vel[0] += cartSlopePush
	case 4:
		c.Vel[2] += cartSlopePush
	case 5:
		c.Vel[2] -= cartSlopePush
	}
	ex := railExits[dir]
	dx, dz := float64(ex[3]-ex[0]), float64(ex[5]-ex[2])
	vx, vz := float64(c.Vel[0]), float64(c.Vel[2])
	if vx*dx+vz*dz < 0 {
		dx, dz = -dx, -dz
	}
	speed := min(cartRailSpeedCap, math.Sqrt(vx*vx+vz*vz))
	length := math.Sqrt(dx*dx + dz*dz)
	c.Vel[0], c.Vel[2] = float32(dx*speed/length), float32(dz*speed/length)
	if c.riderPush(rider) {
		*brake = false
	}
	if *brake {
		if c.Vel[0]*c.Vel[0]+c.Vel[2]*c.Vel[2] >= cartBrakeMin {
			c.Vel = mgl32.Vec3{c.Vel[0] * cartBrake, 0, c.Vel[2] * cartBrake}
		} else {
			c.Vel = mgl32.Vec3{}
		}
	}
	x, z := c.Vel[0], c.Vel[2]
	if rider.On {
		x *= cartRiddenScale
		z *= cartRiddenScale
	}
	return mgl32.Vec3{clampAbs(x, c.MaxSpeed), 0, clampAbs(z, c.MaxSpeed)}
}

// riderPush is a rider walking forward starting a cart that is almost still, the way it
// looks. True if it pushed.
func (c *Cart) riderPush(rider Rider) bool {
	if !rider.On || rider.Forward <= 0 {
		return false
	}
	if c.Vel[0]*c.Vel[0]+c.Vel[2]*c.Vel[2] >= cartPushInputLimit {
		return false
	}
	yaw := direction.Radians(float64(rider.Yaw))
	c.Vel[0] -= float32(math.Sin(yaw)) * cartPushInput
	c.Vel[2] += float32(math.Cos(yaw)) * cartPushInput
	return true
}

// afterRail is BDS's position after a rail move: up or down a slope at its end, the speed
// the height changed gives, and the speed turned on to the next block's line.
func (c *Cart) afterRail(w World, r *world.Region, rail cube.Pos, before mgl32.Vec3, dir int, pos mgl32.Vec3) mgl32.Vec3 {
	ex := railExits[dir]
	fx, fz := cartFloor(pos[0]), cartFloor(pos[2])
	rx, rz := int32(rail[0]), int32(rail[2]) //nolint:gosec // in the world
	switch {
	case (dir == 5 || dir == 2) && fx-rx == ex[0] && fz-rz == ex[2]:
		pos[1] += float32(ex[1])
	case (dir == 3 || dir == 4) && fx-rx == ex[3] && fz-rz == ex[5]:
		pos[1] += float32(ex[4])
	}
	yBefore, okBefore := w.railHeight(r, before)
	yNow, okNow := w.railHeight(r, pos)
	if okBefore && okNow {
		if h := hypot(c.Vel[0], c.Vel[2]); h > 0 {
			scale := ((yBefore-yNow)*cartHillGain + h) / h
			c.Vel[0] *= scale
			c.Vel[2] *= scale
		}
		pos[1] = yNow
	}
	if nx := cartFloor(pos[0]); nx != rx || fz != rz {
		h := hypot(c.Vel[0], c.Vel[2])
		c.Vel[0], c.Vel[2] = float32(nx-rx)*h, float32(fz-rz)*h
	}
	return pos
}

// railHeight is the height of the rail at a position, if there is one there
// or one lower.
func (w World) railHeight(r *world.Region, pos mgl32.Vec3) (float32, bool) {
	at := world.BlockAt(pos)
	if w.IsRail(r, at.Side(cube.FaceDown)) {
		at = at.Side(cube.FaceDown)
	}
	b, ok := r.Block(at, 0)
	if !ok || !isRailName(w.Shapes.Blocks.Name(b)) {
		return 0, false
	}
	ex := railExits[railDirection(w.Shapes.Blocks.States(b))]
	cx, cy, cz := float32(at[0])+0.5, float32(at[1])+0.5, float32(at[2])+0.5
	ax, ay, az := float32(ex[0])*0.5+cx, float32(ex[1])*0.5+cy, float32(ex[2])*0.5+cz
	dx := float32(ex[3])*0.5 + cx - ax
	dy := float32(ex[4])*0.5 + cy - ay
	dz := float32(ex[5])*0.5 + cz - az
	rise := dy + dy
	t := railAlong(dx, dz, pos, at, ax, az)
	y := t*rise + ay
	if rise < 0 {
		y++
	} else if rise > 0 {
		y += 0.5
	}
	return y, true
}

// boost is a powered rail's push: more speed if moving, and if not, a
// push away from a solid block behind it.
func (c *Cart) boost(w World, r *world.Region, rail cube.Pos, dir int) {
	h := hypot(c.Vel[0], c.Vel[2])
	if h > cartBoostFrom {
		c.Vel[0] += c.Vel[0] / h * cartBoost
		c.Vel[2] += c.Vel[2] / h * cartBoost
		return
	}
	switch dir {
	case 1:
		if w.kicksOff(r, rail.Side(cube.FaceWest)) {
			c.Vel[0] = cartKick
		} else if w.kicksOff(r, rail.Side(cube.FaceEast)) {
			c.Vel[0] = -cartKick
		}
	case 0:
		if w.kicksOff(r, rail.Side(cube.FaceNorth)) {
			c.Vel[2] = cartKick
		} else if w.kicksOff(r, rail.Side(cube.FaceSouth)) {
			c.Vel[2] = -cartKick
		}
	}
}

// clampAbs holds v to within limit of 0.
func clampAbs(v, limit float32) float32 { return max(-limit, min(limit, v)) }

func hypot(x, z float32) float32 { return float32(math.Sqrt(float64(x*x + z*z))) }

func cartFloor(v float32) int32 { return int32(math.Floor(float64(v))) }

// kicksOff matches BDS: BDS's flags as Helix has
// them, with the full blocks that give power left out by name.
func (w World) kicksOff(r *world.Region, pos cube.Pos) bool {
	b, ok := r.Block(pos, 0)
	if !ok || !w.solid(b) {
		return false
	}
	switch w.Shapes.Blocks.Name(b) {
	case blockname.RedstoneBlock, blockname.Observer, blockname.Target:
		return false
	}
	return true
}

func abs32(v float32) float32 { return max(v, -v) }
