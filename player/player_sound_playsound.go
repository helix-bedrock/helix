package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
)

// PlaySound plays the sound name (a sound event of the resource packs' sound_definitions,
// such as "random.levelup") to the player alone, heard as coming from pos. Volume and pitch
// are 1 for the sound as recorded. Region.PlaySound plays one to everyone near. Runs: the
// player's region.
func (p *Player) PlaySound(name string, pos mgl32.Vec3, volume, pitch float32) {
	p.send(world.SoundPacket(name, pos, volume, pitch))
	p.flush()
}

// StopSound stops the sound name for the player, wherever it plays. Runs: the player's
// region.
func (p *Player) StopSound(name string) {
	p.send(&packet.StopSound{SoundName: name})
	p.flush()
}

// StopAllSounds stops every sound the player hears. Runs: the player's region.
func (p *Player) StopAllSounds() {
	p.send(&packet.StopSound{StopAll: true})
	p.flush()
}
