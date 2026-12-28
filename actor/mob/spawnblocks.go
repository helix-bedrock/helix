package mob

import (
	"fmt"

	"github.com/helix-bedrock/entity/spawn"
	"github.com/helix-bedrock/helix-data/blockfamily"
	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix/server/registry"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
)

// SpawnBlocks is what the natural spawner knows about every block state, built once from
// the registry and BDS's material table. Runs: read from any goroutine once built.
type SpawnBlocks struct {
	_ struct{} `image:"-"` // the same for good: never part of a world's image (debug/playback)

	blocks []spawn.Block
	// footing are the states a village's mobs may come on.
	footing []bool
}

// NewSpawnBlocks builds the table for every state in reg.
//
// FlagSolid is BDS's own flag of the block, from helix-data: mobs come on soul sand and mud, and the
// search for a floor falls through leaves and glass to the ground below. FlagSolidBlocking stands
// for BlockSource's solid-blocking test: the material's solid flag on a state whose collision is
// one whole block, as the mob tables do, not compared with BDS block by block.
func NewSpawnBlocks(reg *registry.Blocks) (*SpawnBlocks, error) {
	// BDS's material types with their flags (helix-data's block_materials
	// table, read from BDS at runtime).
	materials, err := data.Materials()
	if err != nil {
		return nil, fmt.Errorf("mob: read block materials: %w", err)
	}
	var mats [256]data.Material
	for _, m := range materials {
		mats[m.Type] = m
	}
	n := reg.Count()
	b := &SpawnBlocks{blocks: make([]spawn.Block, n), footing: make([]bool, n)}
	for id := range n {
		props := reg.Properties(uint32(id)) //nolint:gosec // n is a state count
		top, _ := shapeTop(props.Collision)
		b.footing[id] = solidBlocking(props.MaterialFlags) && top == 1
		b.blocks[id] = spawnBlock(reg, uint32(id), &mats) //nolint:gosec // n is a state count
	}
	return b, nil
}

func spawnBlock(reg *registry.Blocks, id uint32, mats *[256]data.Material) spawn.Block {
	props := reg.Properties(id)
	name := reg.Name(id)
	states := reg.States(id)
	m := mats[props.Material]
	var f spawn.BlockFlags
	if m.BlocksMotion {
		f |= spawn.FlagBlocksMotion
	}
	if m.Translucent {
		f |= spawn.FlagTranslucent
	}
	if props.BlockSolid {
		f |= spawn.FlagSolid
	}
	if m.Solid && fullBox(props.Collision) {
		f |= spawn.FlagSolidBlocking
	}
	if blockfamily.Carpet.Has(name) {
		f |= spawn.FlagCarpet
	}
	if props.HalfSlab {
		f |= spawn.FlagSlab
		if half, _ := states[statename.VerticalHalf].(string); half == statename.ValueBottom {
			f |= spawn.FlagBottom
		}
	}
	if props.Material == materialWater || props.Material == materialLava {
		if depth, _ := states[statename.LiquidDepth].(int32); depth == 0 {
			f |= spawn.FlagSource
		}
	}
	switch name {
	case blockname.GrassBlock:
		f |= spawn.FlagGrass
	case blockname.Mycelium:
		f |= spawn.FlagMycelium
	case blockname.Magma:
		f |= spawn.FlagMagma
	case blockname.Campfire, blockname.SoulCampfire:
		f |= spawn.FlagCampfire
	case blockname.Bedrock, blockname.InvisibleBedrock, blockname.Barrier:
		f |= spawn.FlagNoSpawnBelow
	}
	return spawn.Block{Name: name, Material: spawn.Material(props.Material), Flags: f}
}

// Footing reports whether a village's golem or cat may come on a state: one that blocks motion, is no
// glass or leaves, and reaches the top of its block. On BDS they came on stone, top slabs and closed
// upside-down trapdoors, and never on bottom slabs or farmland.
func (b *SpawnBlocks) Footing(id uint32) bool { return int(id) < len(b.footing) && b.footing[id] }

// Block returns the spawner's facts for a state.
func (b *SpawnBlocks) Block(id uint32) spawn.Block {
	if int(id) >= len(b.blocks) {
		return spawn.Block{Name: blockname.Air}
	}
	return b.blocks[id]
}
