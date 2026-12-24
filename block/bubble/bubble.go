// Package bubble is bubble columns, matching BDS: soul sand under a water source makes an
// upward column, a magma block a downward one, and the column climbs through the water
// sources above it one block at a time. A column whose base is taken away turns back into
// water from the bottom up, and one whose base changes turns round the same way.
//
// The column is a block of its own on layer 0 with its water source kept in the second
// layer, as BDS keeps it: liquids, swimming and breathing see a water source there. What it
// does to entities is the player package's (players, items, boats) and entity physics'
// (mobs); its bubbles and sounds are drawn by the client.
//
// API: advanced (block behaviour follows Minecraft versions).
package bubble

import (
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
)

// The tick delays BDS uses, in ticks.
const (
	// placedDelay is how long a new column cell waits before it tries to climb.
	placedDelay = 1
	// neighbourDelay is how long a column cell waits after a neighbour changed before it
	// checks its base again: a base change travels up the column one cell per 6 ticks.
	neighbourDelay = 6
	// baseDelay is how long soul sand waits after water arrived above it before it starts a
	// column, on the random ticking queue, and magmaDelay how long magma does, on the other.
	baseDelay  = 2
	magmaDelay = 1
)

// kind is what the column code reads of a block state.
type kind uint8

const (
	// kindNone is any block the column code does not care about.
	kindNone kind = iota
	// kindSoulSand is soul sand: it makes upward columns.
	kindSoulSand
	// kindMagma is a magma block: it makes downward columns.
	kindMagma
	// kindColumn is a bubble column, either way.
	kindColumn
)

// Ticker adds bubble columns to another BlockTicker. Its methods run on the region's tick;
// it keeps no state between calls, so one Ticker serves every dimension.
type Ticker struct {
	world.BlockTicker
	// blocks is the registry the tables below were built from.
	blocks *registry.Blocks
	// kinds is each block state's kind, by state ID.
	kinds []kind
	// down is set for the downward column state (drag_down true), by state ID.
	down []bool
	// columns are the column states: [0] upward (drag_down false), [1] downward.
	columns [2]uint32
	// ok is false when the registry lacks the column block: the Ticker then only hands on.
	ok bool
}

// NewTicker returns a Ticker that hands everything else to next.
func NewTicker(blocks *registry.Blocks, next world.BlockTicker) *Ticker {
	n := blocks.Count()
	t := &Ticker{BlockTicker: next, blocks: blocks, kinds: make([]kind, n), down: make([]bool, n)}
	for id := range uint32(n) { //nolint:gosec // block counts fit
		switch blocks.Name(id) {
		case blockname.SoulSand:
			t.kinds[id] = kindSoulSand
		case blockname.Magma:
			t.kinds[id] = kindMagma
		case blockname.BubbleColumn:
			t.kinds[id] = kindColumn
			v, _ := blocks.States(id)[statename.DragDown].(uint8)
			t.down[id] = v != 0
		}
	}
	up, okUp := blocks.StateID(blockname.BubbleColumn, map[string]any{statename.DragDown: uint8(0)})
	down, okDown := blocks.StateID(blockname.BubbleColumn, map[string]any{statename.DragDown: uint8(1)})
	t.columns = [2]uint32{up, down}
	t.ok = okUp && okDown
	return t
}

// kindOf is the kind of block, kindNone for an unknown state.
func (t *Ticker) kindOf(block uint32) kind {
	if int(block) >= len(t.kinds) {
		return kindNone
	}
	return t.kinds[block]
}

// Column reports whether block is a bubble column, and whether it pulls down.
func (t *Ticker) Column(block uint32) (down, ok bool) {
	if t.kindOf(block) != kindColumn {
		return false, false
	}
	return t.down[block], true
}

// Placed runs a column's onPlace as BDS: it asks for its tick, and a column with no water
// source in its second layer goes at once. Soul sand or magma put under a water source asks
// for its tick too (Helix's own step: BDS reaches it through the water above settling after
// its own tick, which Helix's water does without telling its neighbours).
func (t *Ticker) Placed(r *world.Region, pos cube.Pos, block uint32, layer uint8) {
	if t.ok && layer == 0 {
		switch t.kindOf(block) {
		case kindColumn:
			r.ScheduleTick(pos, block, placedDelay, 0)
			if !t.waterSource(r, pos, 1) {
				t.remove(r, pos)
			}
		case kindSoulSand, kindMagma:
			if t.waterSource(r, pos.Side(cube.FaceUp), 0) {
				t.queueBase(r, pos, block)
			}
		}
	}
	if t.BlockTicker != nil {
		t.BlockTicker.Placed(r, pos, block, layer)
	}
}

// NeighbourChanged runs the column's and its bases' neighborChanged as BDS: a column checks
// its base again 6 ticks on; soul sand or magma whose block above turned to water asks for
// its tick 2 ticks on. Everything else (magma melting ice above it) is the next ticker's.
func (t *Ticker) NeighbourChanged(r *world.Region, pos, from cube.Pos, block uint32, layer uint8) {
	if t.ok && layer == 0 {
		switch t.kindOf(block) {
		case kindColumn:
			if !r.HasScheduledTick(pos, block) {
				r.ScheduleTick(pos, block, neighbourDelay, 0)
			}
		case kindSoulSand, kindMagma:
			if from == pos.Side(cube.FaceUp) && t.waterAt(r, from) {
				t.queueBase(r, pos, block)
			}
		}
	}
	if t.BlockTicker != nil {
		t.BlockTicker.NeighbourChanged(r, pos, from, block, layer)
	}
}

