package structure

import (
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// noCell is the cell of a step that places a whole layer.
const noCell = -1

// step is one step of an animated load: a placed y layer or one cell, placed on its tick, counted
// from the load.
type step struct {
	// tick is when it is placed, 1 the first tick of the load.
	tick int64
	// layer is the y layer placed when cell is noCell.
	layer int32
	// cell is the one cell placed, or noCell.
	cell int32
}

// animationSteps lists an animated load's steps and their ticks, as BDS times them over T
// ticks: layer k of L (1-based, lowest y first) at ceil(k*T/L); block by block, cell i of N
// (1-based, in cell order, every cell taking its slot, void and left-out ones too) at
// ceil(i*T/N), a left-out or void cell placing nothing in its slot.
func (pl *Placement) animationSteps() []step {
	total := int64(pl.load.AnimationTicks)
	var steps []step
	if pl.load.AnimationMode == protocol.AnimationModeLayers {
		layers := int64(pl.size[1])
		for k := int64(1); k <= layers; k++ {
			steps = append(steps, step{tick: ceilDiv(k*total, layers), layer: int32(k - 1), cell: noCell}) //nolint:gosec // a layer fits int32
		}
		return steps
	}
	n := int64(len(pl.cells))
	if pl.t.Blockless() {
		return nil
	}
	for i := range pl.cells {
		if !Keeps(pl.load.Integrity, pl.load.Seed, int32(i)) || pl.t.Layers[0][i] == mcdb.StructureVoid { //nolint:gosec // cells fit int32
			continue
		}
		steps = append(steps, step{tick: ceilDiv(int64(i+1)*total, n), cell: int32(i)}) //nolint:gosec // cells fit int32
	}
	return steps
}

// cellsAt is how many cells had their turn after a number of ticks of an animated load, whole
// layers in layer mode: what a restart goes on after.
func (pl *Placement) cellsAt(tick int64) int32 {
	total, n := int64(pl.load.AnimationTicks), int64(len(pl.cells))
	if pl.load.AnimationMode == protocol.AnimationModeLayers {
		layers := int64(pl.size[1])
		return int32(tick * layers / total * (n / layers)) //nolint:gosec // cells fit int32
	}
	return int32(tick * n / total) //nolint:gosec // cells fit int32
}

// ceilDiv is a/b rounded up, for a >= 0 and b > 0.
func ceilDiv(a, b int64) int64 { return (a + b - 1) / b }

// Animation is an animated load at work: what of it is placed and what comes next.
type Animation struct {
	pl    *Placement
	steps []step
	// next is the first step not placed, tick how many ticks have run.
	next int
	tick int64
}

// Animate readies an animated load, after the placed cells it already placed before a restart (0
// for a new one).
func (pl *Placement) Animate(placed int32) *Animation {
	a := &Animation{pl: pl, steps: pl.animationSteps()}
	if placed > 0 && len(pl.cells) > 0 {
		a.tick = ceilDiv(int64(placed)*int64(pl.load.AnimationTicks), int64(len(pl.cells)))
	}
	a.next += len(a.due())
	return a
}

// due are the steps whose tick has come and which are not placed yet.
func (a *Animation) due() []step {
	end := a.next
	for end < len(a.steps) && a.steps[end].tick <= a.tick {
		end++
	}
	return a.steps[a.next:end]
}

// Tick places the steps of the next tick. settle gets the cells each one set, before the next step
// is placed. Runs: owner of r, which holds every chunk of the box.
func (a *Animation) Tick(r *world.Region, site Site, settle func(placed []cube.Pos)) {
	a.tick++
	for _, st := range a.due() {
		settle(a.pl.placeStep(r, site, st))
		a.next++
	}
}

// Done reports whether every step is placed.
func (a *Animation) Done() bool { return a.next >= len(a.steps) }

// Placed is how many cells had their turn so far, what Animate goes on after.
func (a *Animation) Placed() int32 { return a.pl.cellsAt(a.tick) }

// placeStep places one step of an animated load and returns the cells it set. Runs: owner of
// r, which holds every chunk of the box.
func (pl *Placement) placeStep(r *world.Region, site Site, st step) []cube.Pos {
	if st.cell == noCell {
		return pl.placeLayer(r, site, st.layer)
	}
	if pos := pl.cellAt(st.cell); pl.load.IncludeBlocks && pl.placeCell(r, site, st.cell, pos) {
		return []cube.Pos{pos}
	}
	return nil
}
