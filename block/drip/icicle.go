package drip

import (
	"math/rand/v2"

	"github.com/helix-bedrock/helix/block/attach"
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
// right above it): the first block above that is not a hanging piece, within four blocks,
// must be packed ice; the stalactite's tip (the first icicle tip) is searched among the
// four hanging icicle pieces from the top, so a grown stalactite is at most five
// long; the block under the tip must be in block light below meltLight with no liquid in
// it. Air there takes a new hanging icicle tip; a standing tip (of either block) there
// merges: the tip and it become icicle merges. Every block set tells its neighbours, so
// the pieces above work out their thickness.
const (
	meltLight = 5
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
			t.Grow(r, pos, k)
		}
		return
	}
	t.meltIcicle(r, pos, block, IcicleMeltOf(light, ultraWarm, t.attached[block], isHanging(k)))
}

// growth is how the stalactites of a block grow longer by themselves.
type growth struct {
	// block is what they are made of, root what they must hang from.
	block, root string
	// reach is how many pieces from the top the tip may be: the longest it grows to is one more.
	reach int
	// dark is set where the block under the tip must be in block light below meltLight.
	dark bool
	// fed is set where a water source must stand on the root, and no water around the tip.
	fed bool
}

// growths are pointed dripstone's, the icicle's and the sulfur spike's. A sulfur spike hangs from sulfur and grows to three pieces,
// in any light and with nothing above the sulfur, as measured on BDS 1.26.70.
var (
	icicleGrowth    = growth{block: blockname.Icicle, root: blockname.PackedIce, reach: 4, dark: true}
	dripstoneGrowth = growth{block: blockname.PointedDripstone, root: blockname.DripstoneBlock, reach: 7, fed: true}
	sulfurGrowth    = growth{block: blockname.SulfurSpike, root: blockname.Sulfur, reach: 2}
)

// Grow grows the stalactite whose top piece is at pos (kind k) by a piece, when it may.
func (t *Ticker) Grow(r *world.Region, pos cube.Pos, k Kind) {
	if tip, g, ok := t.growing(r, pos, k); ok {
		t.extend(r, tip, g, true)
	}
}

// GrowStalagmite grows the stalagmite below the pointed dripstone stalactite whose top piece is at pos (kind k)
// by a piece, or starts one, when the stalactite itself could grow, matching BDS: the first place from its tip
// down, within reach, that has a standing tip with room over it or a block holding one up. Water ends the search.
func (t *Ticker) GrowStalagmite(r *world.Region, pos cube.Pos, k Kind) {
	tip, g, ok := t.growing(r, pos, k)
	if !ok {
		return
	}
	for at, n := tip, 0; n < reach && !t.watery(r, at); at, n = at.Side(cube.FaceDown), n+1 {
		if isStandingTip(t.kind(r, at)) && t.hasRoom(r, at, false) {
			t.extend(r, at, g, false)
			return
		}
		floor := at.Side(cube.FaceDown)
		b, ok := r.Block(floor, 0)
		if !ok {
			return
		}
		if (StandingLike(k, t.KindOfID(b)) || t.falls.Supports(b, cube.FaceUp)) && !t.watery(r, floor) {
			t.extend(r, floor, g, false)
			return
		}
	}
}

// growing finds the tip of the stalactite whose top piece is at pos (kind k) and how it grows; false while it
// cannot.
func (t *Ticker) growing(r *world.Region, pos cube.Pos, k Kind) (tip cube.Pos, g growth, ok bool) {
	switch {
	case IsIcicle(k):
		g = icicleGrowth
	case isSulfur(k):
		g = sulfurGrowth
	default:
		g = dripstoneGrowth
	}
	if !isHanging(k) || SameBlock(k, t.kind(r, pos.Side(cube.FaceUp))) || !t.under(r, pos, g) {
		return tip, g, false
	}
	if tip, ok = t.growTip(r, pos, k, g); !ok || g.fed && t.watery(r, tip) || !t.hasRoom(r, tip, true) {
		return tip, g, false
	}
	return tip, g, !g.dark || r.BlockLight(tip.Side(cube.FaceDown)) < meltLight
}

