package fire

import (
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// ChangeKind says what a change fire makes on its own is.
type ChangeKind uint8

const (
	// Burn is a block burning in the fire beside it: burnt away (often to fire), or TNT lit.
	Burn ChangeKind = iota
	// Spread is fire spreading into an empty block near it, or lighting a campfire beside it.
	Spread
	// Lava is lava setting fire to an empty block near it.
	Lava
	// Fade is fire going out: rained on, with nothing to stand on, nothing left to burn, or
	// old; soul fire off soul sand or soul soil.
	Fade
)

// Change is one block change fire is about to make on its own.
type Change struct {
	Kind ChangeKind
	// Pos is the block that changes and Block what is there now: the block burning, the air
	// fire spreads into (the campfire it lights), the fire going out.
	Pos   cube.Pos
	Block uint32
	// From is the fire or lava the change comes from, Pos for a Fade.
	From cube.Pos
}

// GuardFunc says whether fire may make change c: false keeps the block as it is. Runs: owner
// of the region, before the change.
type GuardFunc func(r *world.Region, c Change) bool

// SetGuard sets what allows or refuses the changes fire makes on its own; nil allows them
// all. Runs: any goroutine.
func (t *Ticker) SetGuard(f GuardFunc) {
	if f == nil {
		t.guard.Store(nil)
		return
	}
	t.guard.Store(&f)
}

// allowed asks the guard whether c may happen.
func (t *Ticker) allowed(r *world.Region, c Change) bool {
	g := t.guard.Load()
	return g == nil || (*g)(r, c)
}

// goOut puts out the fire (block) at pos when the guard allows it. True if it went out.
func (t *Ticker) goOut(r *world.Region, pos cube.Pos, block uint32) bool {
	if !t.allowed(r, Change{Kind: Fade, Pos: pos, Block: block, From: pos}) {
		return false
	}
	t.remove(r, pos)
	return true
}
