package dragon

import (
	"math"

	"github.com/helix-bedrock/entity/behavior"

	"github.com/helix-bedrock/helix/game/direction"
)

// How it flies.
const (
	// turnFirst is the turn speed it starts with.
	turnFirst = 0.7
	// climb is how much of the climb ratio goes into the vertical speed each tick.
	climb = 0.1
	// maxTurn is the most yaw error, in degrees, it turns by.
	maxTurn = 50
	// turnCap caps the speed the turn rate is divided by; yawDamp keeps that much of the yaw speed each
	// tick and yawStep is how much of it turns the yaw.
	turnCap = 40
	yawDamp = 0.8
	yawStep = 0.1
	// thrust is the push forward each tick; wallSlow slows the move in a wall.
	thrust   = 0.06
	wallSlow = 0.8
	// dragBase and dragAlign make the horizontal drag; dragUp is the vertical.
	dragBase  = 0.875
	dragAlign = 0.075
	dragUp    = 0.91
	// alignBase and alignShare weigh how well it heads for the target already.
	alignBase, alignShare = 0.33333334, 0.6666667
	// leastWay is the least distance to the sides it turns for.
	leastWay = 1e-5
	// sitPitch is its head's pitch while it sits.
	sitPitch = -45
)

// Flight is how an ender dragon flies toward a target. Start it with [NewFlight].
type Flight struct {
	// TurnSpeed is how fast it turns toward the target; YawSpeed is its turn of the tick.
	TurnSpeed, YawSpeed float32
	// InWall is set when its head, neck or body is in blocks it could not break.
	InWall bool
}

// NewFlight is the flight of a new dragon.
func NewFlight() Flight { return Flight{TurnSpeed: turnFirst} }

// Body is what the flight moves: where the dragon is, how fast it moves and where it looks.
type Body struct {
	Pos, Vel behavior.Vec3
	Yaw      float32
}

// Fly moves the body one tick toward the target, climbing by at most air, its air speed.
func (f *Flight) Fly(b *Body, target behavior.Vec3, air float32) {
	dx, dy, dz := target.X-b.Pos.X, target.Y-b.Pos.Y, target.Z-b.Pos.Z
	distSq := dx*dx + dy*dy + dz*dz
	if horiz := root(dx*dx + dz*dz); horiz > 0 {
		ratio := dy / horiz
		s := air
		if ratio <= air {
			s = max(ratio, -air)
		}
		b.Vel.Y += s * climb
	}
	b.Yaw = direction.WrapTurn(b.Yaw)
	var tx, ty, tz float32
	if dist := root(distSq); dist > 0 {
		tx, ty, tz = dx/dist, dy/dist, dz/dist
	}
	yaw := float64(b.Yaw * direction.DegToRad)
	lx, ly, lz := unit(float32(math.Sin(yaw)), b.Vel.Y, -float32(math.Cos(yaw)))
	align := max((lx*tx+ly*ty+lz*tz)*alignShare+alignBase, 0)
	if math.Abs(float64(dx)) > leastWay || math.Abs(float64(dz)) > leastWay {
		turn := 180 - float32(math.Atan2(float64(dx), float64(dz)))*direction.RadToDeg - b.Yaw
		turn = min(max(direction.WrapTurn(turn), -maxTurn), maxTurn)
		speed := root(b.Vel.X*b.Vel.X+b.Vel.Z*b.Vel.Z) + 1
		capped := min(speed, turnCap)
		k := capped / speed
		if f.TurnSpeed != 0 {
			k = f.TurnSpeed / capped / speed
		}
		f.YawSpeed = f.YawSpeed*yawDamp + k*turn
		b.Yaw += f.YawSpeed * yawStep
	}
	near := 2 / (distSq + 1)
	speed := thrust * (align*near + (1 - near))
	yaw = float64(b.Yaw * direction.DegToRad)
	b.Vel.X += speed * float32(math.Sin(yaw))
	b.Vel.Z -= speed * float32(math.Cos(yaw))
	move := b.Vel
	if f.InWall {
		move.X, move.Y, move.Z = move.X*wallSlow, move.Y*wallSlow, move.Z*wallSlow
	}
	b.Pos.X, b.Pos.Y, b.Pos.Z = b.Pos.X+move.X, b.Pos.Y+move.Y, b.Pos.Z+move.Z
	vx, vy, vz := unit(b.Vel.X, b.Vel.Y, b.Vel.Z)
	drag := dragBase + dragAlign*(vx*lx+vy*ly+vz*lz)
	b.Vel.X, b.Vel.Y, b.Vel.Z = b.Vel.X*drag, b.Vel.Y*dragUp, b.Vel.Z*drag
}

