// Package commandblock is what command blocks are and when they run: the three modes, the block entity
// with its saved form (Block), what the editor changes (Edit), what power does, the scheduled tick, the
// chain walk and the conditional check (Table). Who may open the editor and how a command is carried out
// (Runner) is in the player package.
//
// API: advanced (the rules follow Minecraft versions).
package commandblock

import (
	"maps"
	"slices"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/internal/nbtnum"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// Mode is what makes a command block run, in BDS's numbering, which the editor's packet uses too.
type Mode = int32

const (
	// Impulse runs once on each rising redstone edge, or once when made Always Active.
	Impulse Mode = iota
	// Repeating runs every TickDelay ticks while powered or Always Active.
	Repeating
	// Chain runs when the command block pointing into it runs.
	Chain
)

// names are the block names by mode.
var names = [...]string{Impulse: blockname.CommandBlock, Repeating: blockname.RepeatingCommandBlock, Chain: blockname.ChainCommandBlock}

// Table is the rules of command blocks on the server's blocks. It does not change after NewTable, so any
// region may use it.
type Table struct {
	_ struct{} `image:"-"` // the same for good: never part of a world's image (debug/playback)

	blocks *registry.Blocks
}

// NewTable is the rules for blocks.
func NewTable(blocks *registry.Blocks) *Table { return &Table{blocks: blocks} }

// At returns the command block entity at pos. Runs: owner of the chunk.
func At(r *world.Region, pos cube.Pos) (*Block, bool) {
	be, ok := r.BlockEntity(pos)
	if !ok {
		return nil, false
	}
	cb, ok := be.(*Block)
	return cb, ok
}

// Mode is the mode of a command block state; false for any other block.
func (t *Table) Mode(block uint32) (Mode, bool) {
	i := slices.Index(names[:], t.blocks.Name(block))
	return Mode(max(i, 0)), i >= 0 //nolint:gosec // an index of names
}

// Facing is where a command block state points: its facing_direction, down for a bad value.
func (t *Table) Facing(block uint32) cube.Face {
	v, _ := t.blocks.States(block)[statename.FacingDirection].(int32)
	if v < 0 || v > int32(cube.FaceEast) {
		return cube.FaceDown
	}
	return cube.Face(v)
}

// Conditional reports a command block state's conditional_bit: it runs only after the block behind it
// succeeded.
func (t *Table) Conditional(block uint32) bool {
	v, _ := t.blocks.States(block)[statename.ConditionalBit].(uint8)
	return v != 0
}

// State is the state of the mode's command block with block's facing and the conditional bit given;
// false for a mode there is not.
func (t *Table) State(block uint32, mode Mode, conditional bool) (uint32, bool) {
	if mode < 0 || int(mode) >= len(names) {
		return 0, false
	}
	states := maps.Clone(t.blocks.States(block))
	states[statename.ConditionalBit] = nbtnum.Bool(conditional)
	return t.blocks.StateID(names[mode], states)
}

// met is BDS's condition check: met unless the block is conditional and the block behind it (against its
// facing) is no command block with a success count over 0. It keeps the answer in cb.
func (t *Table) met(r *world.Region, pos cube.Pos, block uint32, cb *Block) bool {
	met := true
	if t.Conditional(block) {
		behind, ok := At(r, pos.Side(t.Facing(block).Opposite()))
		met = ok && behind.SuccessCount > 0
	}
	if met != cb.conditionMet {
		cb.conditionMet, cb.dirty = met, true
	}
	return met
}
