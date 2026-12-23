package player

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/block/shape"
	"github.com/helix-bedrock/helix/server/registry"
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

// railBlock reports whether the block at pos is a rail.
func (s *Host) railBlock(r *world.Region, pos cube.Pos) bool {
	b, ok := r.Block(pos, 0)
	return ok && isRailName(s.reg.Blocks.Name(b))
}

func isRailName(name string) bool {
	return name == blockname.Rail || name == blockname.GoldenRail || name == blockname.DetectorRail || name == blockname.ActivatorRail
}

// findRail is MinecartCanSnapOnRailSystem: the rail under the cart, looking as far down as
// it will fall this tick, stopped by anything solid.
func (m *Minecart) findRail(r *world.Region, pos mgl32.Vec3) (cube.Pos, uint32, bool) {
	at := world.BlockAt(pos)
	n := int32(1)
	if m.vel[1] < 0 {
		n = int32(math.Ceil(float64(-m.vel[1])))
	}
	for range n + 1 {
		b, ok := r.Block(at, 0)
		if !ok {
			break
		}
		if isRailName(m.s.reg.Blocks.Name(b)) {
			return at, b, true
		}
		if m.s.solidBlock(b) {
			break
		}
		at = at.Side(cube.FaceDown)
	}
	return cube.Pos{}, 0, false
}

// railDir is the direction of a rail state, held to the table.
func railDir(states map[string]any) int {
	v, _ := states[statename.RailDirection].(int32)
	if v < 0 || int(v) >= len(railExits) {
		return 0
	}
	return int(v)
}

