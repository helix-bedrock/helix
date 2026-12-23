package drip

import (
	"math/rand/v2"

	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
)

// Icicles, matching BDS 1.26.70: a random tick melts an icicle standing in block light
// of meltLight or more, or in the Nether. A root piece (attached_bit, the one touching
// the ceiling or floor) never melts; another hanging piece falls, hurting nothing, and
// another standing piece breaks with its drops. Biome, weather and sky light play no
// part. Magma melts an icicle on it the same way (magma.go).
//
// In the dark (block light below meltLight, outside the Nether) a random tick grows the
// icicle instead, by chance growOdds, and only from a stalactite's top piece (no icicle
// right above it): the first block above that is not a hanging piece, within growReach,
// must be packed ice; the stalactite's tip (the first icicle tip) is searched among the
// growReach hanging icicle pieces from the top, so a grown stalactite is at most five
// long; the block under the tip must be in block light below meltLight with no liquid in
// it. Air there takes a new hanging icicle tip; a standing tip (of either block) there
// merges: the tip and it become icicle merges. Every block set tells its neighbours, so
// the pieces above work out their thickness.
const (
	meltLight = 5
	growReach = 4
	growOdds  = 0.0113778
)

// IcicleMelt is what a random tick does to an icicle.
type IcicleMelt uint8

const (
	// IcicleStays leaves the icicle as it is.
	IcicleStays IcicleMelt = iota
	// IcicleFalls makes the icicle fall.
	IcicleFalls
	// IcicleBreaks breaks the icicle where it is.
	IcicleBreaks
)

// IcicleMeltOf decides an icicle's random tick from the block light at it, whether it
// is in an ultra-warm dimension (the Nether), whether it is a root piece and whether
// it hangs.
func IcicleMeltOf(blockLight uint8, ultraWarm, attached, hanging bool) IcicleMelt {
	switch {
	case blockLight < meltLight && !ultraWarm:
		return IcicleStays
	case attached:
		return IcicleStays
	case hanging:
		return IcicleFalls
	}
	return IcicleBreaks
}

// tickIcicle is the icicle's random tick.
func (t *Ticker) tickIcicle(r *world.Region, pos cube.Pos, block uint32) {
	if t.falls == nil {
		return
	}
	k := t.KindOfID(block)
	ultraWarm := r.Dimension().ID() == mcdb.Nether
	light := r.BlockLight(pos)
	if light < meltLight && !ultraWarm {
		if rand.Float32() < growOdds { //nolint:gosec // gameplay chance, not a secret
			t.GrowIcicle(r, pos, k)
		}
		return
	}
	t.meltIcicle(r, pos, block, IcicleMeltOf(light, ultraWarm, t.attached[block], isHanging(k)))
}

// GrowIcicle grows the stalactite whose top piece is at pos (kind k), when it may.
func (t *Ticker) GrowIcicle(r *world.Region, pos cube.Pos, k Kind) {
	if !isHanging(k) || IsIcicle(t.kind(r, pos.Side(cube.FaceUp))) || !t.underPackedIce(r, pos) {
		return
	}
	tip, ok := t.growTip(r, pos)
	if !ok {
		return
	}
	at := tip.Side(cube.FaceDown)
	if r.BlockLight(at) >= meltLight {
		return
	}
	if extra, ok := r.Block(at, 1); !ok || extra != t.air {
		return
	}
	switch below := t.kind(r, at); {
	case below == KindStandingTip || below == KindIcicleStandingTip:
		t.setIcicle(r, tip, true, statename.ValueMerge)
		t.setIcicle(r, at, false, statename.ValueMerge)
	case t.isAir(r, at):
		t.setIcicle(r, at, true, statename.ValueTip)
	}
}

// isAir reports whether the block at pos is air.
func (t *Ticker) isAir(r *world.Region, pos cube.Pos) bool {
	b, ok := r.Block(pos, 0)
	return ok && b == t.air
}

// underPackedIce reports whether the first block above pos that is not a hanging piece,
// within growReach, is packed ice.
func (t *Ticker) underPackedIce(r *world.Region, pos cube.Pos) bool {
	for range growReach {
		pos = pos.Side(cube.FaceUp)
		b, ok := r.Block(pos, 0)
		if !ok {
			return false
		}
		if !isHanging(t.KindOfID(b)) {
			return t.blocks.Name(b) == blockname.PackedIce
		}
	}
	return false
}

// growTip finds the tip of the icicle stalactite from pos down: the first hanging icicle
// piece whose thickness is tip, among the growReach pieces from pos.
func (t *Ticker) growTip(r *world.Region, pos cube.Pos) (cube.Pos, bool) {
	for range growReach {
		switch t.kind(r, pos) {
		case KindIcicleTip:
			return pos, true
		case KindIcicleHanging:
			pos = pos.Side(cube.FaceDown)
		default:
			return pos, false
		}
	}
	return pos, false
}

// setIcicle puts an icicle piece at pos, with attached_bit when the block holding it is not
// an icicle, and tells its neighbours.
func (t *Ticker) setIcicle(r *world.Region, pos cube.Pos, hanging bool, thickness string) {
	holder, h, attached := pos.Side(cube.FaceDown), uint8(0), uint8(1)
	if hanging {
		holder, h = pos.Side(cube.FaceUp), 1
	}
	if IsIcicle(t.kind(r, holder)) {
		attached = 0
	}
	id, ok := t.blocks.StateID(blockname.Icicle, map[string]any{statename.Hanging: h, statename.DripstoneThickness: thickness, statename.AttachedBit: attached})
	if ok && r.SetBlock(pos, 0, id) {
		r.UpdateNeighbours(pos)
	}
}

// meltIcicle does what IcicleMeltOf decided: a hanging piece falls, hurting nothing, a
// standing one breaks with its drops.
func (t *Ticker) meltIcicle(r *world.Region, pos cube.Pos, block uint32, m IcicleMelt) {
	if t.falls == nil {
		return
	}
	switch m {
	case IcicleFalls:
		t.falls.FallStalactite(r, pos, block, 0)
	case IcicleBreaks:
		t.falls.Break(r, pos, block)
	}
}
