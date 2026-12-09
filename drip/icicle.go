package drip

import (
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// Icicles, matching BDS 1.26.70: a random tick melts an icicle standing in block light
// of meltLight or more, or in the Nether. A root piece (attached_bit, the one touching
// the ceiling or floor) never melts; another hanging piece falls, hurting nothing, and
// another standing piece breaks with its drops. Biome, weather and sky light play no
// part. In the dark an icicle grows instead; that growth is not built yet (see the
// research note icicle-1.26.70). Magma melts an icicle on it the same way (magma.go).
const meltLight = 5

// icicleMelt is what a random tick does to an icicle.
type icicleMelt uint8

const (
	icicleStays icicleMelt = iota
	icicleFalls
	icicleBreaks
)

// icicleMeltOf decides an icicle's random tick from the block light at it, whether it
// is in an ultra-warm dimension (the Nether), whether it is a root piece and whether
// it hangs.
func icicleMeltOf(blockLight uint8, ultraWarm, attached, hanging bool) icicleMelt {
	switch {
	case blockLight < meltLight && !ultraWarm:
		return icicleStays
	case attached:
		return icicleStays
	case hanging:
		return icicleFalls
	}
	return icicleBreaks
}

// tickIcicle is the icicle's random tick.
func (t *Ticker) tickIcicle(r *world.Region, pos cube.Pos, block uint32) {
	if t.falls == nil {
		return
	}
	k := t.kindOfID(block)
	ultraWarm := r.Dimension().ID() == mcdb.Nether
	t.meltIcicle(r, pos, block, icicleMeltOf(r.BlockLight(pos), ultraWarm, t.attached[block], isHanging(k)))
}

// meltIcicle does what icicleMeltOf decided: a hanging piece falls, hurting nothing, a
// standing one breaks with its drops.
func (t *Ticker) meltIcicle(r *world.Region, pos cube.Pos, block uint32, m icicleMelt) {
	if t.falls == nil {
		return
	}
	switch m {
	case icicleFalls:
		t.falls.FallStalactite(r, pos, block, 0)
	case icicleBreaks:
		t.falls.Break(r, pos, block)
	}
}
