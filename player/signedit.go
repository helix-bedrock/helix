package player

import (
	"github.com/helix-bedrock/world/cube"
)

// SignEditEvent fires when a player is done editing a sign, before what it wrote is kept.
// Front and Back are the sides as they will be: a side whose text the player changed is its
// own, the other as it was. Cancelled, the sign keeps what it showed and the player is shown
// it again; a listener may change Front and Back. Runs: the player's region.
type SignEditEvent struct {
	Cancellable
	Player      *Player
	Pos         cube.Pos
	Front, Back SignSide
}

// OnSignEdit listens to players editing signs.
func OnSignEdit(s *Setup, fn func(e *SignEditEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.signEditEv, fn, p, opts...)
}

// OpenSign opens the sign editor on the sign at pos, its front or back, as placing a sign
// does: the sign is the player's to edit until it is done, and what it writes is kept as any
// edit. False if there is no sign there in the player's region, or another player edits it.
// Runs: the player's region.
func (p *Player) OpenSign(pos cube.Pos, front bool) bool {
	if p.entity == nil {
		return false
	}
	r := p.entity.Region()
	if r == nil || !p.openSign(r, pos, front) {
		return false
	}
	p.flush()
	return true
}
