package player

import (
	"math"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/protocol"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
)

// How a structure turns as it is placed, matching BDS 1.26.70 (measured on a running BDS):
// the mirror goes first, then the rotation, then the box's corner goes to the load position.
// Cells and block states turn on whole cells, entities on their exact position.

// structureTurn is a placement's rotation and mirror.
type structureTurn struct {
	// rotation is quarter turns clockwise seen from above, 0 to 3.
	rotation uint8
	// mirror is protocol.StructureMirrorNone, XAxis (flips north and south), ZAxis (flips
	// east and west) or BothAxes.
	mirror uint8
}

// mirrorsX reports whether the turn flips north and south (the z axis), BDS's mirror "x".
func (t structureTurn) mirrorsX() bool {
	return t.mirror == protocol.StructureMirrorXAxis || t.mirror == protocol.StructureMirrorBothAxes
}

// mirrorsZ reports whether the turn flips east and west (the x axis), BDS's mirror "z".
func (t structureTurn) mirrorsZ() bool {
	return t.mirror == protocol.StructureMirrorZAxis || t.mirror == protocol.StructureMirrorBothAxes
}

// placedSize is the size of the box a structure of size fills once turned: a quarter turn
// swaps x and z.
func (t structureTurn) placedSize(size [3]int32) [3]int32 {
	if t.rotation%2 == 1 {
		return [3]int32{size[2], size[1], size[0]}
	}
	return size
}

// cell is where the template cell x, y, z of a structure of size lands, from the placed
// box's corner.
func (t structureTurn) cell(size [3]int32, x, y, z int32) (int32, int32, int32) {
	px, pz := size[0]-1, size[2]-1
	if t.mirrorsX() {
		z = pz - z
	}
	if t.mirrorsZ() {
		x = px - x
	}
	switch t.rotation % 4 {
	case 1:
		x, z = pz-z, x
	case 2:
		x, z = px-x, pz-z
	case 3:
		x, z = z, px-x
	}
	return x, y, z
}

