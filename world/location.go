package world

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/world/cube"
)

// Direction is the unit vector the rotation looks along: yaw 0 faces south (+Z) and 90 west
// (-X), pitch 90 looks straight down. The head's yaw is not used.
func (r Rotation) Direction() mgl32.Vec3 { return LookVector(r.Yaw, r.Pitch) }

// LookVector is the unit vector of a yaw and a pitch in degrees, as Rotation.Direction.
func LookVector(yaw, pitch float32) mgl32.Vec3 {
	y, p := float64(yaw)*math.Pi/180, float64(pitch)*math.Pi/180
	return mgl32.Vec3{float32(-math.Sin(y) * math.Cos(p)), float32(-math.Sin(p)), float32(math.Cos(y) * math.Cos(p))}
}

// BlockAt is the block a position is in.
func BlockAt(v mgl32.Vec3) cube.Pos {
	return cube.Pos{int(math.Floor(float64(v[0]))), int(math.Floor(float64(v[1]))), int(math.Floor(float64(v[2])))}
}
