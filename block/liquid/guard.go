package liquid

import (
	"sync/atomic"

	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// ChangeKind says what a change liquids make on their own is.
type ChangeKind uint8

const (
	// FlowInto is a liquid flowing from From into Pos.
	FlowInto ChangeKind = iota
	// Form is lava meeting water (or blue ice) and turning to stone, cobblestone, obsidian or
	// basalt, or water beside blue ice turning to brittle ice; From is the water, the blue
	// ice, or the lava flowing down into water.
	Form
)

// Change is one block change liquids are about to make on their own.
type Change struct {
	Kind ChangeKind
	// Pos is the block that changes and Block the state it is to get: the liquid flowing in,
	// or the block formed.
	Pos   cube.Pos
	Block uint32
	From  cube.Pos
}

// GuardFunc says whether liquids may make change c: false keeps the blocks as they are. Runs:
// owner of the region, before the change.
type GuardFunc func(r *world.Region, c Change) bool

// guard holds a GuardFunc.
type guard struct{ f atomic.Pointer[GuardFunc] }

// SetGuard sets what allows or refuses the changes liquids make on their own; nil allows them
// all. Runs: any goroutine.
func (l *Liquids) SetGuard(f GuardFunc) {
	if f == nil {
		l.guard.f.Store(nil)
		return
	}
	l.guard.f.Store(&f)
}

// allowed asks the guard whether c may happen.
func (l *Liquids) allowed(r *world.Region, c Change) bool {
	g := l.guard.f.Load()
	return g == nil || (*g)(r, c)
}
