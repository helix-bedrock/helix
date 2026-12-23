package player

import (
	"github.com/helix-bedrock/helix/block/liquid"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// BlockFromToEvent is water or lava about to flow from the block From into To: down, or
// sideways along its way down. Cancel it and the liquid does not flow there.
type BlockFromToEvent struct {
	Cancellable
	Region   *world.Region
	From, To cube.Pos
	// Liquid is the liquid state To is to get.
	Liquid uint32
}

// OnBlockFromTo listens to liquids flowing.
func OnBlockFromTo(s *Setup, fn func(e *BlockFromToEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.fromToEv, fn, p, opts...)
}

// BlockFormEvent is a block about to form on its own: lava meeting water turning to
// obsidian (a source), cobblestone or stone, or to basalt over soul soil by blue ice. Cancel it
// and the lava stays as it is.
type BlockFormEvent struct {
	Cancellable
	Region *world.Region
	Pos    cube.Pos
	// Block is the block that forms.
	Block uint32
	// From is the block it forms by: the water, or the blue ice; the lava itself when lava
	// flows down into water.
	From cube.Pos
}

// OnBlockForm listens to blocks forming.
func OnBlockForm(s *Setup, fn func(e *BlockFormEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.formEv, fn, p, opts...)
}

// liquidGuard fires the event for a change liquids are about to make on their own: false if a
// listener refused it. Runs: owner of the region.
func (s *Host) liquidGuard(r *world.Region, c liquid.Change) bool {
	g := s.game
	if g == nil {
		return true
	}
	switch c.Kind {
	case liquid.FlowInto:
		if g.fromToEv.Has() {
			e := BlockFromToEvent{Region: r, From: c.From, To: c.Pos, Liquid: c.Block}
			g.fromToEv.fire(&e)
			return !e.Cancelled()
		}
	case liquid.Form:
		if g.formEv.Has() {
			e := BlockFormEvent{Region: r, Pos: c.Pos, Block: c.Block, From: c.From}
			g.formEv.fire(&e)
			return !e.Cancelled()
		}
	}
	return true
}
