// Package direction is every direction the engine works with beyond the block
// faces and positions in the world library's cube package: the four cardinal
// directions, the numberings block states use for them, the orders BDS walks
// the sides of a block in, and turning a player's yaw into a direction.
//
// BDS numbers one direction several ways depending on the block, and the order
// it visits neighbours in changes what happens in the world. Both live here, so
// a system names what it means instead of keeping its own table of numbers. A
// system whose order is its own alone lists the faces itself.
//
// All values are plain and safe to use from any goroutine.
//
// API: stable
package direction

import (
	"math"

	"github.com/helix-bedrock/helix-data/sinetable"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/world/cube"
)

// The factors of an angle, for sums that must stay in float32 as the game's do; elsewhere use
// [Radians] and [Degrees], which round once less.
const (
	// DegToRad is the radians in a degree.
	DegToRad = math.Pi / 180
	// RadToDeg is the degrees in a radian.
	RadToDeg = 180 / math.Pi
)

// Radians turns an angle in degrees, as the game keeps every yaw and pitch, into radians.
func Radians(deg float64) float64 { return deg * math.Pi / 180 }

// Degrees turns an angle in radians into degrees.
func Degrees(rad float64) float64 { return rad * 180 / math.Pi }

// CardinalState is the block state most blocks keep a Cardinal in.
const CardinalState = statename.CardinalDirection

// Cardinal is one of the four horizontal directions, numbered as BDS's
// minecraft:cardinal_direction values and its yaw index are.
type Cardinal uint8

// The cardinal directions, in BDS's order.
const (
	South Cardinal = iota
	West
	North
	East
)

// cardinalMask keeps a Cardinal in range when it is used as an index.
const cardinalMask = 3

var (
	cardinalNames = [4]string{"south", "west", "north", "east"}
	cardinalFaces = [4]cube.Face{cube.FaceSouth, cube.FaceWest, cube.FaceNorth, cube.FaceEast}
	eastFirst     = [4]Cardinal{East, West, South, North}
	eastFirstOf   = [4]int{2, 1, 3, 0}
	northFirstOf  = [4]int{2, 3, 0, 1}
)

// Names returns the state value of each Cardinal, in order.
func Names() [4]string { return cardinalNames }

// Parse returns the Cardinal a state value names; false if it names none.
func Parse(name string) (Cardinal, bool) {
	for i, n := range cardinalNames {
		if n == name {
			return Cardinal(i), true //nolint:gosec // i is below 4
		}
	}
	return South, false
}

// ParseFace returns the face a state value names; false if it names none.
func ParseFace(name string) (cube.Face, bool) {
	for face := cube.FaceDown; face <= cube.FaceEast; face++ {
		if face.String() == name {
			return face, true
		}
	}
	return cube.FaceDown, false
}

// Of returns the Cardinal of a side face; false for the top, the bottom and
// anything that is not a face.
func Of(face cube.Face) (Cardinal, bool) {
	switch face {
	case cube.FaceSouth:
		return South, true
	case cube.FaceWest:
		return West, true
	case cube.FaceNorth:
		return North, true
	case cube.FaceEast:
		return East, true
	}
	return South, false
}

// FromEastFirst returns the Cardinal of a value in the east, west, south, north
// numbering; false if it is out of range.
func FromEastFirst(v int) (Cardinal, bool) {
	if v < 0 || v >= len(eastFirst) {
		return South, false
	}
	return eastFirst[v], true
}

// String returns the Cardinal's state value.
func (c Cardinal) String() string { return cardinalNames[c&cardinalMask] }

// Yaw returns the yaw in degrees that looks this way, from -90 for east to 180 for north.
func (c Cardinal) Yaw() float32 {
	if c == East {
		return -90
	}
	return float32(c&cardinalMask) * 90
}

// Opposite returns the direction the other way.
func (c Cardinal) Opposite() Cardinal { return (c ^ 2) & cardinalMask }

