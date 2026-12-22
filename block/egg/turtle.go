package egg

// The turtle egg block's ticking, as BDS 1.26.60 does it: an egg put
// down asks for a tick on the random ticking queue; every such tick gives the egg its chance
// to crack or hatch and asks for the next. The cracking itself (the world clock, the babies)
// is the player package's, reached through TurtleEggs.

import (
	"math/rand/v2"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/blockname"
)

// TurtleName is the turtle egg block.
const TurtleName = blockname.TurtleEgg

const (
	// turtleFirstDelay is the wait of an egg just put down; later ticks wait turtleNextDelay and up to
	// turtleNextDelay-1 more.
	turtleFirstDelay = 1000
	turtleNextDelay  = 750
)

// TurtleEggs is the engine side of an egg's tick. Runs: owner of the region.
type TurtleEggs interface {
	// TickEgg gives the egg at pos, on sand, its chance to crack or hatch.
	TickEgg(r *world.Region, pos cube.Pos, block uint32)
}

// TurtleTicker adds turtle eggs to another BlockTicker.
type TurtleTicker struct {
	world.BlockTicker
	blocks    *registry.Blocks
	eggs      TurtleEggs
	egg, sand []bool
}

// NewTurtleTicker returns a TurtleTicker that hands everything else to next.
func NewTurtleTicker(blocks *registry.Blocks, eggs TurtleEggs, next world.BlockTicker) *TurtleTicker {
	n := blocks.Count()
	t := &TurtleTicker{BlockTicker: next, blocks: blocks, eggs: eggs, egg: make([]bool, n), sand: make([]bool, n)}
	for id := range uint32(n) { //nolint:gosec // block counts fit
		switch blocks.Name(id) {
		case TurtleName:
			t.egg[id] = true
		case blockname.Sand, blockname.RedSand, blockname.SuspiciousSand:
			t.sand[id] = true
		}
	}
	return t
}

// isEgg reports whether block is a turtle egg.
func (t *TurtleTicker) isEgg(block uint32) bool { return int(block) < len(t.egg) && t.egg[block] }

// onSand reports sand under the egg at pos.
func (t *TurtleTicker) onSand(r *world.Region, pos cube.Pos) bool {
	b, ok := r.Block(pos.Side(cube.FaceDown), 0)
	return ok && int(b) < len(t.sand) && t.sand[b]
}

// Placed shows an egg put on sand and asks for its first tick.
func (t *TurtleTicker) Placed(r *world.Region, pos cube.Pos, block uint32, layer uint8) {
	if layer == 0 && t.isEgg(block) {
		if t.onSand(r, pos) {
			r.Broadcast(pos, &packet.LevelEvent{
				EventType: packet.LevelEventParticleTurtleEgg,
				EventData: int32(t.blocks.Hash(block)), //nolint:gosec // hashes are sent as int32
				Position:  mgl32.Vec3{float32(pos[0]), float32(pos[1]), float32(pos[2])},
			}, nil)
		}
		r.ScheduleRandomTick(pos, block, turtleFirstDelay, 0)
	}
	if t.BlockTicker != nil {
		t.BlockTicker.Placed(r, pos, block, layer)
	}
}

// QueuedTick gives an egg on sand its chance, then asks for the next tick.
func (t *TurtleTicker) QueuedTick(r *world.Region, pos cube.Pos, block uint32) {
	if !t.isEgg(block) {
		if t.BlockTicker != nil {
			t.BlockTicker.QueuedTick(r, pos, block)
		}
		return
	}
	now, ok := r.Block(pos, 0)
	if !ok || !t.isEgg(now) {
		return
	}
	if t.eggs != nil && t.onSand(r, pos) {
		t.eggs.TickEgg(r, pos, now)
	}
	if now, ok = r.Block(pos, 0); ok && t.isEgg(now) {
		r.ScheduleRandomTick(pos, now, turtleNextDelay+rand.Int32N(turtleNextDelay), 0) //nolint:gosec // game randomness
	}
}

// Next is the ticker this one hands every call it does not take to.
func (t *TurtleTicker) Next() world.BlockTicker { return t.BlockTicker }

// PassesNeighbour reports true: this ticker has no NeighbourChanged of its own.
func (*TurtleTicker) PassesNeighbour(uint32, uint8) bool { return true }

// PassesPlaced reports whether block on layer is not a turtle egg, so Placed only hands it on.
func (t *TurtleTicker) PassesPlaced(block uint32, layer uint8) bool {
	return layer != 0 || !t.isEgg(block)
}

// PassesQueued implements world.ChainLink: only turtle eggs tick.
func (t *TurtleTicker) PassesQueued(block uint32) bool { return !t.isEgg(block) }
