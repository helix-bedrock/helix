package commands

import (
	"strings"

	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/player"
)

// BDS 1.26.60's /summon: summon <entityType> [spawnPos], and
// summon <entityType> <spawnPos> <yRot> <xRot> <spawnEvent>, which runs the event in place of
// minecraft:entity_spawned. The name tag and facing overloads come later. Only
// mobs with a definition the mob runtime runs, and the evoker's fang, can be summoned; a player has to run it,
// since the console has no dimension yet.

var summon = command.Spec{
	Name: "summon", Description: "commands.summon.description", Permission: command.GameDirectors,
	Overloads: []command.Runnable{summonOverload{}, summonEventOverload{}},
}

// summonOverload is /summon <entityType> [spawnPos].
type summonOverload struct {
	EntityType command.EntityType `cmd:"entityType"`
	SpawnPos   command.Optional[command.Position]
}

// Run adds the mob at the position, the runner's feet by default, on the runner's region.
func (c summonOverload) Run(src command.Source, out *command.Output) {
	p, ok := player.SourcePlayer(src)
	if !ok {
		out.Fail("commands.generic.noTargetMatch")
		return
	}
	typ := string(c.EntityType)
	if !strings.Contains(typ, ":") {
		typ = "minecraft:" + typ
	}
	if !p.Host().CanSummon(typ) {
		out.Fail("commands.summon.failed")
		return
	}
	pos := src.Position()
	if c.SpawnPos.Set {
		pos = c.SpawnPos.Value.Resolve(src)
	}
	yaw, _ := src.Rotation()
	p.Run(func(p *player.Player) {
		if d := p.Dimension(); d != nil {
			p.Host().Summon(d, typ, pos, yaw, "")
		}
	})
	out.Success("commands.summon.success")
}

// summonEventOverload is /summon <entityType> <spawnPos> <yRot> <xRot> <spawnEvent>.
type summonEventOverload struct {
	EntityType command.EntityType `cmd:"entityType"`
	SpawnPos   command.Position   `cmd:"spawnPos"`
	YRot       float32            `cmd:"yRot"`
	XRot       float32            `cmd:"xRot"`
	SpawnEvent string             `cmd:"spawnEvent"`
}

// Run adds the mob facing yRot and runs the spawn event; xRot is not kept, as mobs
// spawn level.
func (c summonEventOverload) Run(src command.Source, out *command.Output) {
	p, ok := player.SourcePlayer(src)
	if !ok {
		out.Fail("commands.generic.noTargetMatch")
		return
	}
	typ := string(c.EntityType)
	if !strings.Contains(typ, ":") {
		typ = "minecraft:" + typ
	}
	if !p.Host().CanSummon(typ) {
		out.Fail("commands.summon.failed")
		return
	}
	pos, yaw, event := c.SpawnPos.Resolve(src), c.YRot, c.SpawnEvent
	p.Run(func(p *player.Player) {
		if d := p.Dimension(); d != nil {
			p.Host().Summon(d, typ, pos, yaw, event)
		}
	})
	out.Success("commands.summon.success")
}
