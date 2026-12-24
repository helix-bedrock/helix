package egg

// The dried ghast block's ticking, as BDS does it: a block put down
// asks for a tick 6000 ticks out on the random ticking queue, whose clock goes
// with the random tick speed, and every such tick rehydrates it one stage in
// water or dries it one stage out of water, then asks for the next. The stages and the
// ghastling are the player package's, reached through DriedGhastBlocks.

import (
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/blockname"
)

// DriedGhastName is the dried ghast block.
const DriedGhastName = blockname.DriedGhast

// DriedGhastDelay is the fixed wait between stages, in ticks at random tick speed 1.
const DriedGhastDelay = 6000

// DriedGhastBlocks is the engine side of a dried ghast's tick. Runs: owner of the region.
type DriedGhastBlocks interface {
	// TickDriedGhast moves the block at pos one stage, or hatches its ghastling.
	TickDriedGhast(r *world.Region, pos cube.Pos, block uint32)
}

// DriedGhastTicker adds dried ghasts to another BlockTicker.
type DriedGhastTicker struct {
	world.BlockTicker
	blocks DriedGhastBlocks
	ghast  []bool
}

// NewDriedGhastTicker returns a DriedGhastTicker that hands everything else to next.
func NewDriedGhastTicker(reg *registry.Blocks, blocks DriedGhastBlocks, next world.BlockTicker) *DriedGhastTicker {
	n := reg.Count()
	t := &DriedGhastTicker{BlockTicker: next, blocks: blocks, ghast: make([]bool, n)}
	for id := range uint32(n) { //nolint:gosec // block counts fit
		t.ghast[id] = reg.Name(id) == DriedGhastName
	}
	return t
}

// isGhast reports whether block is a dried ghast.
func (t *DriedGhastTicker) isGhast(block uint32) bool {
	return int(block) < len(t.ghast) && t.ghast[block]
}

// Placed asks for a dried ghast's first tick.
func (t *DriedGhastTicker) Placed(r *world.Region, pos cube.Pos, block uint32, layer uint8) {
	if layer == 0 && t.isGhast(block) {
		r.ScheduleRandomTick(pos, block, DriedGhastDelay, 0)
	}
	if t.BlockTicker != nil {
		t.BlockTicker.Placed(r, pos, block, layer)
	}
}

// QueuedTick moves a dried ghast one stage, then asks for the next tick of one still there.
func (t *DriedGhastTicker) QueuedTick(r *world.Region, pos cube.Pos, block uint32) {
	if !t.isGhast(block) {
		if t.BlockTicker != nil {
			t.BlockTicker.QueuedTick(r, pos, block)
		}
		return
	}
	now, ok := r.Block(pos, 0)
	if !ok || !t.isGhast(now) {
		return
	}
	if t.blocks != nil {
		t.blocks.TickDriedGhast(r, pos, now)
	}
	if now, ok = r.Block(pos, 0); ok && t.isGhast(now) {
		r.ScheduleRandomTick(pos, now, DriedGhastDelay, 0)
	}
}

// Next is the ticker this one hands every call it does not take to.
func (t *DriedGhastTicker) Next() world.BlockTicker { return t.BlockTicker }

// PassesNeighbour reports true: this ticker has no NeighbourChanged of its own.
func (*DriedGhastTicker) PassesNeighbour(uint32, uint8) bool { return true }

// PassesPlaced reports whether block on layer is not a dried ghast, so Placed only hands it on.
func (t *DriedGhastTicker) PassesPlaced(block uint32, layer uint8) bool {
	return layer != 0 || !t.isGhast(block)
}

// PassesQueued implements world.ChainLink: only dried ghasts tick.
func (t *DriedGhastTicker) PassesQueued(block uint32) bool { return !t.isGhast(block) }