// hasRoom reports whether the block the tip at pos (hanging or standing) points at has no liquid in it and is air
// or a tip pointing back.
func (t *Ticker) hasRoom(r *world.Region, pos cube.Pos, hanging bool) bool {
	at, _ := aheadOf(pos, hanging)
	if extra, ok := r.Block(at, 1); !ok || extra != t.air {
		return false
	}
	return t.isAir(r, at) || isTip(t.kind(r, at), !hanging)
}

// extend puts a new tip of g's block, hanging or standing, before the block at pos, or merges the tip there with
// the tip pointing back at it. Anything else in the way stays as it is.
func (t *Ticker) extend(r *world.Region, pos cube.Pos, g growth, hanging bool) {
	at, _ := aheadOf(pos, hanging)
	switch {
	case isTip(t.kind(r, at), !hanging):
		t.setPiece(r, pos, g, hanging, statename.ValueMerge)
		t.setPiece(r, at, g, !hanging, statename.ValueMerge)
	case t.isAir(r, at):
		t.setPiece(r, at, g, hanging, statename.ValueTip)
	}
}

// watery reports whether the block at pos is water or has water in it.
func (t *Ticker) watery(r *world.Region, pos cube.Pos) bool {
	for layer := range uint8(2) {
		if b, ok := r.Block(pos, layer); ok && attach.IsWater(t.blocks, b) {
			return true
		}
	}
	return false
}

// isAir reports whether the block at pos is air.
func (t *Ticker) isAir(r *world.Region, pos cube.Pos) bool {
	b, ok := r.Block(pos, 0)
	return ok && b == t.air
}

// under reports whether the first block above pos that is not a hanging piece, within g's
// reach, is what g hangs from.
func (t *Ticker) under(r *world.Region, pos cube.Pos, g growth) bool {
	for range g.reach {
		pos = pos.Side(cube.FaceUp)
		b, ok := r.Block(pos, 0)
		if !ok {
			return false
		}
		if !isHanging(t.KindOfID(b)) {
			return t.blocks.Name(b) == g.root && (!g.fed || t.sourceAt(r, pos.Side(cube.FaceUp)))
		}
	}
	return false
}

// sourceAt reports whether the block at pos is a water source or has one in it.
func (t *Ticker) sourceAt(r *world.Region, pos cube.Pos) bool {
	extra, ok := r.Block(pos, 1)
	return t.kind(r, pos) == KindWater || ok && t.KindOfID(extra) == KindWater
}

// growTip finds the tip of the stalactite of kind k from pos down: the first hanging piece of its block
// whose thickness is tip, among the pieces within g's reach from pos.
func (t *Ticker) growTip(r *world.Region, pos cube.Pos, k Kind, g growth) (cube.Pos, bool) {
	for range g.reach {
		at := t.kind(r, pos)
		if !HangingLike(k, at) {
			return pos, false
		}
		if isTip(at, true) {
			return pos, true
		}
		pos = pos.Side(cube.FaceDown)
	}
	return pos, false
}

// setPiece puts a piece of g's block at pos and tells its neighbours. An icicle has attached_bit set
// when the block holding it is not an icicle.
func (t *Ticker) setPiece(r *world.Region, pos cube.Pos, g growth, hanging bool, thickness string) {
	holder, h := pos.Side(cube.FaceDown), uint8(0)
	if hanging {
		holder, h = pos.Side(cube.FaceUp), 1
	}
	states := map[string]any{statename.Hanging: h, statename.DripstoneThickness: thickness}
	if g.block == blockname.Icicle {
		states[statename.AttachedBit] = uint8(1)
		if IsIcicle(t.kind(r, holder)) {
			states[statename.AttachedBit] = uint8(0)
		}
	}
	id, ok := t.blocks.StateID(g.block, states)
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
