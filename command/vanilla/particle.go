package vanilla

import (
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/world"
)

// BDS 1.26.60's /particle: particle <effect> [position], for game directors. Any name is
// taken (the client shows the effects it knows); without a position the effect shows where
// the player is. Every player whose client has the chunk there sees it.
var particleCmd = command.Spec{
	Name: "particle", Description: "commands.spawnParticleEmitter.description", Permission: command.GameDirectors,
	Overloads: []command.Runnable{particleOverload{}},
}

// particleOverload is /particle's one overload.
type particleOverload struct {
	Effect   string
	Position command.Optional[command.Position]
}

// Run shows the effect on the region that owns the place.
func (c particleOverload) Run(src command.Source, out *command.Output) {
	p, ok := player.SourcePlayer(src)
	if !ok {
		out.Fail("commands.generic.noTargetMatch")
		return
	}
	pos := src.Position()
	if c.Position.Set {
		pos = c.Position.Value.Resolve(src)
	}
	r := p.State().Region
	if r == nil {
		out.Fail("commands.generic.noTargetMatch")
		return
	}
	at := world.BlockAt(pos)
	name := c.Effect
	r.Dimension().RunAt(world.ChunkPos(int32(at[0]), int32(at[2])), func(r *world.Region) { //nolint:gosec // block coordinates fit int32
		r.SpawnParticle(name, pos)
	})
	out.Success("commands.spawnParticleEmitter.success", c.Effect)
}
