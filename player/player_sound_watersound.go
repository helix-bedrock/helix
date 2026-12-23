package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/mob"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
)

// The heights of a player's box by pose, matching BDS: a sneaking player is lower, and one
// swimming, crawling or gliding is as low as its box is wide.
const (
	// sneakHeight is the box's height while sneaking.
	sneakHeight = 1.5
	// lowHeight is the box's height while swimming, crawling or gliding.
	lowHeight = 0.6
)

// bodyCenter is the middle of the player's box in its current pose, where its water sounds
// play, matching BDS.
func (p *Player) bodyCenter() mgl32.Vec3 {
	return p.feet().Add(mgl32.Vec3{0, p.poseHeight() / 2, 0})
}

// poseHeight is the height of the player's box in its current pose.
func (p *Player) poseHeight() float32 {
	switch {
	case p.Moving(MoveSwimming), p.Moving(MoveCrawling), p.Gliding():
		return lowHeight
	case p.Moving(MoveSneaking):
		return sneakHeight
	}
	return playerHeight
}

// waterSounds plays the sounds of the player's body meeting water, matching BDS: the splash
// when it first gets in the water (inWater after wasIn was off), and the underwater enter and
// exit sounds when its head goes under or comes out (headIn against wasHead). Getting the
// feet out of the water makes no sound. A spectator, or a player riding anything, makes none.
// All play at the middle of its box to everyone near, the player too. Runs: the player's
// region.
func (p *Player) waterSounds(r *world.Region, wasIn, inWater, wasHead, headIn bool) {
	if p.vehicle != nil || p.mode() == GameModeSpectator {
		return
	}
	at := p.bodyCenter()
	if inWater && !wasIn {
		playSound(r, world.BlockAt(at), soundEvent{name: packet.SoundEventSplash, pos: at, extra: mob.SplashData(p.move.velocity[0], p.move.velocity[1], p.move.velocity[2])}, nil)
		p.s.postGameEvent(r, gameEventSplash, at, p, 0, false)
	}
	if headIn == wasHead {
		return
	}
	name := packet.SoundEventAmbientUnderwaterExit
	if headIn {
		name = packet.SoundEventAmbientUnderwaterEnter
	}
	playSound(r, world.BlockAt(at), soundEvent{name: name, pos: at, extra: -1}.by(entityname.Player), nil)
}
