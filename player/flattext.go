package player

import (
	"image/color"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// Flat debug text: text shapes with their own rotation, laid on a floor or a wall in the
// world instead of turning to face the camera. Rotations are in degrees, x first: x 90
// lays the text down facing up, x 0 stands it up; y is the yaw it reads along. The client
// draws only the front (no mirrored back) and no background. Clients on 1.21.130 and older
// draw these as ordinary facing text: their wire format has no rotation flags for text.

const (
	// flatFloorX and flatFloorZ are the offset from a block's centre where flat floor text
	// is put, turned with the text's yaw. 0 puts the shape's location on the centre; if the
	// client's text anchor is not the text's middle, the text sits off-centre and these
	// take the shift (to be confirmed in game with /debug texttest).
	flatFloorX = 0
	flatFloorZ = 0
	// flatLift is how far above a surface flat text lies, in blocks: just enough that the
	// surface does not hide it.
	flatLift = 0.02
	// flatWallScale is the scale of flat labels on walls, large enough to read from a few
	// blocks away.
	flatWallScale = 2.5
	// flatWallOut is how far in front of its wall a wall label stands, in blocks.
	flatWallOut = 0.05
	// flatTestSeconds is how long /debug texttest's labels stay.
	flatTestSeconds = 10
	// flatTestDistance is how far from the player /debug texttest's floor letters lie, and
	// flatTestWall its wall labels stand, in blocks.
	flatTestDistance = 3
	flatTestWall     = 6
	// flatTestShapeBase is the first debug shape ID of /debug texttest, after every view's.
	flatTestShapeBase = 15 << debugShapeShift
)

// flatYaw is the yaw flat text takes to read upright for a viewer looking along yaw
// (degrees): the viewer's yaw snapped to the nearest 90, so text only turns when the
// viewer turns past a diagonal and the labels are not resent while it looks around.
func flatYaw(yaw float32) float32 {
	y := math.Mod(float64(yaw), 360)
	if y < 0 {
		y += 360
	}
	return float32(math.Mod(math.Round(y/90)*90, 360))
}

// flatFloorAt is where flat text lies on a surface h blocks above the bottom of the block
// at pos, for text of yaw (degrees).
func flatFloorAt(pos cube.Pos, h, yaw float32) mgl32.Vec3 {
	s, c := math.Sincos(float64(yaw) * math.Pi / 180)
	x := flatFloorX*float32(c) - flatFloorZ*float32(s)
	z := flatFloorX*float32(s) + flatFloorZ*float32(c)
	return mgl32.Vec3{float32(pos[0]) + 0.5 + x, float32(pos[1]) + h + flatLift, float32(pos[2]) + 0.5 + z}
}

// flatData is the text shape data of flat text.
func flatData(text string) *protocol.TextShape {
	return &protocol.TextShape{Text: text, UseRotation: true, BackgroundColour: protocol.Option(color.RGBA{}), DepthTest: true}
}

// Compass yaws (degrees, Bedrock's: 0 looks south, +Z, and 90 west, -X).
const (
	// yawSouth, yawWest, yawNorth and yawEast are the yaws of looking that way.
	yawSouth = 0
	yawWest  = 90
	yawNorth = 180
	yawEast  = 270
)

// wallYaw is the yaw of upright flat text that reads for a viewer looking along yaw (snapped
// to 90 degrees). The client turns upright text the other way round about the Z axis: a
// text turned to 90 or 270 faces east or west as expected, but one turned to 0 or 180 shows
// its back to a viewer looking north or south, who then sees nothing (front faces only). So
// north and south walls take the opposite yaw. Seen in game: the chunk view's North and South
// labels were missing while East and West showed.
func wallYaw(yaw float32) float32 {
	y := flatYaw(yaw)
	if y == yawSouth || y == yawNorth {
		y = float32(math.Mod(float64(y)+180, 360))
	}
	return y
}

// DebugTextTest lays flat test labels around the player for flatTestSeconds: "N", "E",
// "S" and "W" on the floor flatTestDistance blocks that way, upright for where the player
// looks, and "North" to "West" upright flatTestWall blocks that way, reading towards the
// player. They show which way flat text turns and how large it is. Runs: the player's
// region.
func (p *Player) DebugTextTest() {
	if p.entity == nil {
		return
	}
	feet := p.feet()
	at := cube.Pos{int(math.Floor(float64(feet[0]))), int(math.Floor(float64(feet[1]))), int(math.Floor(float64(feet[2])))}
	floorYaw := flatYaw(p.entity.Rotation().Yaw)
	dirs := [...]struct {
		short, long string
		dx, dz      int
		look        float32
	}{
		{"§eN", "§eNorth §f(-Z)", 0, -1, yawNorth},
		{"§eE", "§eEast §f(+X)", 1, 0, yawEast},
		{"§eS", "§eSouth §f(+Z)", 0, 1, yawSouth},
		{"§eW", "§eWest §f(-X)", -1, 0, yawWest},
	}
	shapes := make([]protocol.PrimitiveShape, 0, 2*len(dirs))
	for i, d := range dirs {
		floor := cube.Pos{at[0] + d.dx*flatTestDistance, at[1] - 1, at[2] + d.dz*flatTestDistance}
		shapes = append(shapes, protocol.PrimitiveShape{
			NetworkID: flatTestShapeBase + uint64(2*i), Type: protocol.Option(protocol.PrimitiveShapeText), //nolint:gosec // four
			Location: protocol.Option(flatFloorAt(floor, 1, floorYaw)), Rotation: protocol.Option(mgl32.Vec3{90, floorYaw, 0}),
			TotalTimeLeft: protocol.Option(float32(flatTestSeconds)), Colour: protocol.Option(hitboxColour), ExtraShapeData: flatData(d.short),
		})
		wall := mgl32.Vec3{feet[0] + float32(d.dx*flatTestWall), feet[1] + playerEyeHeight, feet[2] + float32(d.dz*flatTestWall)}
		shapes = append(shapes, protocol.PrimitiveShape{
			NetworkID: flatTestShapeBase + uint64(2*i+1), Type: protocol.Option(protocol.PrimitiveShapeText), //nolint:gosec // four
			Location: protocol.Option(wall), Rotation: protocol.Option(mgl32.Vec3{0, wallYaw(d.look), 0}), Scale: protocol.Option(float32(flatWallScale)),
			TotalTimeLeft: protocol.Option(float32(flatTestSeconds)), Colour: protocol.Option(hitboxColour), ExtraShapeData: flatData(d.long),
		})
	}
	p.send(&packet.PrimitiveShapes{Shapes: shapes})
}
