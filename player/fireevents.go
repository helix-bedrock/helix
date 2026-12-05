package player

import (
	"github.com/helix-bedrock/helix/fire"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// IgniteCause is what sets a block alight.
type IgniteCause uint8

// The ignite causes.
const (
	// IgniteSpread is fire spreading from the fire at Source into the air near it, or lighting
	// the campfire beside it.
	IgniteSpread IgniteCause = iota
	// IgniteLava is the lava at Source setting fire to the air near it.
	IgniteLava
	// IgniteFlintAndSteel is a player's flint and steel.
	IgniteFlintAndSteel
	// IgniteLightning is lightning's fire, where it struck and around it.
	IgniteLightning
)

// BlockIgniteEvent is a block about to catch fire: fire about to be lit in the air there, or
// a campfire about to be lit by the fire beside it. Cancel it and nothing is lit; a refused
// flint and steel is not worn.
type BlockIgniteEvent struct {
	Cancellable
	Region *world.Region
	Pos    cube.Pos
	Cause  IgniteCause
	// Source is the fire or lava the fire comes from (IgniteSpread, IgniteLava), else Pos.
	Source cube.Pos
	// Player is who lit it with flint and steel; nil for the other causes.
	Player *Player
}

// OnBlockIgnite listens to blocks catching fire.
func OnBlockIgnite(s *Setup, fn func(e *BlockIgniteEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.igniteEv, fn, p, opts...)
}

// BlockBurnEvent is a block about to burn in the fire at Fire beside it: burnt away (often
// turning to fire), or TNT lit. Cancel it and the block does not burn.
type BlockBurnEvent struct {
	Cancellable
	Region *world.Region
	Pos    cube.Pos
	Block  uint32
	Fire   cube.Pos
}

// OnBlockBurn listens to blocks burning.
func OnBlockBurn(s *Setup, fn func(e *BlockBurnEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.burnEv, fn, p, opts...)
}

// fireGuard fires the event for a change fire is about to make on its own: false if a
// listener refused it. Fire going out is a BlockFadeEvent. Runs: owner of the region.
func (s *Host) fireGuard(r *world.Region, c fire.Change) bool {
	g := s.game
	if g == nil {
		return true
	}
	switch c.Kind {
	case fire.Burn:
		if g.burnEv.Has() {
			e := BlockBurnEvent{Region: r, Pos: c.Pos, Block: c.Block, Fire: c.From}
			g.burnEv.fire(&e)
			return !e.Cancelled()
		}
	case fire.Spread:
		return s.igniteAllowed(r, c.Pos, IgniteSpread, c.From, nil)
	case fire.Lava:
		return s.igniteAllowed(r, c.Pos, IgniteLava, c.From, nil)
	case fire.Fade:
		if g.blockFadeEv.Has() {
			e := BlockFadeEvent{Region: r, Pos: c.Pos, Block: s.reg.Blocks.Air()}
			g.blockFadeEv.fire(&e)
			return !e.Cancelled()
		}
	}
	return true
}

// igniteAllowed fires the BlockIgniteEvent of pos catching fire: false if a listener refused
// it. Runs: owner of the region.
func (s *Host) igniteAllowed(r *world.Region, pos cube.Pos, cause IgniteCause, source cube.Pos, p *Player) bool {
	if s.game == nil || !s.game.igniteEv.Has() {
		return true
	}
	e := BlockIgniteEvent{Region: r, Pos: pos, Cause: cause, Source: source, Player: p}
	s.game.igniteEv.fire(&e)
	return !e.Cancelled()
}
