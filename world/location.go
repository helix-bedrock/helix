package world

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/world/cube"
)

// Location is a place in a dimension and the way something there faces: a player's
// Location is its feet, its dimension and its rotation. The zero Location is in no
// dimension.
type Location struct {
	Dimension *Dimension
	Position  mgl32.Vec3
	Rotation  Rotation
}

// BlockPos is the block Position is in.
func (l Location) BlockPos() cube.Pos { return BlockAt(l.Position) }

// Direction is the unit vector the Location's rotation looks along.
func (l Location) Direction() mgl32.Vec3 { return l.Rotation.Direction() }

// Add is l moved by v, facing the same way.
func (l Location) Add(v mgl32.Vec3) Location {
	l.Position = l.Position.Add(v)
	return l
}

// Distance is how far o's position is from l's. Two Locations in different dimensions are
// infinitely far apart; one in no dimension is measured from either.
func (l Location) Distance(o Location) float32 {
	if l.Dimension != nil && o.Dimension != nil && l.Dimension != o.Dimension {
		return float32(math.Inf(1))
	}
	return l.Position.Sub(o.Position).Len()
}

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
