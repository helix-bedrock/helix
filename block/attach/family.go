package attach

import (
	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix/server/registry"
)

// Family is a group of block types vanilla flags alike, such as every door or every carpet.
// Its value is the bit those types have in [registry.Properties].TypeFlags, so the block data
// says which blocks are in it: a block with "door" in its name is a door only if it has the bit.
type Family uint64

// The families Helix asks for. A block type may be in several.
const (
	// Stairs are all stairs.
	Stairs Family = 1 << 0
	// Slab is every single slab; two in one block are not in it.
	Slab Family = data.BlockPropertyHalfSlab
	// FenceGate is every fence gate.
	FenceGate Family = 1 << 4
	// FenceOrWall is every fence and wall.
	FenceOrWall Family = 1 << 6
	// Carpet is every carpet, moss and pale moss included.
	Carpet Family = 1 << 7
	// Button is every button.
	Button Family = 1 << 8
	// Door is every door, not the trapdoors.
	Door Family = 1 << 9
	// Trapdoor is every trapdoor.
	Trapdoor Family = 1 << 13
	// SignOrBanner is every sign (standing, on a wall, hanging) and both banners.
	SignOrBanner Family = 1 << 14
	// PressurePlate is every pressure plate, the two weighted ones included.
	PressurePlate Family = 1 << 16
	// WorldBuilder is the allow, deny and border blocks and the chalkboard.
	WorldBuilder Family = 1 << 21
	// Operator is the three command blocks and the structure block.
	Operator Family = 1 << 29
	// OperatorOnly is every block a creative player who is no operator may not break: the
	// operator blocks and the world builder's.
	OperatorOnly = Operator | WorldBuilder
)

// Of reports whether the block state block is of the family, or of one of them if f joins
// several with |. Safe from any goroutine; no allocations.
func (f Family) Of(blocks *registry.Blocks, block uint32) bool {
	t := blocks.PropertyTable()
	return int(block) < len(t) && t[block].TypeFlags&uint64(f) != 0
}

// tagRail is the block tag of the four rails.
const tagRail = "rail"

// IsRail reports whether the block state block is one of the four rails.
func IsRail(blocks *registry.Blocks, block uint32) bool {
	for _, tag := range blocks.Tags(block) {
		if tag == tagRail {
			return true
		}
	}
	return false
}

// materialOf is the material number of the block state block, 0 (air's) for one that is not known.
func materialOf(blocks *registry.Blocks, block uint32) uint8 {
	if t := blocks.PropertyTable(); int(block) < len(t) {
		return t[block].Material
	}
	return 0
}

// IsWater reports whether the block state block is water, still or flowing.
func IsWater(blocks *registry.Blocks, block uint32) bool {
	return materialOf(blocks, block) == registry.MaterialWater
}

// IsLava reports whether the block state block is lava, still or flowing.
func IsLava(blocks *registry.Blocks, block uint32) bool {
	return materialOf(blocks, block) == registry.MaterialLava
}

// IsFire reports whether the block state block is fire or soul fire.
func IsFire(blocks *registry.Blocks, block uint32) bool {
	return materialOf(blocks, block) == registry.MaterialFire
}
