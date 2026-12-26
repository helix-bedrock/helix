package fall

import (
	"strings"

	"github.com/helix-bedrock/helix-data/blockfamily"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// concrete is the family of the blocks that concrete powder hardens into, colour for colour.
const concrete blockfamily.Family = "_concrete"

// hardenedState returns the concrete of the colour of the concrete powder name, 0 if name is no
// concrete powder.
func hardenedState(blocks *registry.Blocks, name string) uint32 {
	colour, ok := strings.CutSuffix(name, string(blockfamily.ConcretePowder))
	if !ok {
		return 0
	}
	b, _ := blocks.Block(colour + string(concrete))
	return b
}

// hardens reports whether block is a concrete powder that hardens at pos: water over it or on one of
// its four sides, as BDS. Water under it does not count, nor does the water inside another block.
func (t *Table) hardens(r *world.Region, pos cube.Pos, block uint32) bool {
	if t.state(block).hardened == 0 {
		return false
	}
	for _, f := range [...]cube.Face{cube.FaceUp, cube.FaceNorth, cube.FaceSouth, cube.FaceWest, cube.FaceEast} {
		if t.isWater(r, pos.Side(f)) {
			return true
		}
	}
	return false
}

// harden turns the concrete powder block at pos into concrete if water touches it, and reports
// whether it did. Runs: owner of the region.
func (t *Table) harden(r *world.Region, pos cube.Pos, block uint32) bool {
	if !t.hardens(r, pos, block) {
		return false
	}
	r.SetBlock(pos, 0, t.state(block).hardened)
	r.UpdateNeighbours(pos)
	return true
}

// HardensFalling turns a falling concrete powder that is in water at pos into concrete there, and
// reports whether it did: like BDS it does not sink to the ground first. Runs: owner of the region.
func (t *Table) HardensFalling(r *world.Region, pos cube.Pos, block uint32) bool {
	return t.state(block).hardened != 0 && t.isWater(r, pos) && t.harden(r, pos, block)
}

// isWater reports whether the block at pos is water itself.
func (t *Table) isWater(r *world.Region, pos cube.Pos) bool {
	b, ok := r.Block(pos, 0)
	return ok && t.state(b).material == registry.MaterialWater
}