// Turned returns the direction after quarters quarter turns clockwise, seen from above.
func (c Cardinal) Turned(quarters int) Cardinal {
	return Cardinal(int(c)+quarters) & cardinalMask //nolint:gosec // masked
}

// VineBit is the bit of a side in a vine's vine_direction_bits: the side the block it hangs on
// is at.
func (c Cardinal) VineBit() int32 { return 1 << (c & cardinalMask) }

// VineBits is vine_direction_bits with every side set.
const VineBits = 1<<(East+1) - 1

// The bits of the top and bottom in multi_face_direction_bits; the sides follow from
// multiFaceSide up, in Cardinal's order.
const (
	multiFaceDown = 1 << iota
	multiFaceUp
	multiFaceSide
)

// MultiFaceBits is multi_face_direction_bits with every face set.
const MultiFaceBits = multiFaceSide<<(East+1) - 1

// MultiFaceBit is the bit of a face in the multi_face_direction_bits of glow lichen, sculk veins
// and resin clumps: the face the block they cling to is at. 0 for what is not a face.
func MultiFaceBit(face cube.Face) int32 {
	switch face {
	case cube.FaceDown:
		return multiFaceDown
	case cube.FaceUp:
		return multiFaceUp
	}
	if c, ok := Of(face); ok {
		return multiFaceSide << c
	}
	return 0
}

// Rail is how a rail lies, numbered as rail_direction values are.
type Rail int32

// The ways a rail lies: straight, going up towards a side, and the curves, named by the two
// sides they join. Only plain rails curve.
const (
	RailNorthSouth Rail = iota
	RailEastWest
	RailUpEast
	RailUpWest
	RailUpNorth
	RailUpSouth
	RailSouthEast
	RailSouthWest
	RailNorthWest
	RailNorthEast
)

// railEnds are the sides each Rail's ends point to, the raised end first.
var railEnds = [...][2]Cardinal{
	RailNorthSouth: {North, South}, RailEastWest: {East, West},
	RailUpEast: {East, West}, RailUpWest: {West, East}, RailUpNorth: {North, South}, RailUpSouth: {South, North},
	RailSouthEast: {South, East}, RailSouthWest: {South, West}, RailNorthWest: {North, West}, RailNorthEast: {North, East},
}

// Ascends reports whether one end of the rail is raised.
func (r Rail) Ascends() bool { return r >= RailUpEast && r <= RailUpSouth }

// Ends returns the sides the rail's ends point to, the raised end first; false for a number no
// rail has.
func (r Rail) Ends() (a, b Cardinal, ok bool) {
	if r < 0 || int(r) >= len(railEnds) {
		return South, South, false
	}
	return railEnds[r][0], railEnds[r][1], true
}

// RailBetween returns the rail whose ends point to a and b, with a raised if up is set; false if
// no rail lies like that.
func RailBetween(a, b Cardinal, up bool) (Rail, bool) {
	for i, e := range railEnds {
		r := Rail(i) //nolint:gosec // ten rails
		if r.Ascends() == up && (e == [2]Cardinal{a, b} || !up && e == [2]Cardinal{b, a}) {
			return r, true
		}
	}
	return RailNorthSouth, false
}

// Face returns the side face looking this way.
func (c Cardinal) Face() cube.Face { return cardinalFaces[c&cardinalMask] }

// FacesZ reports whether the direction lies along the Z axis.
func (c Cardinal) FacesZ() bool { return c&1 == 0 }

// Beside returns the two faces to either side of something looking this way:
// east then west, or north then south.
func (c Cardinal) Beside() [2]cube.Face {
	if c.FacesZ() {
		return [2]cube.Face{cube.FaceEast, cube.FaceWest}
	}
	return [2]cube.Face{cube.FaceNorth, cube.FaceSouth}
}

