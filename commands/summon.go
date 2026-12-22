package commands

import (
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/player"
	"github.com/helix-bedrock/helix/world"
)

// BDS 1.26.60's /summon: summon <entityType> [spawnPos], and
// summon <entityType> <spawnPos> <yRot> <xRot> <spawnEvent>, which runs the event in place of
// minecraft:entity_spawned. The name tag and facing overloads come later. Only
// mobs with a definition the mob runtime runs, boats, minecarts (but the command block one)
// and the evoker's fang can be summoned.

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
	pos := src.Position()
	if c.SpawnPos.Set {
		pos = c.SpawnPos.Value.Resolve(src)
	}
	yaw, _ := src.Rotation()
	summonAt(src, out, string(c.EntityType), pos, yaw, "")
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
	summonAt(src, out, string(c.EntityType), c.SpawnPos.Resolve(src), c.YRot, c.SpawnEvent)
}

// summonAt adds the entity of type typ at pos in the source's dimension, on the runner's region.
func summonAt(src command.Source, out *command.Output, typ string, pos mgl32.Vec3, yaw float32, event string) {
	if !strings.Contains(typ, ":") {
		typ = "minecraft:" + typ
	}
	h, ok := player.SourceHost(src)
	d := player.SourceDimension(src)
	if !ok || d == nil || !h.CanSummon(typ) {
		out.Fail(keySummonFailed)
		return
	}
	add := func(_ command.Source, out *command.Output) {
		h.Summon(d, typ, pos, yaw, event)
		out.Success("commands.summon.success")
	}
	if player.SourceRegion(src) != nil {
		add(src, out)
	} else if !player.RunAtLoaded(src, out, world.BlockAt(pos), add) {
		out.Fail(keySummonFailed)
	}
}

// keySummonFailed is BDS's answer for a type it cannot make and a place that is not loaded.
const keySummonFailed = "commands.summon.failed"
