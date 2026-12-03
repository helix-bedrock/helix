package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/world"
)

// MoveEvent is a player about to move or look elsewhere as its client says: up to 20 times a
// second for every player, so a listener must be quick. It does not fire while riding, where
// the vehicle moves, nor for what the server does to the player (TeleportEvent, pistons).
//
// Cancel puts the player back at From, still looking where it looks; of a turn alone, the
// server and other players keep the old rotation. Listeners may change To, and the player is
// moved there instead. Runs: the player's region.
type MoveEvent struct {
	Cancellable
	Player *Player
	// From and To are the player's feet.
	From, To mgl32.Vec3
	// FromRotation and ToRotation are where it looks.
	FromRotation, ToRotation world.Rotation
	// OnGround is what the client says: true when it hit something above or below.
	OnGround bool
}

// Moved reports whether the player changes place, not only where it looks.
func (e *MoveEvent) Moved() bool { return e.From != e.To }

// ChangesBlock reports whether the player's feet come into another block.
func (e *MoveEvent) ChangesBlock() bool { return vecPos(e.From) != vecPos(e.To) }

// OnMove listens to players moving and looking around.
func OnMove(s *Setup, fn func(e *MoveEvent), p Priority) error {
	return addListener(s, &s.h.game.moveEv, fn, p)
}

// fireMove tells the listeners of a movement the client made, which it changes as they say.
// False means the player was put somewhere else instead. Region tick.
func (p *Player) fireMove(m *world.Movement) bool {
	ev := &p.s.game.moveEv
	if !ev.Has() || p.entity == nil || p.vehicle != nil || p.dead() {
		return true
	}
	from, rot := p.entity.Position(), p.entity.Rotation()
	if from == m.Pos && rot == m.Rot {
		return true
	}
	eyes := mgl32.Vec3{0, eyeHeight, 0}
	e := MoveEvent{Player: p, From: from.Sub(eyes), To: m.Pos.Sub(eyes), FromRotation: rot, ToRotation: m.Rot, OnGround: m.OnGround}
	if from == m.Pos {
		// Subtracting cannot make these differ, but a listener asking Moved must not depend on it.
		e.To = e.From
	}
	to := e.To
	ev.fire(&e)
	// A listener may have moved the player itself.
	if p.entity == nil || p.entity.Position() != from {
		return false
	}
	switch {
	case e.Cancelled() && from == m.Pos:
		m.Rot = rot
		return true
	case e.Cancelled():
		p.putBack(e.From, m.Rot)
		return false
	case e.To != to:
		p.putBack(e.To, e.ToRotation)
		return false
	}
	m.Rot = e.ToRotation
	return true
}

// putBack moves the player and its client, instead of where the client went.
func (p *Player) putBack(feet mgl32.Vec3, rot world.Rotation) {
	p.move.velocity, p.move.moved = mgl32.Vec3{}, mgl32.Vec3{}
	p.teleportFeet(feet, rot)
}
