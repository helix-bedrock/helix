package circuit

import (
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/redstone"
)

// The change record (Helix's own debug system): while something asks for it, a region's
// circuits keep which parts changed in their last evaluation and in which order. Nothing is
// recorded, and nothing is paid, in a region nobody asked about in the last recordKeepTicks
// ticks.

// PartChange is one circuit part that changed in an evaluation, as the redstone library records
// it: where, in which phase, and its strength right after.
type PartChange = redstone.Change

// Phase is the part of an evaluation a PartChange happened in.
type Phase = redstone.Phase

const (
	// PhaseProducer is the phase producers and capacitors (torches, repeaters, comparators,
	// observers) change in; it runs first.
	PhaseProducer = redstone.PhaseProducer
	// PhaseOther is the phase everything else (wire, lamps, pistons, rails) changes in.
	PhaseOther = redstone.PhaseOther
	// PhaseLock is the last phase, in which repeaters lock or unlock.
	PhaseLock = redstone.PhaseLock
)

const (
	// recordLimit is how many changes of one evaluation a region keeps.
	recordLimit = 512
	// recordKeepTicks is how many simulated ticks a region keeps recording after Changes
	// was last asked.
	recordKeepTicks = 40
)

// Changes returns the circuit parts of r that changed in its last evaluation, in the order
// they did (a source set between evaluations, such as a lever, is not one; what it feeds
// is), with round, which counts r's recorded evaluations so a caller can tell a new one, and
// tick, the region tick (Region.CurrentTick) of that evaluation. Asking turns the record on
// for the next recordKeepTicks ticks, so the first answer is empty. The slice is the
// region's own and is overwritten by its next evaluation. Runs: owner of the region.
func (t *Ticker) Changes(r *world.Region) (changes []PartChange, round uint64, tick int64) {
	c := t.circuitOf(r)
	c.sys.Record(recordLimit)
	c.recordUntil = r.CurrentTick() + recordKeepTicks
	changes, _, round = c.sys.Changes()
	return changes, round, c.recordTick
}

// recordStep stops a record nobody asked for lately, and notes the tick of an evaluation
// that is about to be recorded (evaluate says one is). Runs: owner of the region.
func (c *regionCircuit) recordStep(evaluate bool) {
	if !c.sys.Recording() {
		return
	}
	now := c.r.CurrentTick()
	if now > c.recordUntil {
		c.sys.Record(0)
		return
	}
	if evaluate {
		c.recordTick = now
	}
}
