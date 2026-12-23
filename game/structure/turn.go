package structure

import (
	"math"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/protocol"

	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/game/direction"
	"github.com/helix-bedrock/world/cube"
)

// How a structure turns as it is placed, matching BDS 1.26.70 (measured on a running BDS):
// the mirror goes first, then the rotation, then the box's corner goes to the load position.
// Cells and block states turn on whole cells, entities on their exact position.

// Turn is a placement's rotation and mirror.
type Turn struct {
	// Rotation is quarter turns clockwise seen from above, 0 to 3.
	Rotation uint8
	// Mirror is protocol.StructureMirrorNone, XAxis (flips north and south), ZAxis (flips
	// east and west) or BothAxes.
	Mirror uint8
}

// MirrorsX reports whether the turn flips north and south (the z axis), BDS's mirror "x".
func (t Turn) MirrorsX() bool {
	return t.Mirror == protocol.StructureMirrorXAxis || t.Mirror == protocol.StructureMirrorBothAxes
}

// MirrorsZ reports whether the turn flips east and west (the x axis), BDS's mirror "z".
func (t Turn) MirrorsZ() bool {
	return t.Mirror == protocol.StructureMirrorZAxis || t.Mirror == protocol.StructureMirrorBothAxes
}

// PlacedSize is the size of the box a structure of size fills once turned: a quarter turn
// swaps x and z.
func (t Turn) PlacedSize(size [3]int32) [3]int32 {
	if t.Rotation%2 == 1 {
		return [3]int32{size[2], size[1], size[0]}
	}
	return size
}

// Cell is where the template cell x, y, z of a structure of size lands, from the placed
// box's corner.
func (t Turn) Cell(size [3]int32, x, y, z int32) (int32, int32, int32) {
	px, pz := size[0]-1, size[2]-1
	if t.MirrorsX() {
		z = pz - z
	}
	if t.MirrorsZ() {
		x = px - x
	}
	switch t.Rotation % 4 {
	case 1:
		x, z = pz-z, x
	case 2:
		x, z = px-x, pz-z
	case 3:
		x, z = z, px-x
	}
	return x, y, z
}

// Entity is where an entity at e from the template's corner lands, from the placed box's
// corner, and its new yaw. Positions turn in whole sizes (not size-1), and the yaw takes
// BDS's own mirror pairing (x: -yaw, z: 180-yaw, both: yaw+180), then 90 degrees a turn.
func (t Turn) Entity(size [3]int32, e mgl32.Vec3, yaw float32) (mgl32.Vec3, float32) {
	sx, sz := float32(size[0]), float32(size[2])
	switch t.Mirror {
	case protocol.StructureMirrorXAxis:
		e[2] = sz - e[2]
		yaw = -yaw
	case protocol.StructureMirrorZAxis:
		e[0] = sx - e[0]
		yaw = 180 - yaw
	case protocol.StructureMirrorBothAxes:
		e[0], e[2] = sx-e[0], sz-e[2]
		yaw += 180
	}
	switch t.Rotation % 4 {
	case 1:
		e[0], e[2] = sz-e[2], e[0]
	case 2:
		e[0], e[2] = sx-e[0], sz-e[2]
	case 3:
		e[0], e[2] = e[2], sx-e[0]
	}
	yaw += 90 * float32(t.Rotation%4)
	return e, wrapYaw(yaw)
}

// Pitch is an entity's pitch after the turn: mirroring on one axis flips it, on both axes
// it stays, as in BDS.
func (t Turn) Pitch(pitch float32) float32 {
	if t.MirrorsX() != t.MirrorsZ() {
		return -pitch
	}
	return pitch
}

// Motion is an entity's speed v after the turn.
func (t Turn) Motion(v mgl32.Vec3) mgl32.Vec3 {
	if t.MirrorsX() {
		v[2] = -v[2]
	}
	if t.MirrorsZ() {
		v[0] = -v[0]
	}
	switch t.Rotation % 4 {
	case 1:
		v[0], v[2] = -v[2], v[0]
	case 2:
		v[0], v[2] = -v[0], -v[2]
	case 3:
		v[0], v[2] = v[2], -v[0]
	}
	return v
}

// Turned is a structure block's own rotation after the turn.
func (t Turn) Turned(rotation uint8) uint8 { return (rotation + t.Rotation) % 4 }