// queueBase asks for the tick of soul sand or magma at pos that starts a column: soul sand on the
// random ticking queue, so never at random tick speed 0; magma on the ticking queue, and only when
// no tick of its own is waiting. As BDS 1.26.70, measured.
func (t *Ticker) queueBase(r *world.Region, pos cube.Pos, block uint32) {
	if t.kindOf(block) == kindMagma {
		if !r.HasScheduledTick(pos, block) {
			r.ScheduleTick(pos, block, magmaDelay, 0)
		}
		return
	}
	r.ScheduleRandomTick(pos, block, baseDelay, 0)
}

// QueuedTick runs the tick of a column (check its base, then climb or go) and of soul sand
// and magma (start a column above). A soul sand or magma tick that starts nothing is handed
// on, so the magma's own melting still runs.
func (t *Ticker) QueuedTick(r *world.Region, pos cube.Pos, block uint32) {
	if t.ok {
		switch t.kindOf(block) {
		case kindColumn:
			now, ok := r.Block(pos, 0)
			if !ok || t.kindOf(now) != kindColumn {
				return
			}
			if t.survives(r, pos, now) {
				t.grow(r, pos)
			} else {
				t.remove(r, pos)
			}
			return
		case kindSoulSand, kindMagma:
			if t.grow(r, pos) {
				return
			}
		}
	}
	if t.BlockTicker != nil {
		t.BlockTicker.QueuedTick(r, pos, block)
	}
}

// survives is BDS's check of a column's base: soul sand, magma or another column must be
// right below. A surviving column also turns to the way its base sends it: up over soul
// sand, down over magma, the same way as the column below.
func (t *Ticker) survives(r *world.Region, pos cube.Pos, block uint32) bool {
	below, ok := r.Block(pos.Side(cube.FaceDown), 0)
	if !ok {
		return true
	}
	var want bool
	switch t.kindOf(below) {
	case kindSoulSand:
		want = false
	case kindMagma:
		want = true
	case kindColumn:
		want = t.down[below]
	default:
		return false
	}
	if want != t.down[block] {
		t.set(r, pos, t.column(want))
	}
	return true
}

// grow is BDS's column step: the water source right above pos becomes a column going the
// way the block at pos sends it, keeping the water in its second layer. False when the block
// above is not a water source on layer 0 (air, flowing water, any other block, a block
// holding water) or is a column already.
func (t *Ticker) grow(r *world.Region, pos cube.Pos) bool {
	above := pos.Side(cube.FaceUp)
	if !t.waterSource(r, above, 0) {
		return false
	}
	b, ok := r.Block(pos, 0)
	if !ok {
		return false
	}
	return t.set(r, above, t.column(t.pullsDown(b)))
}

// pullsDown is the way a column over block goes: up over soul sand, the column's own way
// over a column, down over anything else (magma), as BDS.
func (t *Ticker) pullsDown(block uint32) bool {
	switch t.kindOf(block) {
	case kindSoulSand:
		return false
	case kindColumn:
		return t.down[block]
	}
	return true
}

// column is the column state going down or up.
func (t *Ticker) column(down bool) uint32 {
	if down {
		return t.columns[1]
	}
	return t.columns[0]
}

// remove takes the column at pos away; the water source in its second layer is left, as
// BDS leaves it (the world moves it down to layer 0).
func (t *Ticker) remove(r *world.Region, pos cube.Pos) {
	t.set(r, pos, t.blocks.Air())
}

// set puts block at pos on layer 0 and tells the neighbours, as BDS's update flags do.
func (t *Ticker) set(r *world.Region, pos cube.Pos, block uint32) bool {
	if !r.SetBlock(pos, 0, block) {
		return false
	}
	r.UpdateNeighbours(pos)
	return true
}

// waterAt reports whether the block at pos on layer 0 is of water's material.
func (t *Ticker) waterAt(r *world.Region, pos cube.Pos) bool {
	b, ok := r.Block(pos, 0)
	return ok && t.blocks.Properties(b).Material == registry.MaterialWater
}

// waterSource reports whether the block at pos on layer is a water source (water's
// material, liquid depth 0).
func (t *Ticker) waterSource(r *world.Region, pos cube.Pos, layer uint8) bool {
	b, ok := r.Block(pos, layer)
	if !ok || t.blocks.Properties(b).Material != registry.MaterialWater {
		return false
	}
	depth, _ := t.blocks.States(b)[statename.LiquidDepth].(int32)
	return depth == 0
}

// Next is the ticker this one hands every call it does not take to.
func (t *Ticker) Next() world.BlockTicker { return t.BlockTicker }

// PassesNeighbour reports whether block on layer has no part in bubble columns, so
// NeighbourChanged only hands it on.
func (t *Ticker) PassesNeighbour(block uint32, layer uint8) bool {
	return !t.ok || layer != 0 || t.kindOf(block) == kindNone
}

// PassesPlaced reports whether block on layer has no part in bubble columns, so Placed only
// hands it on.
func (t *Ticker) PassesPlaced(block uint32, layer uint8) bool {
	return !t.ok || layer != 0 || t.kindOf(block) == kindNone
}

// PassesQueued implements world.ChainLink: only columns and the blocks that raise them tick.
func (t *Ticker) PassesQueued(block uint32) bool {
	return !t.ok || t.kindOf(block) == kindNone
}
