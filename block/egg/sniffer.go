package egg

// The sniffer egg block's ticking, as BDS does it: an egg put down
// asks for a tick on the random ticking queue; each such tick cracks the egg one step, the
// third hatches it, and an egg on moss waits half as long. The cracking and the baby are the
// player package's, reached through SnifferEggs.

import (
	"math/rand/v2"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/blockname"
)

// SnifferName is the sniffer egg block.
const SnifferName = blockname.SnifferEgg

const (
	// An egg waits snifferMinDelay ticks and up to snifferExtraDelay-1 more for each step.
	snifferMinDelay   = 7200
	snifferExtraDelay = 1600
)

// SnifferEggs is the engine side of an egg's tick. Runs: owner of the region.
type SnifferEggs interface {
	// TickSnifferEgg cracks the egg at pos one step, or hatches it.
	TickSnifferEgg(r *world.Region, pos cube.Pos, block uint32)
}

// SnifferTicker adds sniffer eggs to another BlockTicker.
type SnifferTicker struct {
	world.BlockTicker
	blocks    *registry.Blocks
	eggs      SnifferEggs
	egg, moss []bool
}

// NewSnifferTicker returns a SnifferTicker that hands everything else to next.
func NewSnifferTicker(blocks *registry.Blocks, eggs SnifferEggs, next world.BlockTicker) *SnifferTicker {
	n := blocks.Count()
	t := &SnifferTicker{BlockTicker: next, blocks: blocks, eggs: eggs, egg: make([]bool, n), moss: make([]bool, n)}
	for id := range uint32(n) { //nolint:gosec // block counts fit
		switch blocks.Name(id) {
		case SnifferName:
			t.egg[id] = true
		case blockname.MossBlock:
			t.moss[id] = true
		}
	}
	return t
}

// isEgg reports whether block is a sniffer egg.
func (t *SnifferTicker) isEgg(block uint32) bool { return int(block) < len(t.egg) && t.egg[block] }

// onMoss reports moss under the egg at pos.
func (t *SnifferTicker) onMoss(r *world.Region, pos cube.Pos) bool {
	b, ok := r.Block(pos.Side(cube.FaceDown), 0)
	return ok && int(b) < len(t.moss) && t.moss[b]
}

// schedule asks for the egg's next tick.
func (t *SnifferTicker) schedule(r *world.Region, pos cube.Pos, block uint32) {
	delay := float32(snifferMinDelay + rand.Int32N(snifferExtraDelay)) //nolint:gosec // game randomness
	if t.onMoss(r, pos) {
		delay *= 0.5
	}
	r.ScheduleRandomTick(pos, block, int32(delay), 0)
}

// Placed shows an egg put on moss and asks for its first tick.
func (t *SnifferTicker) Placed(r *world.Region, pos cube.Pos, block uint32, layer uint8) {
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
func (t *SnifferTicker) QueuedTick(r *world.Region, pos cube.Pos, block uint32) {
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

// Next is the ticker this one hands every call it does not take to.
func (t *SnifferTicker) Next() world.BlockTicker { return t.BlockTicker }

// PassesNeighbour reports true: this ticker has no NeighbourChanged of its own.
func (*SnifferTicker) PassesNeighbour(uint32, uint8) bool { return true }

// PassesPlaced reports whether block on layer is not a sniffer egg, so Placed only hands it on.
func (t *SnifferTicker) PassesPlaced(block uint32, layer uint8) bool {
	return layer != 0 || !t.isEgg(block)
}

// PassesQueued implements world.ChainLink: only sniffer eggs tick.
func (t *SnifferTicker) PassesQueued(block uint32) bool { return !t.isEgg(block) }
