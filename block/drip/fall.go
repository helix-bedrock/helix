package drip

import (
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// Pointed dripstone and icicles losing their hold, matching BDS 1.26.70 (icicles share
// dripstone's support and falling; a piece only joins pieces of its own block): neighborChanged looks
// at a change right above or below, and when the dripstone cannot stay (canSurvive)
// asks for a tick in 1, for a stalactite on each of its pieces from the tip up. The
// tick breaks a stalagmite that cannot stay, with its drops, and makes a
// stalactite fall (startFalling). A falling tip hurts what it lands on by the
// falling block's fall damage: its height in blocks counts once for each
// dripstone stacked on the tip when it fell, up to 6. Pieces that are not the tip hurt
// nothing.
const (
	// fallReach is how far down neighborChanged looks for a stalactite's tip, and how far
	// canSurvive follows a stalactite up.
	fallReach = 512
	// fallDelay is the tick delay neighborChanged asks for.
	fallDelay = 1
	// stackMost is the most a tip's damage counts the dripstone stacked on it.
	stackMost = 6
)

// Falls is the engine side of dripstone losing its hold. Runs: owner of the region.
type Falls interface {
	// Supports reports whether block holds a pointed dripstone on face, as BDS's
	// canProvideSupport.
	Supports(block uint32, face cube.Face) bool
	// FallStalactite turns the stalactite piece at pos into a falling block. A tip passes
	// how much each block it falls hurts what it lands on; other pieces pass 0.
	FallStalactite(r *world.Region, pos cube.Pos, block uint32, hurtPerBlock float32) bool
	// Break destroys the block at pos with its drops.
	Break(r *world.Region, pos cube.Pos, block uint32)
}

// IsSpeleothem reports whether k is a pointed dripstone, an icicle or a sulfur spike.
func IsSpeleothem(k Kind) bool {
	return k == KindHanging || k == KindTip || k == KindStanding || k == KindStandingTip || IsIcicle(k) || isSulfur(k)
}

// IsIcicle reports whether k is an icicle.
func IsIcicle(k Kind) bool { return k >= KindIcicleHanging && k <= KindIcicleStandingTip }

// isSulfur reports whether k is a sulfur spike.
func isSulfur(k Kind) bool { return k >= KindSulfurHanging && k <= KindSulfurStandingTip }

// isTip reports whether k is a tip, of any of the blocks, hanging or standing.
func isTip(k Kind, hanging bool) bool {
	if hanging {
		return k == KindTip || k == KindIcicleTip || k == KindSulfurTip
	}
	return isStandingTip(k)
}

// isStandingTip reports whether k is the tip of a stalagmite, of any of the blocks.
func isStandingTip(k Kind) bool {
	return k == KindStandingTip || k == KindIcicleStandingTip || k == KindSulfurStandingTip
}

// isHanging reports whether k is a stalactite piece, of any of the blocks.
func isHanging(k Kind) bool {
	switch k {
	case KindHanging, KindTip, KindIcicleHanging, KindIcicleTip, KindSulfurHanging, KindSulfurTip:
		return true
	}
	return false
}

// SameBlock reports whether a and b are pieces of the same block: dripstone only
// joins dripstone, icicles only icicles and sulfur spikes only sulfur spikes.
func SameBlock(a, b Kind) bool {
	return IsSpeleothem(a) && IsSpeleothem(b) && IsIcicle(a) == IsIcicle(b) && isSulfur(a) == isSulfur(b)
}

// HangingLike reports whether b is a stalactite piece of the same block as a.
func HangingLike(a, b Kind) bool { return isHanging(b) && SameBlock(a, b) }

// StandingLike reports whether b is a stalagmite piece of the same block as a.
func StandingLike(a, b Kind) bool { return IsSpeleothem(b) && !isHanging(b) && SameBlock(a, b) }

// NeighbourChanged is neighborChanged: a dripstone whose block above or below changed works
// out its thickness again when it can stay (thickness.go) and otherwise asks for its tick; a stalactite asks it for every piece, tip first, so the
// tip falls with the pieces above it still in place.
func (t *Ticker) NeighbourChanged(r *world.Region, pos, from cube.Pos, block uint32, layer uint8) {
	if layer == 0 && t.falls != nil && IsSpeleothem(t.KindOfID(block)) &&
		(from == pos.Side(cube.FaceUp) || from == pos.Side(cube.FaceDown)) {
		if t.survives(r, pos, t.KindOfID(block)) {
			t.rethicken(r, pos, block)
		} else {
			t.askFall(r, pos, block, t.KindOfID(block))
		}
	}
	if layer == 0 && int(block) < len(t.heat) && t.heat[block] == heatMagma {
		t.magmaNeighbour(r, pos, from, block)
	}
	if t.BlockTicker != nil {
		t.BlockTicker.NeighbourChanged(r, pos, from, block, layer)
	}
}

// askFall asks for the ticks of a dripstone that cannot stay.
func (t *Ticker) askFall(r *world.Region, pos cube.Pos, block uint32, k Kind) {
	if !isHanging(k) {
		r.ScheduleTick(pos, block, fallDelay, 0)
		return
	}
	tip, ok := t.fallTip(r, pos)
	if !ok {
		r.ScheduleTick(pos, block, fallDelay, 0)
		return
	}
	maxY := r.Dimension().Range()[1]
	for p := tip; p[1] <= maxY; p = p.Side(cube.FaceUp) {
		b, ok := r.Block(p, 0)
		if !ok || !SameBlock(k, t.KindOfID(b)) {
			return
		}
		r.ScheduleTick(p, b, fallDelay, 0)
	}
}

// fallTip follows a stalactite down from pos to its tip, within fallReach.
func (t *Ticker) fallTip(r *world.Region, pos cube.Pos) (cube.Pos, bool) {
	return t.lowestHanging(r, pos, fallReach)
}

// lowestHanging follows a stalactite down from pos to its lowest piece, within n blocks. BDS
// finds the piece whose thickness is tip, which is the lowest piece unless it ends in a merge
// (or holds pieces from before thickness was worked out).
func (t *Ticker) lowestHanging(r *world.Region, pos cube.Pos, n int) (cube.Pos, bool) {
	k := t.kind(r, pos)
	if !isHanging(k) {
		return pos, false
	}
	minY := r.Dimension().Range()[0]
	for range n {
		below := pos.Side(cube.FaceDown)
		if below[1] < minY || !HangingLike(k, t.kind(r, below)) {
			return pos, true
		}
		pos = below
	}
	return pos, false
}

// survives is canSurvive: a stalagmite stands on a stalagmite or on a block holding it up; a
// stalactite hangs from a chain of stalactites that ends under a block holding it down.
func (t *Ticker) survives(r *world.Region, pos cube.Pos, k Kind) bool {
	if !isHanging(k) {
		b, ok := r.Block(pos.Side(cube.FaceDown), 0)
		if !ok {
			return true
		}
		if StandingLike(k, t.KindOfID(b)) {
			return true
		}
		return t.falls.Supports(b, cube.FaceUp)
	}
	maxY := r.Dimension().Range()[1]
	for range fallReach {
		if pos[1] >= maxY || !SameBlock(k, t.kind(r, pos)) {
			return true
		}
		b, ok := r.Block(pos.Side(cube.FaceUp), 0)
		if !ok {
			return true
		}
		if !HangingLike(k, t.KindOfID(b)) && !t.falls.Supports(b, cube.FaceDown) {
			return false
		}
		pos = pos.Side(cube.FaceUp)
	}
	return true
}

// tickDripstone is the tick listener: a dripstone that cannot stay falls, as a stalactite, or
// breaks with its drops, as a stalagmite.
func (t *Ticker) tickDripstone(r *world.Region, pos cube.Pos, block uint32) {
	k := t.KindOfID(block)
	if t.falls == nil || t.survives(r, pos, k) {
		return
	}
	if !isHanging(k) {
		t.falls.Break(r, pos, block)
		return
	}
	var hurt float32
	if !HangingLike(k, t.kind(r, pos.Side(cube.FaceDown))) {
		hurt = float32(t.stackOn(r, pos, k))
	}
	t.falls.FallStalactite(r, pos, block, hurt)
}

// stackOn is startFalling's count for a tip of kind k: 1 for the tip alone, one more for
// each hanging piece of the same block right above it, up to stackMost.
func (t *Ticker) stackOn(r *world.Region, tip cube.Pos, k Kind) int {
	n := 1
	for p := tip.Side(cube.FaceUp); n < stackMost && HangingLike(k, t.kind(r, p)); p = p.Side(cube.FaceUp) {
		n++
	}
	return n
}

// KindOfID is the kind of a block state ID.
func (t *Ticker) KindOfID(b uint32) Kind {
	if int(b) >= len(t.kinds) {
		return KindOther
	}
	return t.kinds[b]
}

// Next is the ticker this one hands every call it does not take to.
func (t *Ticker) Next() world.BlockTicker { return t.BlockTicker }

// PassesNeighbour reports whether block on layer is neither a speleothem that can fall nor
// a magma block, so NeighbourChanged only hands it on.
func (t *Ticker) PassesNeighbour(block uint32, layer uint8) bool {
	if layer != 0 {
		return true
	}
	if t.falls != nil && IsSpeleothem(t.KindOfID(block)) {
		return false
	}
	return int(block) >= len(t.heat) || t.heat[block] != heatMagma
}

// PassesPlaced reports true: this ticker has no Placed of its own.
func (*Ticker) PassesPlaced(uint32, uint8) bool { return true }

// PassesQueued implements world.ChainLink: only magma, dripstone and cauldrons tick.
func (t *Ticker) PassesQueued(block uint32) bool {
	if int(block) < len(t.heat) && t.heat[block] == heatMagma {
		return false
	}
	return int(block) >= len(t.kinds) || !IsSpeleothem(t.kinds[block]) && t.kinds[block] != KindCauldron
}