// Mirrored is a structure block's own mirror after the turn: the two mirrors of an axis
// cancel out.
func (t Turn) Mirrored(mirror uint8) uint8 {
	return mirror ^ t.Mirror // the two axes are a bit each
}

// Corner is a box corner after the turn, x, y, z from the corner of the block it is
// measured from. The block itself keeps its place.
func (t Turn) Corner(x, y, z int32) (int32, int32, int32) {
	return t.Cell([3]int32{2, 1, 2}, x, y, z)
}

// wrapYaw holds a yaw to -180 up to (not including) 180 degrees.
func wrapYaw(yaw float32) float32 {
	y := math.Mod(float64(yaw)+180, 360)
	if y < 0 {
		y += 360
	}
	return float32(y - 180)
}

// States turns a block's states as BDS does, in place: mirror first, then the rotation. states
// are all of the block's: a few kinds of block keep a state their own way, and the states they
// have tell them apart. States BDS does not turn stay as they are.
func (t Turn) States(states map[string]any) {
	_, door := states[statename.DoorHingeBit]
	_, halves := states[statename.UpsideDownBit]
	for key, v := range states {
		switch v := v.(type) {
		case int32:
			states[key] = t.turnInt(key, v, halves)
		case string:
			states[key] = t.turnString(key, v, door)
		case uint8:
			// A door's hinge changes sides when it is seen in one mirror.
			if key == statename.DoorHingeBit && t.MirrorsX() != t.MirrorsZ() {
				states[key] = 1 - v
			}
		}
	}
}

// cardinal is where a direction points after the turn.
func (t Turn) cardinal(c direction.Cardinal) direction.Cardinal {
	if c.FacesZ() && t.MirrorsX() || !c.FacesZ() && t.MirrorsZ() {
		c = c.Opposite()
	}
	return c.Turned(int(t.Rotation))
}

// turnInt is the number state key after the turn. halves is set for a block that can hang
// upside down, which of those with a "direction" only trapdoors can: theirs starts at east.
func (t Turn) turnInt(key string, v int32, halves bool) int32 {
	switch key {
	case statename.FacingDirection:
		if c, ok := direction.Of(cube.Face(v)); ok {
			return int32(t.cardinal(c).Face()) //nolint:gosec // one of six faces
		}
	case statename.Direction:
		if halves {
			return t.turnEastFirst(v)
		}
		if c := direction.Cardinal(v); int32(c) == v && c <= direction.East { //nolint:gosec // checked
			return int32(t.cardinal(c))
		}
	case statename.WeirdoDirection, statename.CoralDirection:
		return t.turnEastFirst(v)
	case statename.GroundSignDirection:
		return t.turnSign(v)
	case statename.RailDirection:
		return int32(t.turnRail(direction.Rail(v)))
	case statename.VineDirectionBits:
		return t.turnBits(v, direction.Cardinal.VineBit)
	case statename.MultiFaceDirectionBits:
		return t.turnBits(v, func(c direction.Cardinal) int32 { return direction.MultiFaceBit(c.Face()) })
	}
	return v
}

// turnEastFirst turns a direction numbered from east (trapdoors, stairs, coral wall fans).
func (t Turn) turnEastFirst(v int32) int32 {
	if c, ok := direction.FromEastFirst(int(v)); ok {
		return int32(t.cardinal(c).EastFirst()) //nolint:gosec // 0 to 3
	}
	return v
}

// turnRail turns a rail by where its two ends point.
func (t Turn) turnRail(rail direction.Rail) direction.Rail {
	if a, b, ok := rail.Ends(); ok {
		if turned, ok := direction.RailBetween(t.cardinal(a), t.cardinal(b), rail.Ascends()); ok {
			return turned
		}
	}
	return rail
}

// turnString is the named state key after the turn. A door's direction mirrors on the other
// axis than every other block's, as measured on BDS.
func (t Turn) turnString(key, v string, door bool) string {
	switch key {
	case statename.CardinalDirection, statename.BlockFace, statename.MinecraftFacingDirection,
		statename.TorchFacingDirection, statename.LeverDirection:
		c, ok := direction.Parse(v)
		switch {
		case !ok:
			// Up, down and a torch's top stay; a lever on a floor or ceiling lies along an axis.
			if turned, lies := otherAxis[v]; lies && t.Rotation%2 == 1 {
				return turned
			}
			return v
		case door && key == statename.CardinalDirection && t.MirrorsX() != t.MirrorsZ():
			return t.cardinal(c.Opposite()).String()
		}
		return t.cardinal(c).String()
	case statename.PillarAxis, statename.PortalAxis:
		if turned, ok := otherAxis[v]; ok && t.Rotation%2 == 1 {
			return turned
		}
	}
	return v
}

