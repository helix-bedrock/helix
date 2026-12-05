package world

import (
	"math/rand/v2"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/protocol/packet"
)

// SpawnParticle shows the particle effect name (a particle package name, or one a resource
// pack adds) at pos, at the end of the tick, to every player whose client has the chunk
// there, as BDS's SpawnParticleEffect. Particles are only shown: nothing in the world
// changes. Runs: owner of the region that owns pos's chunk.
func (r *Region) SpawnParticle(name string, pos mgl32.Vec3) {
	r.Broadcast(BlockAt(pos), ParticlePacket(r.d, name, pos), nil)
}

// SpawnParticles shows count of the particle effect name around pos, each moved by up to
// spread on every axis, either way, by chance: a burst, as Paper's count and offset make.
// Runs: owner of the region that owns pos's chunk.
func (r *Region) SpawnParticles(name string, pos mgl32.Vec3, count int, spread mgl32.Vec3) {
	for range count {
		r.SpawnParticle(name, pos.Add(SpreadOffset(spread)))
	}
}

// ParticlePacket is the packet that shows the particle effect name at pos in d to a client.
// Runs: anywhere.
func ParticlePacket(d *Dimension, name string, pos mgl32.Vec3) *packet.SpawnParticleEffect {
	pk := &packet.SpawnParticleEffect{EntityUniqueID: -1, Position: pos, ParticleName: name}
	if d != nil {
		pk.Dimension = byte(d.ID()) //nolint:gosec // dimension IDs fit a byte
	}
	return pk
}

// SpreadOffset is an offset of up to spread on each axis, either way, by chance. Only for
// what is shown: game rules never read it, so it need not be seeded. Runs: anywhere.
func SpreadOffset(spread mgl32.Vec3) mgl32.Vec3 {
	var off mgl32.Vec3
	for i, s := range spread {
		if s != 0 {
			off[i] = (rand.Float32()*2 - 1) * s //nolint:gosec // looks only
		}
	}
	return off
}
