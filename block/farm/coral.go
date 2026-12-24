package farm

import (
	"maps"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// Coral out of water, matching BDS 1.26.70, measured:
//   - A block of coral lives while water touches one of its six sides. It looks 45 ticks after it was
//     set and 40 to 199 ticks after something beside it changed, and dies when it finds no water but
//     air on a side: one closed in by other blocks lives on.
//   - A coral plant looks 5 ticks after something beside it changed, not when it is set. It breaks
//     when nothing holds it, dead ones too, and dies with no water in it or on a side, closed in or not.
//   - A coral fan put on dry land is dead at once. One that loses its water looks on the random
//     ticking queue, 40 to 199 of its ticks later.

const (
	// coralBlockDelay is how many ticks after it was set a block of coral looks for water.
	coralBlockDelay = 45
	// coralPlantDelay is how many ticks after a change beside it a coral plant looks for its hold
	// and for water.
	coralPlantDelay = 5
	// coralDryMin and coralDrySpread are the least ticks after a change beside it a block of coral or
	// a fan looks for water, and how many values the random rest has.
	coralDryMin    = 40
	coralDrySpread = 160
)

// deadCorals is each kind of coral and the dead one it turns into.
var deadCorals = map[string]string{
	blockname.TubeCoral: blockname.DeadTubeCoral, blockname.TubeCoralBlock: blockname.DeadTubeCoralBlock,
	blockname.TubeCoralFan: blockname.DeadTubeCoralFan, blockname.TubeCoralWallFan: blockname.DeadTubeCoralWallFan,
	blockname.BrainCoral: blockname.DeadBrainCoral, blockname.BrainCoralBlock: blockname.DeadBrainCoralBlock,
	blockname.BrainCoralFan: blockname.DeadBrainCoralFan, blockname.BrainCoralWallFan: blockname.DeadBrainCoralWallFan,
	blockname.BubbleCoral: blockname.DeadBubbleCoral, blockname.BubbleCoralBlock: blockname.DeadBubbleCoralBlock,
	blockname.BubbleCoralFan: blockname.DeadBubbleCoralFan, blockname.BubbleCoralWallFan: blockname.DeadBubbleCoralWallFan,
	blockname.FireCoral: blockname.DeadFireCoral, blockname.FireCoralBlock: blockname.DeadFireCoralBlock,
	blockname.FireCoralFan: blockname.DeadFireCoralFan, blockname.FireCoralWallFan: blockname.DeadFireCoralWallFan,
	blockname.HornCoral: blockname.DeadHornCoral, blockname.HornCoralBlock: blockname.DeadHornCoralBlock,
	blockname.HornCoralFan: blockname.DeadHornCoralFan, blockname.HornCoralWallFan: blockname.DeadHornCoralWallFan,
}

// newDeadCorals is the dead state of every live coral state, and marks the blocks of coral.
func (t *Ticker) newDeadCorals() map[uint32]uint32 {
	dead := map[uint32]uint32{}
	for id := range uint32(len(t.info)) { //nolint:gosec // the registry's block count fits uint32
		name := t.blocks.Name(id)
		to, ok := deadCorals[name]
		if !ok {
			continue
		}
		states := maps.Clone(t.blocks.States(id))
		if _, has := states[statename.DeadBit]; has {
			states[statename.DeadBit] = uint8(1)
		}
		if d, ok := t.blocks.StateID(to, states); ok {
			dead[id] = d
		}
		if t.info[id].kind == kindNone {
			t.info[id].kind = kindCoralBlock
		}
	}
	return dead
}

// coralPlaced is a coral that was just set: a block of coral and a plant look for water later, the
// plant on the random ticking queue; a fan without water is dead at once.
func (t *Ticker) coralPlaced(r *world.Region, pos cube.Pos, block uint32) {
	switch {
	case t.state(block).kind == kindCoralBlock:
		if t.coralBlockDry(r, pos) {
			r.ScheduleTick(pos, block, coralBlockDelay, 0)
		}
	case t.seabedKit.live[block] && !t.water(r, pos):
		t.coralDies(r, pos, block)
	case t.deadCoral[block] != 0 && !t.water(r, pos):
		r.ScheduleRandomTick(pos, block, t.coralLater(r), 0)
	}
}

// coralLater is how many ticks after a change a coral looks for water.
func (t *Ticker) coralLater(r *world.Region) int32 {
	return coralDryMin + t.rng(r).Int32N(coralDrySpread)
}

// coralNeighbourChanged has a coral look for water some ticks after a block beside it changed. A
// fan or plant without a hold is left to the rule of all foliage. It reports whether block is a
// coral it saw to.
func (t *Ticker) coralNeighbourChanged(r *world.Region, pos cube.Pos, block uint32) bool {
	if _, live := t.deadCoral[block]; !live {
		return false
	}
	switch s := t.state(block); {
	case s.kind == kindCoralBlock:
		r.ScheduleTick(pos, block, t.coralLater(r), 0)
	case !t.plantSurvives(r, pos, s):
		return false
	case t.seabedKit.live[block]:
		r.ScheduleRandomTick(pos, block, t.coralLater(r), 0)
	default:
		r.ScheduleTick(pos, block, coralPlantDelay, 0)
	}
	return true
}

// coralTick turns a held coral that has no water into its dead kind.
func (t *Ticker) coralTick(r *world.Region, pos cube.Pos, block uint32) {
	dry := !t.water(r, pos)
	switch {
	case t.state(block).kind == kindCoralBlock:
		dry = t.coralBlockDry(r, pos)
	case !t.seabedKit.live[block]:
		dry = dry && !t.touchesWater(r, pos)
	}
	if dry {
		t.coralDies(r, pos, block)
	}
}

// coralDies puts the dead kind of block at pos.
func (t *Ticker) coralDies(r *world.Region, pos cube.Pos, block uint32) {
	if dead, ok := t.deadCoral[block]; ok {
		t.set(r, pos, dead)
	}
}

// coralBlockDry reports whether no water but air touches the block at pos.
func (t *Ticker) coralBlockDry(r *world.Region, pos cube.Pos) bool {
	if t.touchesWater(r, pos) {
		return false
	}
	for f := cube.FaceDown; f <= cube.FaceEast; f++ {
		if t.isAir(r, pos.Side(f)) {
			return true
		}
	}
	return false
}

// touchesWater reports whether water is on one of the six sides of pos, in either layer. A side in
// a chunk that is not loaded counts as water, so nothing dies at the edge of what is loaded.
func (t *Ticker) touchesWater(r *world.Region, pos cube.Pos) bool {
	for f := cube.FaceDown; f <= cube.FaceEast; f++ {
		side := pos.Side(f)
		if _, ok := r.Block(side, 0); !ok || t.water(r, side) {
			return true
		}
	}
	return false
}
