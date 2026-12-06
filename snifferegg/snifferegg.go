// Package snifferegg is the sniffer egg block's ticking, as BDS does it: an egg put down
// asks for a tick on the random ticking queue; each such tick cracks the egg one step, the
// third hatches it, and an egg on moss waits half as long. The cracking and the baby are the
// player package's, reached through Eggs.
package snifferegg

import (
	"math/rand/v2"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// Name is the sniffer egg block.
const Name = "minecraft:sniffer_egg"

const (
	// An egg waits minDelay ticks and up to extraDelay-1 more for each step.
	minDelay   = 7200
	extraDelay = 1600
	// mossBlock under the egg halves the wait.
	mossBlock = "minecraft:moss_block"
)

// Eggs is the engine side of an egg's tick. Runs: owner of the region.
type Eggs interface {
	// TickSnifferEgg cracks the egg at pos one step, or hatches it.
	TickSnifferEgg(r *world.Region, pos cube.Pos, block uint32)
}

// Ticker adds sniffer eggs to another BlockTicker.
type Ticker struct {
	world.BlockTicker
	blocks    *registry.Blocks
	eggs      Eggs
	egg, moss []bool
}

// NewTicker returns a Ticker that hands everything else to next.
func NewTicker(blocks *registry.Blocks, eggs Eggs, next world.BlockTicker) *Ticker {
	n := blocks.Count()
	t := &Ticker{BlockTicker: next, blocks: blocks, eggs: eggs, egg: make([]bool, n), moss: make([]bool, n)}
	for id := range uint32(n) { //nolint:gosec // block counts fit
		switch blocks.Name(id) {
		case Name:
			t.egg[id] = true
		case mossBlock:
			t.moss[id] = true
		}
	}
	return t
}

func (t *Ticker) isEgg(block uint32) bool { return int(block) < len(t.egg) && t.egg[block] }

// onMoss reports moss under the egg at pos.
func (t *Ticker) onMoss(r *world.Region, pos cube.Pos) bool {
	b, ok := r.Block(pos.Side(cube.FaceDown), 0)
	return ok && int(b) < len(t.moss) && t.moss[b]
}

// schedule asks for the egg's next tick.
func (t *Ticker) schedule(r *world.Region, pos cube.Pos, block uint32) {
	delay := float32(minDelay + rand.Int32N(extraDelay)) //nolint:gosec // game randomness
	if t.onMoss(r, pos) {
		delay *= 0.5
	}
	r.ScheduleRandomTick(pos, block, int32(delay), 0)
}

// Placed shows an egg put on moss and asks for its first tick.
func (t *Ticker) Placed(r *world.Region, pos cube.Pos, block uint32, layer uint8) {
	if layer == 0 && t.isEgg(block) {
		if t.onMoss(r, pos) {
			r.Broadcast(pos, &packet.LevelEvent{
				EventType: packet.LevelEventParticleTurtleEgg,
				EventData: int32(t.blocks.Hash(block)), //nolint:gosec // hashes are sent as int32
				Position:  mgl32.Vec3{float32(pos[0]), float32(pos[1]), float32(pos[2])},
			}, nil)
		}
		t.schedule(r, pos, block)
	}
	if t.BlockTicker != nil {
		t.BlockTicker.Placed(r, pos, block, layer)
	}
}

// QueuedTick cracks or hatches an egg, then asks for the next tick of one still there.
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
	if t.eggs != nil {
		t.eggs.TickSnifferEgg(r, pos, now)
	}
	if now, ok = r.Block(pos, 0); ok && t.isEgg(now) {
		t.schedule(r, pos, now)
	}
}
