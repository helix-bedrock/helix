package world

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/protocol/packet"
)

// PlaySound plays the sound name (a sound event of the resource packs' sound_definitions,
// such as "random.levelup") at pos, at the end of the tick, to every player whose client has
// the chunk there, as /playsound does for each player it reaches. Volume and pitch are 1 for
// the sound as recorded; a louder sound carries further, as the client works out. Sounds are
// only heard: nothing in the world changes. Runs: owner of the region that owns pos's chunk.
func (r *Region) PlaySound(name string, pos mgl32.Vec3, volume, pitch float32) {
	r.Broadcast(BlockAt(pos), SoundPacket(name, pos, volume, pitch), nil)
}

// SoundPacket is the packet that plays the sound name at pos to a client. Runs: anywhere.
func SoundPacket(name string, pos mgl32.Vec3, volume, pitch float32) *packet.PlaySound {
	return &packet.PlaySound{SoundName: name, Position: pos, Volume: volume, Pitch: pitch}
}
