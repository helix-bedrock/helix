package commandblock

import (
	"slices"

	"github.com/helix-bedrock/helix/block/circuit"
	"github.com/helix-bedrock/helix/internal/inside"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// noName is the name a command block without a custom name runs as: BDS's
// localised short name, "!" in every language file.
const noName = "!"

// Block is an impulse, repeating or chain command block's block entity, with the fields
// BDS keeps. Its mode is its block's. Set fields only on the owner of the chunk, then call
// Changed. Get one with At.
type Block struct {
	t     *Table
	chunk world.ChunkHandle
	// saved keeps the saved keys Helix does not read, written back as they were.
	saved map[string]any
	// Command is the command text, trimmed when set from the editor; "" runs nothing.
	Command string
	// CustomName is the name set in the editor, "" for none: the name the command runs as.
	CustomName string
	// LastOutput is the first line of the last run's output (a translation key or text),
	// with LastOutputParams its parameters; kept only while TrackOutput is on.
	LastOutput       string
	LastOutputParams []string
	// TrackOutput keeps the last output for the editor's Previous Output box; on by default.
	TrackOutput bool
	// SuccessCount is the last run's success count, 0 for a failure or no run: what a
	// comparator reads (at most 15) and what a conditional block in front checks.
	SuccessCount int32
	// TickDelay is the delay in ticks: before a run when power arrives (unless
	// ExecuteOnFirstTick), between a repeating block's runs, and before a chain block's run.
	TickDelay int32
	// ExecuteOnFirstTick runs on the next tick when power arrives, not after TickDelay.
	ExecuteOnFirstTick bool
	// Version is BDS's command version, 39 for anything typed now.
	Version int32
	// LastExecution is the world tick of the last run, BDS's guard against a block running
	// twice in one tick.
	LastExecution int64
	// powered is the last redstone state: true while the block has signal over 0.
	powered bool
	// auto is Always Active: it runs without redstone. BDS keeps it inverted, as needs-redstone.
	auto bool
	// conditionMet caches whether the block behind succeeded, for a conditional block; it is
	// refreshed when a run is scheduled and on chain steps, as BDS.
	conditionMet bool
	// lpMode, lpConditional and lpRedstone snapshot the mode, conditional bit and
	// needs-redstone after each run while TrackOutput is on (BDS's LP keys).
	lpMode                    int32
	lpConditional, lpRedstone bool
	// dirty marks a change not yet saved and sent: flush sends it once.
	dirty bool
	// loaded is set once the block has had BDS's after-load step, or was placed fresh.
	loaded bool
}

// New is a fresh command block as BDS constructs one: tracking output, needing
// redstone.
func (t *Table) New() *Block {
	return &Block{t: t, TrackOutput: true, Version: version, loaded: true}
}

// BindBlockEntity keeps the chunk the block is in.
func (cb *Block) BindBlockEntity(h world.ChunkHandle) { cb.chunk = h }

// BlockEntityPlaced marks a placed block as past BDS's after-load step: a new block needs
// redstone, so nothing is scheduled.
func (cb *Block) BlockEntityPlaced(*world.Region, cube.Pos) { cb.loaded = true }

// KeepBlockEntity keeps the block entity when the block becomes another command block mode,
// as the editor's mode change does.
func (cb *Block) KeepBlockEntity(block uint32) bool {
	_, ok := cb.t.Mode(block)
	return ok
}

// TickBlockEntity runs BDS's after-load step once for a block read from the world: an Always
// Active block not powered schedules its run, so it runs again after its chunk loads, as BDS.
// Runs: owner of the region.
func (cb *Block) TickBlockEntity(r *world.Region, pos cube.Pos) {
	if cb.loaded {
		return
	}
	cb.loaded = true
	if block, ok := r.Block(pos, 0); ok && cb.auto {
		cb.t.activate(r, pos, block, cb)
	}
}

// ComparatorSignal is the last run's success count, as BDS's command block gives a comparator,
// held to a redstone strength.
func (cb *Block) ComparatorSignal(*world.Region, cube.Pos) int32 {
	return min(max(cb.SuccessCount, 0), circuit.FullPower)
}

// Changed saves the chunk and sends the block entity to the players who see it. Runs: owner.
func (cb *Block) Changed(r *world.Region, pos cube.Pos) {
	cb.dirty = false
	cb.chunk.Changed()
	r.SendBlockEntity(pos)
}

// flush is Changed when something changed since the last one.
func (cb *Block) flush(r *world.Region, pos cube.Pos) {
	if cb.dirty {
		cb.Changed(r, pos)
	}
}

// setSuccess sets the success count, marking the block changed when it differs.
func (cb *Block) setSuccess(n int32) {
	if cb.SuccessCount != n {
		cb.SuccessCount, cb.dirty = n, true
	}
}

// clearOutput drops the last output and its parameters.
func (cb *Block) clearOutput() {
	if cb.LastOutput != "" || len(cb.LastOutputParams) != 0 {
		cb.LastOutput, cb.LastOutputParams, cb.dirty = "", nil, true
	}
}

// setOutput keeps a run's first output line when TrackOutput is on, and clears it when off,
// as BDS; the LP snapshot follows each tracked run.
func (cb *Block) setOutput(text string, params []string, mode Mode, conditional bool) {
	if !cb.TrackOutput {
		cb.clearOutput()
		return
	}
	if cb.LastOutput != text || !slices.Equal(cb.LastOutputParams, params) {
		cb.LastOutput, cb.LastOutputParams, cb.dirty = text, params, true
	}
	cb.lpMode, cb.lpConditional, cb.lpRedstone = mode, conditional, !cb.auto
}

// delay is the wait before a run that power or Always Active starts: none with
// ExecuteOnFirstTick, else TickDelay.
func (cb *Block) delay() int32 {
	if cb.ExecuteOnFirstTick {
		return 0
	}
	return cb.TickDelay
}

// runName is the name the command runs as: the custom name ending in a colour reset, else "!".
func (cb *Block) runName() string {
	if cb.CustomName != "" {
		return cb.CustomName + "§r"
	}
	return noName
}

// Private is the private state of a command block, for tests in test/. Runs: its region.
type Private struct {
	// Auto lets it run without power, Powered is whether it has signal, and ConditionMet is what a
	// conditional one last found of the block behind it.
	Auto, Powered, ConditionMet *bool
}

// Inside returns the private state of cb, or nil for a key that opens nothing.
func Inside(k inside.Key, cb *Block) *Private {
	if !k.Valid() {
		return nil
	}
	return &Private{Auto: &cb.auto, Powered: &cb.powered, ConditionMet: &cb.conditionMet}
}
