package player

import (
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/actor/mob/wither"
	"github.com/helix-bedrock/helix/game/gameevent"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// dispensedSkullYaw is how far a wither skull a dispenser puts down is turned, in degrees: always the
// same, whichever way the dispenser faces.
const dispensedSkullYaw = 270

// dispenseWitherSkull is BDS's dispense of a wither skeleton skull: when the block in front is air and
// one of the places of a wither's body ([wither.Body]), the skull goes there, standing on the floor,
// and builds the wither it may complete; the click plays and the place shows there. False leaves the
// skull to the other dispenses.
func (s *Host) dispenseWitherSkull(d dispense) bool {
	r := d.r
	if d.c.items[d.slot].Name != blockname.WitherSkeletonSkull {
		return false
	}
	name := func(p cube.Pos) string {
		b, ok := r.Block(p, 0)
		if !ok {
			return ""
		}
		return s.reg.Blocks.Name(b)
	}
	if name(d.front) != blockname.Air || !wither.Body(name, isSoulGround, d.front) {
		return false
	}
	skull, ok := s.reg.Blocks.Block(blockname.WitherSkeletonSkull)
	if !ok {
		return false
	}
	skull = s.withState(skull, statename.FacingDirection, int32(cube.FaceUp))
	if !r.SetBlock(d.front, 0, skull) {
		return false
	}
	r.UpdateNeighbours(d.front)
	e := &skullEntity{s: s, skullType: skullTypes[blockname.WitherSkeletonSkull], rotation: dispensedSkullYaw}
	if r.SetBlockEntity(d.front, e) {
		r.SendBlockEntity(d.front)
	}
	d.takeOne()
	s.buildWither(r, d.front)
	playSound(r, d.front, soundEvent{name: packet.SoundEventBlockClick, pos: blockCenter(d.front), extra: -1}, nil)
	s.postBlockGameEvent(r, gameevent.BlockPlace, d.front, nil, skull, true)
	return true
}
