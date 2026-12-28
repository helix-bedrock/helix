package egg

import (
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
)

// FrogSpawnName is the frogspawn block.
const FrogSpawnName = blockname.FrogSpawn

const (
	// Frogspawn waits frogSpawnMinDelay ticks and up to frogSpawnExtraDelay-1 more before it hatches.
	frogSpawnMinDelay   = 3600
	frogSpawnExtraDelay = 8400
)

// FrogSpawnBlocks is the engine side of frogspawn. Runs: owner of the region.
type FrogSpawnBlocks interface {
	// FrogSpawnLaid tells that frogspawn was put on water at pos.
	FrogSpawnLaid(r *world.Region, pos cube.Pos)
	// FrogSpawnStays reports whether the frogspawn at pos still lies on water.
	FrogSpawnStays(r *world.Region, pos cube.Pos, block uint32) bool
	// HatchFrogSpawn turns the frogspawn at pos into its tadpoles.
	HatchFrogSpawn(r *world.Region, pos cube.Pos, block uint32)
	// BreakFrogSpawn breaks the frogspawn at pos, which nothing holds.
	BreakFrogSpawn(r *world.Region, pos cube.Pos, block uint32)
}

// FrogSpawnTicker adds frogspawn to another BlockTicker, as BDS does it: however it was put down, it asks for
// one tick on the ticking queue, and that tick hatches it.
type FrogSpawnTicker struct {
	world.BlockTicker
	blocks       FrogSpawnBlocks
	spawn, water uint32
	registry     *registry.Blocks
}

// NewFrogSpawnTicker returns a FrogSpawnTicker that hands everything else to next.
func NewFrogSpawnTicker(reg *registry.Blocks, blocks FrogSpawnBlocks, next world.BlockTicker) *FrogSpawnTicker {
	t := &FrogSpawnTicker{BlockTicker: next, blocks: blocks, registry: reg, spawn: reg.Air(), water: reg.Air()}
	if b, ok := reg.Block(FrogSpawnName); ok {
		t.spawn = b
	}
	if b, ok := reg.Block(blockname.Water); ok {
		t.water = b
	}
	return t
}

// isSpawn reports whether block is frogspawn, which has one state only.
func (t *FrogSpawnTicker) isSpawn(block uint32) bool {
	return block == t.spawn && block != t.registry.Air()
}

// Placed tells of frogspawn put on still water and asks for the tick it hatches in.
func (t *FrogSpawnTicker) Placed(r *world.Region, pos cube.Pos, block uint32, layer uint8) {
	if layer == 0 && t.isSpawn(block) {
		if below, ok := r.Block(pos.Side(cube.FaceDown), 0); ok && t.registry.Name(below) == t.registry.Name(t.water) {
			t.blocks.FrogSpawnLaid(r, pos)
		}
		r.ScheduleTick(pos, block, frogSpawnMinDelay+r.Rand().Int32N(frogSpawnExtraDelay), 0)
	}
	if t.BlockTicker != nil {
		t.BlockTicker.Placed(r, pos, block, layer)
	}
}

// QueuedTick hatches frogspawn, or breaks it where it lies on no water.
func (t *FrogSpawnTicker) QueuedTick(r *world.Region, pos cube.Pos, block uint32) {
	if !t.isSpawn(block) {
		if t.BlockTicker != nil {
			t.BlockTicker.QueuedTick(r, pos, block)
		}
		return
	}
	if now, ok := r.Block(pos, 0); !ok || !t.isSpawn(now) {
		return
	}
	if !t.blocks.FrogSpawnStays(r, pos, block) {
		t.blocks.BreakFrogSpawn(r, pos, block)
		return
	}
	t.blocks.HatchFrogSpawn(r, pos, block)
}

// Next is the ticker this one hands every call it does not take to.
func (t *FrogSpawnTicker) Next() world.BlockTicker { return t.BlockTicker }

// PassesNeighbour reports true: this ticker has no NeighbourChanged of its own.
func (*FrogSpawnTicker) PassesNeighbour(uint32, uint8) bool { return true }

// PassesPlaced reports whether block on layer is not frogspawn, so Placed only hands it on.
func (t *FrogSpawnTicker) PassesPlaced(block uint32, layer uint8) bool {
	return layer != 0 || !t.isSpawn(block)
}

// PassesQueued implements world.ChainLink: only frogspawn ticks.
func (t *FrogSpawnTicker) PassesQueued(block uint32) bool { return !t.isSpawn(block) }
