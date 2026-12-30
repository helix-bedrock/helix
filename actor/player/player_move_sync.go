package player

import (
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/actor/projectile"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// BDS 1.26.60's movement sync for actors that are not players: clients move the actor
// themselves from the velocity in AddActor, and BDS tells them only where it is, with
// MoveActorDelta, when it moved enough.
const (
	// actorMoveDropped and actorMoveFar are BDS's defaults for a definition's conditional
	// bandwidth optimization (an actor without a definition, such as a falling block, gets
	// these), and actorMoveTicksShare the part of its dropped ticks BDS uses.
	actorMoveDropped    = projectile.MoveDropped
	actorMoveFar        = projectile.MoveFar
	actorMoveTicksShare = 0.75
	// actorMoveMin and actorRestMin are squared distances, actorTurnMin degrees: BDS's limits
	// on when a move is worth sending.
	actorMoveMin = 0.0001
	actorRestMin = 1e-6
	actorTurnMin = 4
	// actorDegreesPerByte is one step of a rotation in a move.
	actorDegreesPerByte = 360.0 / 256
)

// actorMoves is what those who see an actor were last told of its movement: the last move
// sent and the tick each of them last got one. Runs: owner of the actor's entity.
type actorMoves struct {
	pos    mgl32.Vec3
	rot    world.Rotation
	ground bool
	sentTo map[*world.Entity]int64
	// missed holds the players a move was held back from: the fields of a move are what
	// changed since the last one sent to anyone, so their next one carries every field.
	missed map[*world.Entity]bool
	// seers is scratch for the players a move went over, to forget the ones gone.
	seers []*world.Entity
	// held is scratch for those of them a move was held back from.
	held []*world.Entity
	// built is scratch for the moves one send made, one for each Ticks and kind of move: the
	// players that get the same move share its packet.
	built   []builtMove
	dropped int32
	far     float32
	// head is set for mobs, whose moves carry the head yaw.
	head bool
}

// start sets where the actor was spawned, which AddActor told its viewers, and how seldom
// far players get its moves.
func (m *actorMoves) start(pos mgl32.Vec3, rot world.Rotation, dropped int32, far float32) {
	m.pos, m.rot, m.dropped, m.far = pos, rot, dropped, far
}

// update is BDS's check of whether a move is worth sending: moved
// more than a hundredth of a block, or turned more than 4 degrees, or come to rest.
func (m *actorMoves) update(e *world.Entity, vel mgl32.Vec3) {
	pos, rot := e.Position(), e.Rotation()
	d := pos.Sub(m.pos)
	moved, speed := d.Dot(d), vel.Dot(vel)
	turned := (abs32(float32(rotationByte(rot.Pitch))-float32(rotationByte(m.rot.Pitch))) +
		abs32(float32(rotationByte(rot.Yaw))-float32(rotationByte(m.rot.Yaw)))) * actorDegreesPerByte
	if m.head {
		turned += abs32(float32(rotationByte(rot.HeadYaw))-float32(rotationByte(m.rot.HeadYaw))) * actorDegreesPerByte
	}
	if moved <= actorMoveMin && turned <= actorTurnMin && (moved <= actorRestMin || speed >= actorRestMin) {
		return
	}
	if moved <= actorMoveMin && turned <= actorTurnMin {
		// It came to rest: no move follows this one, so a player it would skip never
		// learns where it stopped.
		m.sendNow(e)
		return
	}
	m.send(e)
}

// send is BDS's MoveActorDelta: only the fields that changed since the last one,
// and the head rotation only for mobs. What differs per player is how far they are:
// further off they get it less often, and Ticks says how many ticks it is meant
// to last. It is 0 near by, and 0 for all on the tick it lands or leaves the ground.
func (m *actorMoves) send(e *world.Entity) { m.sendMove(e, false) }

// sendNow is send to every player at once with Ticks 0, as the move BDS sends on the tick
// after a projectile sticks: where it stopped must reach players a move would skip.
func (m *actorMoves) sendNow(e *world.Entity) { m.sendMove(e, true) }

func (m *actorMoves) sendMove(e *world.Entity, now bool) {
	pos, rot := e.Position(), e.Rotation()
	ground := e.OnGround()
	// The move is built here and copied to the heap only once a player is sent it: most
	// moves of an actor nobody near sees go nowhere.
	pk := &packet.MoveActorDelta{EntityRuntimeID: e.RuntimeID(), OnGround: ground}
	if pos[0] != m.pos[0] {
		pk.PositionX = protocol.Option(pos[0])
	}
	if pos[1] != m.pos[1] {
		pk.PositionY = protocol.Option(pos[1])
	}
	if pos[2] != m.pos[2] {
		pk.PositionZ = protocol.Option(pos[2])
	}
	if rotationByte(rot.Pitch) != rotationByte(m.rot.Pitch) {
		pk.RotationX = protocol.Option(rot.Pitch)
	}
	if rotationByte(rot.Yaw) != rotationByte(m.rot.Yaw) {
		pk.RotationY = protocol.Option(rot.Yaw)
	}
	if m.head && rotationByte(rot.HeadYaw) != rotationByte(m.rot.HeadYaw) {
		pk.RotationYHead = protocol.Option(rot.HeadYaw)
	}
	same := ground == m.ground && !now
	r := e.Region()
	if r == nil {
		m.pos, m.rot, m.ground = pos, rot, ground
		return
	}
	tick := r.CurrentTick()
	m.seers, m.held = m.seers[:0], m.held[:0]
	e.EachSeer(func(p *world.Entity) {
		m.seers = append(m.seers, p)
		var ticks int64
		if same {
			ticks = moveTicks(m.dropped, m.far, pos.Sub(p.Position()).Len())
		}
		if last, ok := m.sentTo[p]; ok && tick < last+ticks {
			m.held = append(m.held, p)
			return
		}
		if m.sentTo == nil {
			m.sentTo = make(map[*world.Entity]int64)
		}
		m.sentTo[p] = tick
		full := m.missed[p]
		if full {
			delete(m.missed, p)
		}
		p.SendTo(m.packetFor(pk, ticks, full, pos, rot))
	})
	if len(m.held) != 0 && len(m.held) == len(m.seers) {
		// Nobody got it: what they know stays as it was and the next tick looks again, also
		// when the actor keeps still from here on, such as a mob that only turned its head.
		e.MoveAgain()
	} else {
		m.pos, m.rot, m.ground = pos, rot, ground
		m.miss()
	}
	m.forgetGone()
}

// miss notes the players a move that others got was held back from.
func (m *actorMoves) miss() {
	if len(m.held) != 0 && m.missed == nil {
		m.missed = make(map[*world.Entity]bool)
	}
	for _, p := range m.held {
		m.missed[p] = true
	}
}

// forgetGone drops the players that no longer see the actor, so one that lives long does
// not keep every player that ever saw it (and its whole entity) in its maps.
func (m *actorMoves) forgetGone() {
	defer clear(m.seers)
	defer clear(m.held)
	defer m.forgetBuilt()
	if len(m.sentTo) <= len(m.seers) && len(m.missed) <= len(m.seers) {
		return
	}
	for p := range m.sentTo {
		if !slices.Contains(m.seers, p) {
			delete(m.sentTo, p)
		}
	}
	for p := range m.missed {
		if !slices.Contains(m.seers, p) {
			delete(m.missed, p)
		}
	}
}

// builtMove is a move one send made: the packet of every player it goes to with these Ticks,
// the move with every field set when full.
type builtMove struct {
	ticks int64
	full  bool
	pk    *packet.MoveActorDelta
}

// packetFor is the move a player gets with ticks: pk, or with every field set (fullMove) for a
// player that missed moves. Each kind is made once a send: what is sent is never changed after,
// so the players it is the same for share one packet.
func (m *actorMoves) packetFor(pk *packet.MoveActorDelta, ticks int64, full bool, pos mgl32.Vec3, rot world.Rotation) *packet.MoveActorDelta {
	for _, b := range m.built {
		if b.ticks == ticks && b.full == full {
			return b.pk
		}
	}
	out := new(packet.MoveActorDelta)
	*out = *pk
	if full {
		m.fullMove(out, pos, rot)
	}
	out.Ticks = uint64(ticks) //nolint:gosec // never negative
	m.built = append(m.built, builtMove{ticks: ticks, full: full, pk: out})
	return out
}

// forgetBuilt empties the moves of the last send, so the scratch keeps no packet alive.
func (m *actorMoves) forgetBuilt() {
	clear(m.built)
	m.built = m.built[:0]
}

// fullMove sets every field of pk, for a player that missed moves.
func (m *actorMoves) fullMove(pk *packet.MoveActorDelta, pos mgl32.Vec3, rot world.Rotation) {
	pk.PositionX, pk.PositionY, pk.PositionZ = protocol.Option(pos[0]), protocol.Option(pos[1]), protocol.Option(pos[2])
	pk.RotationX, pk.RotationY = protocol.Option(rot.Pitch), protocol.Option(rot.Yaw)
	if m.head {
		pk.RotationYHead = protocol.Option(rot.HeadYaw)
	}
}

// moveTicks is BDS's count of ticks a move lasts for a player dist away.
func moveTicks(dropped int32, far, dist float32) int64 {
	share := float32(1)
	if far >= dist {
		share = dist / far
	}
	return int64(float32(dropped) * actorMoveTicksShare * share)
}