// EastFirst is the direction in the east, west, south, north numbering of
// stairs' weirdo_direction and trapdoors' direction states.
func (c Cardinal) EastFirst() int { return eastFirstOf[c&cardinalMask] }

// NorthFirst is the direction in the clockwise north, east, south, west
// numbering, which is also the Cardinal of the opposite side.
func (c Cardinal) NorthFirst() int { return northFirstOf[c&cardinalMask] }

// FromSteps is BDS's floor(f) & 3, for a yaw already divided into quarter turns.
func FromSteps(f float32) Cardinal {
	return Cardinal(int(math.Floor(float64(f))) & cardinalMask) //nolint:gosec // masked
}

// FromYaw is the direction a yaw in degrees looks in, by BDS's floor(yaw * 4 /
// 360 + 0.5) & 3.
func FromYaw(yaw float32) Cardinal { return FromSteps(yaw*4/360 + 0.5) }

// Clockwise returns the side faces clockwise from north.
func Clockwise() [4]cube.Face {
	return [4]cube.Face{cube.FaceNorth, cube.FaceEast, cube.FaceSouth, cube.FaceWest}
}

// Sides returns the side faces in Bedrock's own face order.
func Sides() [4]cube.Face {
	return [4]cube.Face{cube.FaceNorth, cube.FaceSouth, cube.FaceWest, cube.FaceEast}
}

// Spread returns the side faces in the order liquids spread to them. Each face's
// opposite is the one beside it: index i ^ 1.
func Spread() [4]cube.Face {
	return [4]cube.Face{cube.FaceWest, cube.FaceEast, cube.FaceNorth, cube.FaceSouth}
}

// Updates returns all six faces in the order BDS tells neighbours of a change.
func Updates() [6]cube.Face {
	return [6]cube.Face{cube.FaceWest, cube.FaceEast, cube.FaceSouth, cube.FaceNorth, cube.FaceUp, cube.FaceDown}
}

// Vertical reports whether a face is the top or bottom.
func Vertical(face cube.Face) bool { return face == cube.FaceDown || face == cube.FaceUp }

// Axis is one of the three axes, numbered as pillar_axis values are.
type Axis uint8

// The axes, in BDS's order.
const (
	AxisY Axis = iota
	AxisX
	AxisZ
)

// AxisOf returns the axis a face lies along. Anything that is not a side face is
// on the Y axis.
func AxisOf(face cube.Face) Axis {
	switch face {
	case cube.FaceNorth, cube.FaceSouth:
		return AxisZ
	case cube.FaceWest, cube.FaceEast:
		return AxisX
	}
	return AxisY
}

// BDS's sine table (helix-data's sinetable) has 65536 entries a full turn;
// angles are given to it in those units.
const (
	// UnitsPerRadian turns radians into sine table units.
	UnitsPerRadian = 10430.378
	sineQuarter    = 16384
	degreeRadians  = 0.017453292
)

// Units turns degrees into sine table units, as BDS does.
func Units(degrees float32) float32 { return degrees * degreeRadians * UnitsPerRadian }

// Sin is BDS's table sine of an angle in sine table units.
func Sin(units float32) float32 { return sinetable.At(units) }

// Cos is BDS's table cosine of an angle in sine table units.
func Cos(units float32) float32 { return Sin(units + sineQuarter) }

// WrapDegrees is the angle v within -180 up to but not 180.
func WrapDegrees(v float32) float32 {
	v = float32(math.Mod(float64(v), 360))
	switch {
	case v >= 180:
		v -= 360
	case v < -180:
		v += 360
	}
	return v
}

// WrapTurn is the angle d within -180 up to but not 180, as a mob's rotation step wraps it: it
// moves the angle by half a turn first, so its last digits can differ from [WrapDegrees].
func WrapTurn(d float32) float32 {
	m := float32(math.Mod(float64(d+180), 360))
	if m < 0 {
		m += 360
	}
	return m - 180
}
