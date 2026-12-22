package circuit

import (
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// AchievementHooks are the moments of redstone blocks that earn achievements. Any may be nil.
// Runs: owner of the region.
type AchievementHooks struct {
	// HopperChanged is a hopper being placed at pos, or hearing a block beside it change.
	HopperChanged func(r *world.Region, pos cube.Pos)
	// PistonPulledBack is a sticky piston starting to pull back the piston at pos that pushed
	// it there before.
	PistonPulledBack func(r *world.Region, pos cube.Pos)
}

// SetAchievements sets what the moments that earn achievements run. Set before any player joins.
func (t *Ticker) SetAchievements(h AchievementHooks) { t.achieve = h }

// hopperChanged runs HopperChanged for the hopper at pos.
func (t *Ticker) hopperChanged(r *world.Region, pos cube.Pos) {
	if t.achieve.HopperChanged != nil {
		t.achieve.HopperChanged(r, pos)
	}
}

// markPushed keeps which piston pushed which, as BDS: e is about to move the block at at. A plain
// piston pushing a sticky one that faces it marks that one; a marked sticky piston pulling back a
// plain one that faces it runs PistonPulledBack, once for each piston pulled.
func (e *pistonEntity) markPushed(r *world.Region, pos, at cube.Pos, block uint32) {
	t := e.t
	if t.kind(block) != kindPiston {
		return
	}
	be, ok := r.BlockEntity(at)
	if !ok {
		return
	}
	o, ok := be.(*pistonEntity)
	if !ok {
		return
	}
	if o.sticky {
		o.pushed = false
	}
	own, ok := r.Block(pos, 0)
	if !ok || o.sticky == e.sticky || t.facingOf(block) != t.facingOf(own).opposite() {
		return
	}
	switch {
	case o.sticky && e.state == pistonExpanding:
		o.pushed = true
	case e.sticky && e.state == pistonRetracting && e.pushed && !o.pulled:
		o.pulled = true
		if t.achieve.PistonPulledBack != nil {
			t.achieve.PistonPulledBack(r, at)
		}
	}
}

// BlockEntityMoving implements world.BlockEntityMover: a piston another one moves goes along as it
// is, so what pushed it is not forgotten.
func (e *pistonEntity) BlockEntityMoving(*world.Region, cube.Pos) {}

// BlockEntityMoved implements world.BlockEntityMover.
func (e *pistonEntity) BlockEntityMoved(*world.Region, cube.Pos) {}