// entity is where an entity at e from the template's corner lands, from the placed box's
// corner, and its new yaw. Positions turn in whole sizes (not size-1), and the yaw takes
// BDS's own mirror pairing (x: -yaw, z: 180-yaw, both: yaw+180), then 90 degrees a turn.
func (t structureTurn) entity(size [3]int32, e mgl32.Vec3, yaw float32) (mgl32.Vec3, float32) {
	sx, sz := float32(size[0]), float32(size[2])
	switch t.mirror {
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
	switch t.rotation % 4 {
	case 1:
		e[0], e[2] = sz-e[2], e[0]
	case 2:
		e[0], e[2] = sx-e[0], sz-e[2]
	case 3:
		e[0], e[2] = e[2], sx-e[0]
	}
	yaw += 90 * float32(t.rotation%4)
	return e, wrapYaw(yaw)
}

// pitch is an entity's pitch after the turn: mirroring on one axis flips it, on both axes
// it stays, as in BDS.
func (t structureTurn) pitch(pitch float32) float32 {
	if t.mirrorsX() != t.mirrorsZ() {
		return -pitch
	}
	return pitch
}

// motion is an entity's speed v after the turn.
func (t structureTurn) motion(v mgl32.Vec3) mgl32.Vec3 {
	if t.mirrorsX() {
		v[2] = -v[2]
	}
	if t.mirrorsZ() {
		v[0] = -v[0]
	}
	switch t.rotation % 4 {
	case 1:
		v[0], v[2] = -v[2], v[0]
	case 2:
		v[0], v[2] = -v[0], -v[2]
	case 3:
		v[0], v[2] = v[2], -v[0]
	}
	return v
}

// turned is a structure block's own rotation after the turn.
func (t structureTurn) turned(rotation uint8) uint8 { return (rotation + t.rotation) % 4 }

// mirrored is a structure block's own mirror after the turn: the two mirrors of an axis
// cancel out.
func (t structureTurn) mirrored(mirror uint8) uint8 {
	return mirror ^ t.mirror // the two axes are a bit each
}

// corner is a box corner after the turn, x, y, z from the corner of the block it is
// measured from. The block itself keeps its place.
func (t structureTurn) corner(x, y, z int32) (int32, int32, int32) {
	return t.cell([3]int32{2, 1, 2}, x, y, z)
}

// structureBlock turns a structure block placed by a structure: its own rotation and
// mirror, and the box it saves or loads. Like BDS, only a saving block swaps its size; a
// loading one swaps it by its rotation.
func (t structureTurn) structureBlock(sb *StructureBlock) {
	size := sb.Size
	if sb.Mode == StructureModeLoad {
		size = structureTurn{rotation: sb.Rotation}.placedSize(size)
	}
	o := sb.Offset
	x0, y0, z0 := t.corner(o[0], o[1], o[2])
	x1, y1, z1 := t.corner(o[0]+size[0], o[1]+size[1], o[2]+size[2])
	sb.Offset = [3]int32{min(x0, x1), min(y0, y1), min(z0, z1)}
	if sb.Mode == StructureModeSave {
		sb.Size[0], sb.Size[2] = max(x0, x1)-sb.Offset[0], max(z0, z1)-sb.Offset[2]
	}
	sb.Rotation, sb.Mirror = t.turned(sb.Rotation), t.mirrored(sb.Mirror)
}

// wrapYaw holds a yaw to -180 up to (not including) 180 degrees.
func wrapYaw(yaw float32) float32 {
	y := math.Mod(float64(yaw)+180, 360)
	if y < 0 {
		y += 360
	}
	return float32(y - 180)
}

// turnStates turns a block's states as BDS does, in place: mirror first, then the
// rotation. name is the block's name, for the few blocks whose states turn their own way.
// States BDS does not turn stay as they are.
func (t structureTurn) turnStates(name string, states map[string]any) {
	door := strings.HasSuffix(name, "_door") || name == blockname.IronDoor
	trapdoor := strings.HasSuffix(name, "trapdoor")
	for key, v := range states {
		states[key] = t.turnState(key, v, door, trapdoor)
	}
}

// turnState is one state's value after the turn.
func (t structureTurn) turnState(key string, v any, door, trapdoor bool) any {
	switch key {
	case "facing_direction":
		if n, ok := v.(int32); ok {
			return t.turnInt(n, facingCycle, facingMirrorX, facingMirrorZ)
		}
	case statename.CardinalDirection, statename.BlockFace, statename.MinecraftFacingDirection:
		s, ok := v.(string)
		if !ok {
			break
		}
		if door && key == statename.CardinalDirection {
			// A door's direction mirrors on the other axis (its hinge toggles in turnHinge).
			return t.turnString(s, cardinalCycle, cardinalMirrorZ, cardinalMirrorX)
		}
		return t.turnString(s, cardinalCycle, cardinalMirrorX, cardinalMirrorZ)
	case "door_hinge_bit":
		if door && (t.mirror == protocol.StructureMirrorXAxis || t.mirror == protocol.StructureMirrorZAxis) {
			if b, ok := v.(uint8); ok {
				return 1 - b
			}
		}
	case "direction":
		n, ok := v.(int32)
		if !ok {
			break
		}
		if trapdoor {
			return t.turnInt(n, eastWestCycle, eastWestMirrorX, eastWestMirrorZ)
		}
		return t.turnInt(n, southWestCycle, southWestMirrorX, southWestMirrorZ)
	case "weirdo_direction", "coral_direction":
		if n, ok := v.(int32); ok {
			return t.turnInt(n, eastWestCycle, eastWestMirrorX, eastWestMirrorZ)
		}
	case "pillar_axis", "portal_axis":
		if s, ok := v.(string); ok && t.rotation%2 == 1 {
			switch s {
			case "x":
				return "z"
			case "z":
				return "x"
			}
		}
	case "ground_sign_direction":
		if n, ok := v.(int32); ok {
			return t.turnSign(n)
		}
	case "rail_direction":
		if n, ok := v.(int32); ok {
			return t.turnInt(n, railCycle, railMirrorX, railMirrorZ)
		}
	case "torch_facing_direction":
		if s, ok := v.(string); ok {
			return t.turnString(s, cardinalCycle, cardinalMirrorX, cardinalMirrorZ)
		}
	case "lever_direction":
		if s, ok := v.(string); ok {
			return t.turnString(s, leverCycle, cardinalMirrorX, cardinalMirrorZ)
		}
	case "vine_direction_bits":
		if n, ok := v.(int32); ok {
			return t.turnBits(n, vineBits)
		}
	case "multi_face_direction_bits":
		if n, ok := v.(int32); ok {
			return t.turnBits(n, multiFaceSides)
		}
	}
	return v
}

// stateMap is one step of a state's turn, value to value; values it does not list stay.
type stateMap[V comparable] map[V]V

// step is v after m.
func step[V comparable](m stateMap[V], v V) V {
	if n, ok := m[v]; ok {
		return n
	}
	return v
}

// turnInt turns an int state: cycle is a quarter turn, mirrorX and mirrorZ the mirrors.
func (t structureTurn) turnInt(v int32, cycle, mirrorX, mirrorZ stateMap[int32]) int32 {
	if t.mirrorsX() {
		v = step(mirrorX, v)
	}
	if t.mirrorsZ() {
		v = step(mirrorZ, v)
	}
	for range t.rotation % 4 {
		v = step(cycle, v)
	}
	return v
}

// turnString turns a string state as turnInt does.
func (t structureTurn) turnString(v string, cycle, mirrorX, mirrorZ stateMap[string]) string {
	if t.mirrorsX() {
		v = step(mirrorX, v)
	}
	if t.mirrorsZ() {
		v = step(mirrorZ, v)
	}
	for range t.rotation % 4 {
		v = step(cycle, v)
	}
	return v
}

// turnSign turns a standing sign or banner's 16 directions: mirror x is (8-v), mirror z
// (16-v), a quarter turn +4.
func (t structureTurn) turnSign(v int32) int32 {
	if t.mirrorsX() {
		v = (8 - v + 16) % 16
	}
	if t.mirrorsZ() {
		v = (16 - v) % 16
	}
	return (v + 4*int32(t.rotation%4)) % 16
}

// faceBits are the bits of a face mask state, in clockwise order north, east, south, west.
type faceBits [4]int32

// vineBits are vine_direction_bits' faces: 4 north, 8 east, 1 south, 2 west.
var vineBits = faceBits{4, 8, 1, 2}

// multiFaceSides are multi_face_direction_bits' side faces (down and up stay).
var multiFaceSides = faceBits{4, 8, 16, 32}

// turnBits turns a face mask: each face bit moves to its turned face.
func (t structureTurn) turnBits(v int32, faces faceBits) int32 {
	var all int32
	for _, b := range faces {
		all |= b
	}
	out := v &^ all
	for i, b := range faces {
		if v&b == 0 {
			continue
		}
		// i: 0 north, 1 east, 2 south, 3 west.
		if t.mirrorsX() && i%2 == 0 {
			i = 2 - i
		}
		if t.mirrorsZ() && i%2 == 1 {
			i = 4 - i
		}
		i = (i + int(t.rotation%4)) % 4
		out |= faces[i]
	}
	return out
}

// The turn tables, measured on BDS 1.26.70.
var (
	// facingCycle is facing_direction's quarter turn: 2 north, 5 east, 3 south, 4 west.
	facingCycle   = stateMap[int32]{2: 5, 5: 3, 3: 4, 4: 2}
	facingMirrorX = stateMap[int32]{2: 3, 3: 2}
	facingMirrorZ = stateMap[int32]{4: 5, 5: 4}
	// cardinalCycle is the named directions' quarter turn.
	cardinalCycle   = stateMap[string]{"north": "east", "east": "south", "south": "west", "west": "north"}
	cardinalMirrorX = stateMap[string]{"north": "south", "south": "north"}
	cardinalMirrorZ = stateMap[string]{"east": "west", "west": "east"}
	// leverCycle is lever_direction's quarter turn: the wall faces turn, the floor and
	// ceiling ones swap axis.
	leverCycle = stateMap[string]{
		"north": "east", "east": "south", "south": "west", "west": "north",
		"down_east_west": "down_north_south", "down_north_south": "down_east_west",
		"up_east_west": "up_north_south", "up_north_south": "up_east_west",
	}
	// eastWestCycle is the direction table with 0 east, 1 west, 2 south, 3 north
	// (trapdoors, stairs' weirdo_direction, coral wall fans).
	eastWestCycle   = stateMap[int32]{0: 2, 2: 1, 1: 3, 3: 0}
	eastWestMirrorX = stateMap[int32]{2: 3, 3: 2}
	eastWestMirrorZ = stateMap[int32]{0: 1, 1: 0}
	// southWestCycle is the direction table with 0 south, 1 west, 2 north, 3 east (tripwire
	// hooks and the other direction blocks).
	southWestCycle   = stateMap[int32]{0: 1, 1: 2, 2: 3, 3: 0}
	southWestMirrorX = stateMap[int32]{0: 2, 2: 0}
	southWestMirrorZ = stateMap[int32]{1: 3, 3: 1}
	// railCycle is rail_direction's quarter turn: 0 north-south, 1 east-west, 2 to 5
	// ascending east, west, north, south, 6 to 9 the curves.
	railCycle   = stateMap[int32]{0: 1, 1: 0, 2: 5, 5: 3, 3: 4, 4: 2, 6: 7, 7: 8, 8: 9, 9: 6}
	railMirrorX = stateMap[int32]{4: 5, 5: 4, 6: 9, 9: 6, 7: 8, 8: 7}
	railMirrorZ = stateMap[int32]{2: 3, 3: 2, 6: 7, 7: 6, 8: 9, 9: 8}
)

// structureKeeps reports whether a load keeps the cell with index i, as BDS picks: none at
// integrity 0 or less, all at 100 or more, else one draw per cell from a Mersenne Twister
// seeded with seed + i, the cell kept when integrity is above the draw times 100.
func structureKeeps(integrity float32, seed uint32, i int32) bool {
	switch {
	case integrity <= 0:
		return false
	case integrity >= 100:
		return true
	}
	draw := float32(float64(mtFirst(seed+uint32(i))) / (1 << 32)) //nolint:gosec // the index is the low 32 bits, as BDS
	return integrity > draw*100
}

// mtFirst is the first output of a 32-bit Mersenne Twister (MT19937) seeded with seed.
// Only the state words the first output reads are made.
func mtFirst(seed uint32) uint32 {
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

// StructureSeed is the seed a /structure seed argument names, as BDS reads it: a decimal
// integer is that number, any other text its Java-style string hash (31*h + c).
func StructureSeed(s string) uint32 {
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
