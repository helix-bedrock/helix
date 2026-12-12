// Package turtleegg is the turtle egg block's ticking, as BDS 1.26.60 does it: an egg put
// down asks for a tick on the random ticking queue; every such tick gives the egg its chance
// to crack or hatch and asks for the next. The cracking itself (the world clock, the babies)
// is the player package's, reached through Eggs.
package turtleegg

import (
	"math/rand/v2"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/blockname"
)

// Name is the turtle egg block.
const Name = blockname.TurtleEgg

const (
	// firstDelay is the wait of an egg just put down; later ticks wait nextDelay and up to
	// nextDelay-1 more.
	firstDelay = 1000
	nextDelay  = 750
)

// Eggs is the engine side of an egg's tick. Runs: owner of the region.
type Eggs interface {
	// TickEgg gives the egg at pos, on sand, its chance to crack or hatch.
	TickEgg(r *world.Region, pos cube.Pos, block uint32)
}

// Ticker adds turtle eggs to another BlockTicker.
type Ticker struct {
	world.BlockTicker
	blocks    *registry.Blocks
	eggs      Eggs
	egg, sand []bool
}

// NewTicker returns a Ticker that hands everything else to next.
func NewTicker(blocks *registry.Blocks, eggs Eggs, next world.BlockTicker) *Ticker {
	n := blocks.Count()
	t := &Ticker{BlockTicker: next, blocks: blocks, eggs: eggs, egg: make([]bool, n), sand: make([]bool, n)}
	for id := range uint32(n) { //nolint:gosec // block counts fit
		switch blocks.Name(id) {
		case Name:
			t.egg[id] = true
		case blockname.Sand, blockname.RedSand, blockname.SuspiciousSand:
			t.sand[id] = true
		}
	}
	return t
}

func (t *Ticker) isEgg(block uint32) bool { return int(block) < len(t.egg) && t.egg[block] }

// onSand reports sand under the egg at pos.
func (t *Ticker) onSand(r *world.Region, pos cube.Pos) bool {
	b, ok := r.Block(pos.Side(cube.FaceDown), 0)
	return ok && int(b) < len(t.sand) && t.sand[b]
}

// Placed shows an egg put on sand and asks for its first tick.
func (t *Ticker) Placed(r *world.Region, pos cube.Pos, block uint32, layer uint8) {
	if layer == 0 && t.isEgg(block) {
		if t.onSand(r, pos) {
			r.Broadcast(pos, &packet.LevelEvent{
				EventType: packet.LevelEventParticleTurtleEgg,
				EventData: int32(t.blocks.Hash(block)), //nolint:gosec // hashes are sent as int32
				Position:  mgl32.Vec3{float32(pos[0]), float32(pos[1]), float32(pos[2])},
			}, nil)
		}
		r.ScheduleRandomTick(pos, block, firstDelay, 0)
	}
	if t.BlockTicker != nil {
		t.BlockTicker.Placed(r, pos, block, layer)
	}
}

// QueuedTick gives an egg on sand its chance, then asks for the next tick.
func (t *Ticker) QueuedTick(r *world.Region, pos cube.Pos, block uint32) {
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
		r.ScheduleRandomTick(pos, now, nextDelay+rand.Int32N(nextDelay), 0) //nolint:gosec // game randomness
	}
}