// root is the square root.
func root(v float32) float32 { return float32(math.Sqrt(float64(v))) }

// unit is the vector at length 1, or itself without a length.
func unit(x, y, z float32) (ux, uy, uz float32) {
	if l := root(x*x + y*y + z*z); l > 0 {
		return x / l, y / l, z / l
	}
	return x, y, z
}

// Look is the way its head looks: along the yaw and pitch, and up while it sits whatever the pitch.
func Look(yaw, pitch float32, sitting bool) behavior.Vec3 {
	if sitting {
		pitch = sitPitch
	}
	y, p := float64(yaw)*direction.DegToRad, float64(pitch)*direction.DegToRad
	return behavior.Vec3{
		X: float32(-math.Sin(y) * math.Cos(p)),
		Y: float32(-math.Sin(p)),
		Z: float32(math.Cos(y) * math.Cos(p)),
	}
}

// Its own sounds: its growl now and then while it flies, and a flap each wing beat.
const (
	// growlFirst is the growl timer it starts with; growlMin and growlSpread make the wait after each
	// growl, in ticks.
	growlFirst  = 100
	growlMin    = 200
	growlSpread = 200
	// flapAt is the wing beat's cosine the flap sound plays as it rises through.
	flapAt = -0.3
	// flapSit is the wing beat's step each tick while it sits; flapFly scales its step in flight, of
	// which wallFlap is left in a wall.
	flapSit  = 0.1
	flapFly  = 0.2
	wallFlap = 0.5
)

// Voice is when a dragon flaps and growls. Start it with [NewVoice].
type Voice struct {
	// flap is the wing beat, one per whole number; oldFlap is last tick's.
	flap, oldFlap float32
	// growl counts down the ticks to its next growl.
	growl int32
}

// NewVoice is the voice of a new dragon.
func NewVoice() Voice { return Voice{growl: growlFirst} }

// Sounds tells a tick's sounds: the flap as a wing beat rises and, while it flies, its growl now and
// then, whose next wait rnd draws. A silent dragon makes neither, and its growl waits.
func (v *Voice) Sounds(sitting, silent bool, rnd behavior.Random) (flaps, growls bool) {
	if silent {
		return false, false
	}
	flaps = cosTurn(v.oldFlap) <= flapAt && cosTurn(v.flap) >= flapAt
	if sitting {
		return flaps, false
	}
	if v.growl--; v.growl >= 0 {
		return flaps, false
	}
	v.growl = growlMin
	if rnd != nil {
		v.growl += rnd.NextInt(growlSpread)
	}
	return flaps, true
}

// Beat moves the wing beat on by last tick's move: faster when it dives, slower when it flies fast or
// is in a wall.
func (v *Voice) Beat(from, to behavior.Vec3, sitting, inWall bool) {
	v.oldFlap = v.flap
	if sitting {
		v.flap += flapSit
		return
	}
	dx, dy, dz := from.X-to.X, from.Y-to.Y, from.Z-to.Z
	step := flapFly / (root(dx*dx+dz*dz)*10 + 1) * float32(math.Exp2(float64(dy)))
	if inWall {
		step *= wallFlap
	}
	v.flap += step
}

// cosTurn is the cosine of t whole turns.
func cosTurn(t float32) float32 { return float32(math.Cos(float64(t) * 2 * math.Pi)) }
