// Package driedghast is the dried ghast block's ticking, as BDS does it: a block put down
// asks for a scheduled tick 6000 ticks out, and every such tick rehydrates it one stage in
// water or dries it one stage out of water, then asks for the next. The stages and the
// ghastling are the player package's, reached through Blocks.
package driedghast

import (
	"github.com/helix-bedrock/helix/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/blockname"
)

// Name is the dried ghast block.
const Name = blockname.DriedGhast

// Delay is the fixed wait between stages, in ticks.
const Delay = 6000

// Blocks is the engine side of a dried ghast's tick. Runs: owner of the region.
type Blocks interface {
	// TickDriedGhast moves the block at pos one stage, or hatches its ghastling.
	TickDriedGhast(r *world.Region, pos cube.Pos, block uint32)
}

// Ticker adds dried ghasts to another BlockTicker.
type Ticker struct {
	world.BlockTicker
	blocks Blocks
	ghast  []bool
}

// NewTicker returns a Ticker that hands everything else to next.
func NewTicker(reg *registry.Blocks, blocks Blocks, next world.BlockTicker) *Ticker {
	n := reg.Count()
	t := &Ticker{BlockTicker: next, blocks: blocks, ghast: make([]bool, n)}
	for id := range uint32(n) { //nolint:gosec // block counts fit
		t.ghast[id] = reg.Name(id) == Name
	}
	return t
}

func (t *Ticker) isGhast(block uint32) bool { return int(block) < len(t.ghast) && t.ghast[block] }

// Placed asks for a dried ghast's first tick.
func (t *Ticker) Placed(r *world.Region, pos cube.Pos, block uint32, layer uint8) {
	if layer == 0 && t.isGhast(block) {
		r.ScheduleTick(pos, block, Delay, 0)
	}
	if t.BlockTicker != nil {
		t.BlockTicker.Placed(r, pos, block, layer)
	}
}

// QueuedTick moves a dried ghast one stage, then asks for the next tick of one still there.
func (t *Ticker) QueuedTick(r *world.Region, pos cube.Pos, block uint32) {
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
		r.ScheduleTick(pos, now, Delay, 0)
	}
}
