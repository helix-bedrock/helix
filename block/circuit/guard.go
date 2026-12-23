package circuit

import (
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// ChangeKind says what a change the circuits make on their own is.
type ChangeKind uint8

const (
	// Extend is a piston pushing out.
	Extend ChangeKind = iota
	// Retract is a piston pulling its arm in, and a sticky piston what is stuck to it.
	Retract
	// Note is a note block playing.
	Note
)

// Change is one change the circuits are about to make on their own.
type Change struct {
	Kind ChangeKind
	// Pos is the piston or the note block.
	Pos cube.Pos
	// Facing is the way a piston points, Sticky whether it is a sticky one.
	Facing cube.Face
	Sticky bool
	// Moves is the blocks a piston moves, one block along Facing as it pushes and one back
	// towards it as it pulls, and Breaks the blocks in their way that break and drop. The
	// guard must not change them.
	Moves, Breaks []cube.Pos
	// Instrument and Pitch are what a note block plays, BDS's numbers: the guard may change
	// them. Pitch is 0 to 24.
	Instrument, Pitch uint8
}

// GuardFunc says whether the circuits may make change c: false and a piston stays as it is,
// trying again on the next redstone tick, or a note block plays nothing. Runs: owner of the
// region, before the change.
type GuardFunc func(r *world.Region, c *Change) bool

// SetGuard sets what allows or refuses the changes the circuits make on their own; nil
// allows them all. Runs: any goroutine.
func (t *Ticker) SetGuard(fn GuardFunc) { t.guard.set(fn) }

// allowed asks the guard whether c may happen.
func (t *Ticker) allowed(r *world.Region, c *Change) bool {
	g := t.guard.get()
	return g == nil || g(r, c)
}
