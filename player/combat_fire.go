package player

import (
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/blockname"
)

// lightFire is BDS's FlintAndSteelItem: always on the block beside the clicked face. If that
// block is air it plays the ignite sound and sets fire there (the fire turns to soul fire on
// soul sand or soul soil by itself). Either way the item wears by one, as BDS does.
// Fire lit inside an empty obsidian frame makes a nether portal instead (trySpawnPortal,
// which FlintAndSteelItem calls itself before the fire's own onPlace). A BlockIgniteEvent
// refused does nothing, not even the wear, and is false.
func (p *Player) lightFire(r *world.Region, clicked cube.Pos, face int32) bool {
	if face < 0 || face > int32(cube.FaceEast) || !p.inReach(clicked) {
		return false
	}
	pos := clicked.Side(cube.Face(face))
	blocks := p.s.reg.Blocks
	if b, ok := r.Block(pos, 0); ok && b == blocks.Air() {
		if !p.s.igniteAllowed(r, pos, IgniteFlintAndSteel, pos, p) {
			return false
		}
		playSound(r, pos, soundEvent{name: packet.SoundEventIgnite, pos: blockCenter(pos), extra: -1}, nil)
		if !p.lightPortal(r, pos) {
			p.setFire(r, pos)
		}
	}
	if !p.creative() {
		p.hurtHeld(1)
	}
	return true
}

// setFire puts the player's fire in the air at pos, false if a listener stopped it.
func (p *Player) setFire(r *world.Region, pos cube.Pos) bool {
	fire, ok := p.s.reg.Blocks.Block(blockname.Fire)
	if !ok || !p.mayPlaceFire(pos, fire) || !r.SetBlock(pos, 0, fire) {
		return false
	}
	r.UpdateNeighbours(pos)
	return true
}

// fireChargeSoundData is the data BDS sends with the fire charge's sound.
const fireChargeSoundData = 78642

// useFireCharge is a fire charge used on a block, measured on BDS 1.26.70. Clicked TNT is lit.
// Else the block beside the clicked face has to be air, and then a clicked campfire, candle or
// candle cake is lit, an empty obsidian frame there becomes a nether portal, or fire is set
// there where fire can stand. Only when one of these happened is there a sound, the ghast's
// shot at the corner of that block, and is one charge used up outside creative: unlike flint
// and steel (lightFire), a charge that lit nothing is kept.
func (p *Player) useFireCharge(r *world.Region, clicked cube.Pos, face int32) bool {
	if face < 0 || face > int32(cube.FaceEast) || !p.inReach(clicked) {
		return false
	}
	target, ok := r.Block(clicked, 0)
	if !ok {
		return false
	}
	pos := clicked
	if p.s.reg.Blocks.Name(target) == nameTNT {
		if !p.s.PrimeBlock(r, clicked, p) {
			return false
		}
	} else {
		pos = clicked.Side(cube.Face(face))
		if b, ok := r.Block(pos, 0); !ok || b != p.s.reg.Blocks.Air() || !p.fireChargeLights(r, clicked, target, pos) {
			return false
		}
	}
	levelEvent(r, pos, blockVec(pos), packet.LevelEventSoundGhastFireball, fireChargeSoundData)
	if !p.creative() {
		p.useHeld()
	}
	return true
}

// fireChargeLights lights the clicked block if it is one a fire charge lights, else makes a
// portal or fire in the air at pos beside it. False if nothing was lit.
func (p *Player) fireChargeLights(r *world.Region, clicked cube.Pos, target uint32, pos cube.Pos) bool {
	f := p.s.fire
	if f == nil {
		return false
	}
	switch name := p.s.reg.Blocks.Name(target); {
	case name == blockname.Campfire || name == blockname.SoulCampfire:
		return f.LightCampfire(r, clicked)
	case f.IsCandle(target):
		return f.LightCandle(r, clicked)
	}
	if !p.s.igniteAllowed(r, pos, IgniteFireCharge, pos, p) {
		return false
	}
	return p.lightPortal(r, pos) || f.MayPlace(r, pos) && p.setFire(r, pos)
}

// mayPlaceFire runs BlockPlaceEvent for fire set by the player; false if a listener stopped
// it.
func (p *Player) mayPlaceFire(pos cube.Pos, fire uint32) bool {
	g := p.s.game
	if !g.placeEv.Has() {
		return true
	}
	e := BlockPlaceEvent{Player: p, Pos: pos, Block: fire}
	g.placeEv.fire(&e)
	return !e.Cancelled()
}

// putOutFire is BDS's extinguishFire, run when a player starts breaking a block: fire or soul
// fire in the block beside the clicked face goes out with the extinguish sound. True if it
// did; the block clicked is then not broken.
func (p *Player) putOutFire(r *world.Region, clicked cube.Pos, face int32) bool {
	if face < 0 || face > int32(cube.FaceEast) {
		return false
	}
	pos := clicked.Side(cube.Face(face))
	b, ok := r.Block(pos, 0)
	if !ok {
		return false
	}
	if name := p.s.reg.Blocks.Name(b); name != blockname.Fire && name != blockname.SoulFire {
		return false
	}
	playSound(r, pos, soundEvent{name: packet.SoundEventExtinguishFire, pos: blockCenter(pos), extra: -1}, nil)
	if r.SetBlock(pos, 0, p.s.reg.Blocks.Air()) {
		r.UpdateNeighbours(pos)
	}
	return true
}
