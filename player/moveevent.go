package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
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
func (e *MoveEvent) ChangesBlock() bool { return world.BlockAt(e.From) != world.BlockAt(e.To) }

// OnMove listens to players moving and looking around.
func OnMove(s *Setup, fn func(e *MoveEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.moveEv, fn, p, opts...)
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

// MoveFlagEvent is a player about to start or stop sneaking, sprinting, swimming or crawling,
// as its client asks (gliding has GlideEvent). Cancelled, the player stays as it was: its
// client is told, and others never see the change. Runs: the player's region.
type MoveFlagEvent struct {
	Cancellable
	Player *Player
	Flag   MoveFlag
	Start  bool
}

// OnMoveFlag listens to players starting and stopping sneaking, sprinting, swimming and
// crawling.
func OnMoveFlag(s *Setup, fn func(e *MoveFlagEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.moveFlagEv, fn, p, opts...)
}

// askMoving puts the player in or out of movement state f if its listeners let it.
func (p *Player) askMoving(f MoveFlag, on bool) {
	if p.Moving(f) == on {
		return
	}
	if ev := &p.s.game.moveFlagEv; ev.Has() {
		e := MoveFlagEvent{Player: p, Flag: f, Start: on}
		ev.fire(&e)
		if e.Cancelled() {
			p.sendOwnFlags()
			return
		}
	}
	p.SetMoving(f, on)
}

// JumpEvent is a player that jumped. Its client jumps on its own, so it cannot be cancelled:
// refuse the move instead (OnMove). Runs: the player's region.
type JumpEvent struct {
	Player *Player
}

// OnJump listens to players jumping.
func OnJump(s *Setup, fn func(e *JumpEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.jumpEv, fn, p, opts...)
}

// FlyEvent is a player about to start or stop flying as in creative, as its client asks and
// is allowed to. Cancelled, it stays as it was and its client is told. Runs: the player's
// region.
type FlyEvent struct {
	Cancellable
	Player *Player
	Start  bool
}

// OnFly listens to players starting and stopping flying.
func OnFly(s *Setup, fn func(e *FlyEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.flyEv, fn, p, opts...)
}

// askFlying starts or stops the player's flying if its listeners let it, and otherwise shows
// the player its abilities as they are. False says they refused.
func (p *Player) askFlying(on bool) bool {
	if ev := &p.s.game.flyEv; ev.Has() && p.abilities.Flag(AbilityFlying) != on {
		e := FlyEvent{Player: p, Start: on}
		ev.fire(&e)
		if e.Cancelled() {
			p.send(&packet.UpdateAbilities{AbilityData: p.abilities.Data(p.uniqueID)})
			return false
		}
	}
	p.abilities.SetFlag(AbilityLayerBase, AbilityFlying, on)
	return true
}

// TeleportEvent is a player about to be teleported (Player.Teleport: /tp, plugins). Listeners
// may change where to. Portals, respawns and moves put back do not fire it. Runs: the player's
// region.
type TeleportEvent struct {
	Cancellable
	Player *Player
	// From is where its feet are, in the dimension it is in.
	From mgl32.Vec3
	// Dimension is where it goes, nil for the dimension it is in, and To where its feet will
	// be there.
	Dimension *world.Dimension
	To        mgl32.Vec3
	Rotation  world.Rotation
}

// OnTeleport listens to players being teleported.
func OnTeleport(s *Setup, fn func(e *TeleportEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.teleportEv, fn, p, opts...)
}
