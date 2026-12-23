package farm

import (
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/game/direction"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// multiFaceNames are the blocks that cling to the faces around them (stateInfo.crop).
var multiFaceNames = [...]string{blockname.ResinClump, blockname.GlowLichen, blockname.SculkVein}

// newMultiFaces fills the multi-face states into t.info.
func (t *Ticker) newMultiFaces() {
	for i, name := range multiFaceNames {
		for bits := range int32(direction.MultiFaceBits + 1) {
			if id, ok := t.blocks.StateID(name, map[string]any{statename.MultiFaceDirectionBits: bits}); ok {
				t.multiFace[i][bits] = id
				t.info[id] = stateInfo{kind: kindMultiFace, age: int8(bits), crop: uint8(i)} //nolint:gosec // small
			}
		}
	}
}

// multiFaceAttached is the faces of bits that still have a block holding them.
func (t *Ticker) multiFaceAttached(r *world.Region, pos cube.Pos, bits int) int {
	kept := bits
	for f := cube.FaceDown; f <= cube.FaceEast; f++ {
		if bit := int(direction.MultiFaceBit(f)); bits&bit != 0 && !t.vineHolds(r, pos.Side(f), f.Opposite()) {
			kept &^= bit
		}
	}
	return kept
}

// multiFaceNeighbourChanged drops the faces that lost their block; with none left the
// block's tick breaks it. A block with no faces set is left alone. One that was copied (from is its
// own place) looks only at the block above it, and goes when it has no faces. Measured on BDS.
func (t *Ticker) multiFaceNeighbourChanged(r *world.Region, pos, from cube.Pos, block uint32, s stateInfo) {
	copied := from == pos
	if s.age == 0 && !copied {
		return
	}
	kept := t.multiFaceAttached(r, pos, int(s.age))
	if copied {
		kept |= int(s.age) &^ int(direction.MultiFaceBit(cube.FaceUp))
	}
	switch {
	case kept == 0:
		r.ScheduleTick(pos, block, surviveDelay, 0)
	case kept != int(s.age):
		if id := t.multiFace[s.crop][kept]; id != 0 {
			r.SetBlock(pos, 0, id)
		}
	}
}