// railBit is whether a rail state is on.
func railBit(states map[string]any) bool {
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
	return mgl32.Vec3{dx*t + ax, y + cartOffset + cartAboveRail, dz*t + az}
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

// railSpeed is BDS's calculateMoveVelocity: slopes, the speed turned along the rail, a
// rider's push, the brake of a rail with no power. It returns the move, which may be
// slower than the cart's speed.
func (m *Minecart) railSpeed(dir int, brake *bool) mgl32.Vec3 {
	switch dir {
	case 2:
		m.vel[0] -= cartSlopePush
	case 3:
		m.vel[0] += cartSlopePush
	case 4:
		m.vel[2] += cartSlopePush
	case 5:
		m.vel[2] -= cartSlopePush
	}
	ex := railExits[dir]
	dx, dz := float64(ex[3]-ex[0]), float64(ex[5]-ex[2])
	vx, vz := float64(m.vel[0]), float64(m.vel[2])
	if vx*dx+vz*dz < 0 {
		dx, dz = -dx, -dz
	}
	speed := min(cartRailSpeedCap, math.Sqrt(vx*vx+vz*vz))
	length := math.Sqrt(dx*dx + dz*dz)
	m.vel[0], m.vel[2] = float32(dx*speed/length), float32(dz*speed/length)
	if m.riderPush() {
		*brake = false
	}
	if *brake {
		if m.vel[0]*m.vel[0]+m.vel[2]*m.vel[2] >= cartBrakeMin {
			m.vel = mgl32.Vec3{m.vel[0] * cartBrake, 0, m.vel[2] * cartBrake}
		} else {
			m.vel = mgl32.Vec3{}
		}
	}
	x, z := m.vel[0], m.vel[2]
	if m.rider() != nil {
		x *= cartRiddenScale
		z *= cartRiddenScale
	}
	return mgl32.Vec3{clampAbs(x, m.maxSpeed), 0, clampAbs(z, m.maxSpeed)}
}

// riderPush is a rider walking forward starting a cart that is almost still, the way it
// looks. True if it pushed.
func (m *Minecart) riderPush() bool {
	p := m.rider()
	if p == nil || p.entity == nil || p.move.forward <= 0 {
		return false
	}
	if m.vel[0]*m.vel[0]+m.vel[2]*m.vel[2] >= cartPushInputLimit {
		return false
	}
	yaw := float64(p.entity.Rotation().Yaw) * math.Pi / 180
	m.vel[0] -= float32(math.Sin(yaw)) * cartPushInput
	m.vel[2] += float32(math.Cos(yaw)) * cartPushInput
	return true
}

// moveBy is the actor move: stopped by the blocks' collision boxes, Y first.
func (m *Minecart) moveBy(r *world.Region, pos, step mgl32.Vec3) mgl32.Vec3 {
	lo := mgl32.Vec3{pos[0] - cartHalfWidth, pos[1] - cartOffset, pos[2] - cartHalfWidth}
	hi := mgl32.Vec3{pos[0] + cartHalfWidth, lo[1] + cartHeight, pos[2] + cartHalfWidth}
	hitY := false
	m.stacked, m.stackedAt = appendStacked(r, m.entity, m.stacked, m.stackedAt, lo, hi)
	for _, axis := range [...]int{1, 0, 2} {
		d := m.s.shapes().Sweep(r, lo, hi, axis, step[axis])
		for _, o := range m.stackedAt {
			d = shape.Clip(lo, hi, o.at, o.box, axis, d)
		}
		if d != step[axis] {
			m.vel[axis] = 0
			if axis == 1 {
				hitY = true
			}
		}
		lo[axis] += d
		hi[axis] += d
		pos[axis] += d
	}
	m.onGround = hitY && step[1] < 0
	if m.onGround {
		m.vel[1] = m.s.shapes().Bounce(r, mgl32.Vec3{pos[0], lo[1], pos[2]}, step[1]) * cartBounceKeep
	}
	return pos
}

// cartStackBox is a cart's box from its lower corner, as another cart's move meets it.
var cartStackBox = registry.Box{0, 0, 0, 2 * cartHalfWidth, cartHeight, 2 * cartHalfWidth}

// clampAbs holds v to within limit of 0.
func clampAbs(v, limit float32) float32 { return max(-limit, min(limit, v)) }

// afterRail is BDS's position after a rail move: up or down a slope at its end, the speed
// the height changed gives, and the speed turned on to the next block's line.
func (m *Minecart) afterRail(r *world.Region, rail cube.Pos, before mgl32.Vec3, dir int, pos mgl32.Vec3) mgl32.Vec3 {
	ex := railExits[dir]
	fx, fz := cartFloor(pos[0]), cartFloor(pos[2])
	rx, rz := int32(rail[0]), int32(rail[2]) //nolint:gosec // in the world
	switch {
	case (dir == 5 || dir == 2) && fx-rx == ex[0] && fz-rz == ex[2]:
		pos[1] += float32(ex[1])
	case (dir == 3 || dir == 4) && fx-rx == ex[3] && fz-rz == ex[5]:
		pos[1] += float32(ex[4])
	}
	yBefore, okBefore := m.s.railHeight(r, before)
	yNow, okNow := m.s.railHeight(r, pos)
	if okBefore && okNow {
		if h := hypot(m.vel[0], m.vel[2]); h > 0 {
			scale := ((yBefore-yNow)*cartHillGain + h) / h
			m.vel[0] *= scale
			m.vel[2] *= scale
		}
		pos[1] = yNow
	}
	if nx := cartFloor(pos[0]); nx != rx || fz != rz {
		h := hypot(m.vel[0], m.vel[2])
		m.vel[0], m.vel[2] = float32(nx-rx)*h, float32(fz-rz)*h
	}
	return pos
}

func hypot(x, z float32) float32 { return float32(math.Sqrt(float64(x*x + z*z))) }

func cartFloor(v float32) int32 { return int32(math.Floor(float64(v))) }

// railHeight is BDS's getPos: the height of the rail at a position, if there is one there
// or one lower.
func (s *Host) railHeight(r *world.Region, pos mgl32.Vec3) (float32, bool) {
	at := world.BlockAt(pos)
	if s.railBlock(r, at.Side(cube.FaceDown)) {
		at = at.Side(cube.FaceDown)
	}
	b, ok := r.Block(at, 0)
	if !ok || !isRailName(s.reg.Blocks.Name(b)) {
		return 0, false
	}
	ex := railExits[railDir(s.reg.Blocks.States(b))]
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

// boost is BDS's calculateGoldenRailSpeedIncrease: more speed if moving, and if not, a
// push away from a solid block behind it.
func (m *Minecart) boost(r *world.Region, rail cube.Pos, dir int) {
	h := hypot(m.vel[0], m.vel[2])
	if h > cartBoostFrom {
		m.vel[0] += m.vel[0] / h * cartBoost
		m.vel[2] += m.vel[2] / h * cartBoost
		return
	}
	switch dir {
	case 1:
		if m.s.railKickOff(r, rail.Side(cube.FaceWest)) {
			m.vel[0] = cartKick
		} else if m.s.railKickOff(r, rail.Side(cube.FaceEast)) {
			m.vel[0] = -cartKick
		}
	case 0:
		if m.s.railKickOff(r, rail.Side(cube.FaceNorth)) {
			m.vel[2] = cartKick
		} else if m.s.railKickOff(r, rail.Side(cube.FaceSouth)) {
			m.vel[2] = -cartKick
		}
	}
}

// railKickOff matches BDS: BDS's flags as Helix has
// them, with the full blocks that give power left out by name.
func (s *Host) railKickOff(r *world.Region, pos cube.Pos) bool {
	b, ok := r.Block(pos, 0)
	if !ok || !s.solidBlock(b) {
		return false
	}
	switch s.reg.Blocks.Name(b) {
	case blockname.RedstoneBlock, blockname.Observer, blockname.Target:
		return false
	}
	return true
}

// turn is BDS's postNormalTick rotation: it faces the way it moves, and flips over rather
// than turn right round.
func (m *Minecart) turn(from, to mgl32.Vec3, rot world.Rotation) world.Rotation {
	yaw := rot.Yaw
	dx, dz := from[0]-to[0], from[2]-to[2]
	if dx*dx+dz*dz > cartMoved {
		yaw = float32(math.Atan2(float64(dz), float64(dx)) * 180 / math.Pi)
		if m.flipped {
			yaw += 180
		}
	}
	d := wrapDegrees(yaw - rot.Yaw)
	if d < -cartTurnFlip || d >= cartTurnFlip {
		yaw += 180
		m.flipped = !m.flipped
	}
	yaw = wrapDegrees(yaw)
	return world.Rotation{Yaw: yaw, HeadYaw: yaw}
}

func wrapDegrees(v float32) float32 {
	v = float32(math.Mod(float64(v), 360))
	switch {
	case v >= 180:
		v -= 360
	case v < -180:
		v += 360
	}
	return v
}

// railSensor is RailActivatorSystem: every tick on an activator rail, with no edge. Power
// throws out a rider, stops a hopper and lights TNT; a rail with no power starts a hopper
// again. Other blocks do nothing: no vanilla cart sets check_block_types.
func (m *Minecart) railSensor(r *world.Region, pos mgl32.Vec3) {
	at := world.BlockAt(pos)
	if m.s.railBlock(r, at.Side(cube.FaceDown)) {
		at = at.Side(cube.FaceDown)
	}
	b, ok := r.Block(at, 0)
	if !ok || m.s.reg.Blocks.Name(b) != blockname.ActivatorRail {
		return
	}
	on := railBit(m.s.reg.Blocks.States(b))
	switch {
	case m.spec.rides:
		if on {
			letOffAll(m)
			m.activatorShake()
		}
	case m.spec.hopper:
		m.hopperOff = on
	case m.spec.tnt:
		if on {
			// A rail lights it without a sound, as measured on BDS 1.26.70.
			m.light(cartTNTFuse)
		}
	}
}
