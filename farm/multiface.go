package farm

import (
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// stateMultiFace is the state of the faces a multi-face block clings to.
const stateMultiFace = "multi_face_direction_bits"

// multiFaceAll is every face bit of a multi-face block.
const multiFaceAll = 63

// multiFaceNames are the blocks that cling to the faces around them (stateInfo.crop).
var multiFaceNames = [...]string{"minecraft:resin_clump", "minecraft:glow_lichen", "minecraft:sculk_vein"}

// multiFaceFaces are the faces a multi-face block clings to, by bit.
var multiFaceFaces = [6]cube.Face{cube.FaceDown, cube.FaceUp, cube.FaceSouth, cube.FaceWest, cube.FaceNorth, cube.FaceEast}

// newMultiFaces fills the multi-face states into t.info.
func (t *Ticker) newMultiFaces() {
	for i, name := range multiFaceNames {
		for bits := range int32(multiFaceAll + 1) {
			if id, ok := t.blocks.StateID(name, map[string]any{stateMultiFace: bits}); ok {
				t.multiFace[i][bits] = id
				t.info[id] = stateInfo{kind: kindMultiFace, age: int8(bits), crop: uint8(i)} //nolint:gosec // small
			}
		}
	}
}

// multiFaceAttached is the faces of bits that still have a block holding them.
func (t *Ticker) multiFaceAttached(r *world.Region, pos cube.Pos, bits int) int {
	kept := bits
	for i, f := range multiFaceFaces {
		if bits&(1<<i) != 0 && !t.vineHolds(r, pos.Side(f), f.Opposite()) {
			kept &^= 1 << i
		}
	}
	return kept
}

// multiFaceNeighbourChanged drops the faces that lost their block; with none left the
// block's tick breaks it. A block with no faces set is left alone.
func (t *Ticker) multiFaceNeighbourChanged(r *world.Region, pos cube.Pos, block uint32, s stateInfo) {
	if s.age == 0 {
		return
	}
	kept := t.multiFaceAttached(r, pos, int(s.age))
	switch {
	case kept == 0:
		r.ScheduleTick(pos, block, surviveDelay, 0)
	case kept != int(s.age):
		if id := t.multiFace[s.crop][kept]; id != 0 {
			r.SetBlock(pos, 0, id)
		}
	}
}
