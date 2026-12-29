package player

import (
	"sync/atomic"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// A player whose respawn point is in another dimension than the one it died in is taken there
// before it comes back, still dead behind its death screen, as BDS does: its client loads the new
// dimension and is then told the place found.

// anchorAsk asks the Nether whether a respawn anchor would take a player back, before the player
// is sent there.
type anchorAsk struct {
	// spawn is the respawn point asked about.
	spawn spawnPointState
	// answer is one of the anchor answers below.
	answer atomic.Int32
}

// The answers of an anchorAsk.
const (
	// anchorUnknown is no answer yet.
	anchorUnknown int32 = iota
	// anchorWorks is an anchor with a charge and room beside it.
	anchorWorks
	// anchorFails is one that is gone, empty or blocked.
	anchorFails
)

// anchorAskReach is how far around an anchor chunks are loaded to look at it, in blocks.
const anchorAskReach = 16

// anchorAnswer is what the Nether says of the player's anchor, asking it if it was not asked yet.
// Runs: the player's region.
func (p *Player) anchorAnswer() int32 {
	if p.anchorAsked == nil || p.anchorAsked.spawn != p.spawn {
		p.anchorAsked = &anchorAsk{spawn: p.spawn}
		at := p.spawn.pos
		x, z := int32(at[0]), int32(at[2]) //nolint:gosec // block coordinates fit int32
		hold := p.s.nether.KeepLoaded(world.Box(x-anchorAskReach, z-anchorAskReach, x+anchorAskReach, z+anchorAskReach), false)
		p.anchorAsked.look(p.s, hold, arrivalWaitTicks)
	}
	answer := p.anchorAsked.answer.Load()
	if answer != anchorUnknown {
		p.anchorAsked = nil
	}
	return answer
}

// look looks at the anchor on the Nether's next tick, and again each tick until the chunks around
// it are loaded. After tries ticks without them it says the anchor works, for the player looks at
// it again once it is there. It lets go of hold when it answered.
func (a *anchorAsk) look(s *Host, hold *world.Ticket, tries int) {
	s.nether.RunAt(chunkPosOf(a.spawn.pos[0], a.spawn.pos[2]), func(r *world.Region) {
		loaded := portalAreaLoaded(r, a.spawn.pos)
		if !loaded && tries > 0 {
			a.look(s, hold, tries-1)
			return
		}
		answer := anchorWorks
		if _, ok := s.anchorPlace(r, a.spawn); loaded && !ok {
			answer = anchorFails
		}
		a.answer.Store(answer)
		hold.Release()
	})
}

// respawnTarget is the dimension the dead player comes back in, false while it is not known yet.
// An anchor in another dimension is looked at first: one that does not work is forgotten, and the
// player comes back without it.
func (p *Player) respawnTarget() (*world.Dimension, bool) {
	if p.spawn.anchored() && p.s.nether != nil && p.dim != p.s.nether {
		switch p.anchorAnswer() {
		case anchorUnknown:
			return nil, false
		case anchorFails:
			p.forgetAnchor()
		}
	}
	return p.respawnDimension(), true
}

// crossDead takes the dead player to the dimension to, to the corner of the block it comes back
// at or near, as BDS tells the client. The respawn goes on there.
func (p *Player) crossDead(to *world.Dimension) {
	at := p.spawn.stand
	if !p.spawn.set {
		_, spawn := p.worldSpawn()
		at = cube.Pos{int(spawn[0]), int(spawn[1]), int(spawn[2])}
	}
	p.changeDimension(&dimMove{to: to, eyes: cornerOf(at), rot: p.entity.Rotation(), arrive: func(*world.Region) bool { return true }})
}

// cornerOf is the lowest corner of the block at pos, which is how BDS names a respawn point to the
// client before it has looked for a place there.
func cornerOf(pos cube.Pos) mgl32.Vec3 {
	return mgl32.Vec3{float32(pos[0]), float32(pos[1]), float32(pos[2])}
}