// otherAxis is each named axis after a quarter turn; the names not listed stay.
var otherAxis = map[string]string{
	statename.ValueX: statename.ValueZ, statename.ValueZ: statename.ValueX,
	statename.ValueDownEastWest: statename.ValueDownNorthSouth, statename.ValueDownNorthSouth: statename.ValueDownEastWest,
	statename.ValueUpEastWest: statename.ValueUpNorthSouth, statename.ValueUpNorthSouth: statename.ValueUpEastWest,
}

// turnSign turns a standing sign or banner's 16 directions: mirror x is (8-v), mirror z
// (16-v), a quarter turn +4.
func (t Turn) turnSign(v int32) int32 {
	if t.MirrorsX() {
		v = (8 - v + 16) % 16
	}
	if t.MirrorsZ() {
		v = (16 - v) % 16
	}
	return (v + 4*int32(t.Rotation%4)) % 16
}

// turnBits turns a face mask, bit giving the mask's bit of each side: each moves to its turned
// side, and other bits (down and up) stay.
func (t Turn) turnBits(v int32, bit func(direction.Cardinal) int32) int32 {
	out := v
	for c := direction.South; c <= direction.East; c++ {
		out &^= bit(c)
	}
	for c := direction.South; c <= direction.East; c++ {
		if v&bit(c) != 0 {
			out |= bit(t.cardinal(c))
		}
	}
	return out
}

// Keeps reports whether a load keeps the cell with index i, as BDS picks: none at
// integrity 0 or less, all at 100 or more, else one draw per cell from a Mersenne Twister
// seeded with seed + i, the cell kept when integrity is above the draw times 100.
func Keeps(integrity float32, seed uint32, i int32) bool {
	switch {
	case integrity <= 0:
		return false
	case integrity >= 100:
		return true
	}
	draw := float32(float64(FirstRandom(seed+uint32(i))) / (1 << 32)) //nolint:gosec // the index is the low 32 bits, as BDS
	return integrity > draw*100
}

// FirstRandom is the first output of a 32-bit Mersenne Twister (MT19937) seeded with seed.
// Only the state words the first output reads are made.
func FirstRandom(seed uint32) uint32 {
	var mt [398]uint32
	mt[0] = seed
	for i := 1; i < len(mt); i++ {
		mt[i] = 1812433253*(mt[i-1]^(mt[i-1]>>30)) + uint32(i) //nolint:gosec // i < 398
	}
	y := (mt[0] & 0x80000000) | (mt[1] & 0x7fffffff)
	v := mt[397] ^ (y >> 1)
	if y&1 != 0 {
		v ^= 0x9908b0df
	}
	v ^= v >> 11
	v ^= (v << 7) & 0x9d2c5680
	v ^= (v << 15) & 0xefc60000
	v ^= v >> 18
	return v
}

// Seed is the seed a /structure seed argument names, as BDS reads it: a decimal
// integer is that number, any other text its Java-style string hash (31*h + c).
func Seed(s string) uint32 {
	if n, ok := parseInt32(s); ok {
		return uint32(n) //nolint:gosec // the seed is the number's 32 bits, as BDS
	}
	var h uint32
	for _, c := range []byte(s) {
		h = 31*h + uint32(c)
	}
	return h
}

// parseInt32 reads a decimal integer with an optional sign; false for anything else or
// a number past 32 bits.
func parseInt32(s string) (int32, bool) {
	neg := strings.HasPrefix(s, "-")
	digits := strings.TrimPrefix(strings.TrimPrefix(s, "-"), "+")
	if digits == "" || len(digits) > 10 {
		return 0, false
	}
	var n int64
	for _, c := range digits {
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + int64(c-'0')
	}
	if neg {
		n = -n
	}
	if n < math.MinInt32 || n > math.MaxInt32 {
		return 0, false
	}
	return int32(n), true
}
