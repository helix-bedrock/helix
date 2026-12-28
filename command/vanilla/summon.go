package vanilla

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/commandname"
	"github.com/helix-bedrock/helix-data/identifier"
	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/mcdb"
)

// /summon as BDS 1.26.70 has it. Only mobs with a definition the mob runtime runs, boats,
// minecarts (but the command block one) and the evoker's fang can be summoned.

var summon = command.Spec{
	Name: commandname.Summon, Permission: command.GameDirectors,
	Overloads: []command.Runnable{
		summonRotated{}, summonNamed{}, summonFacingPosition{}, summonFacingEntity{},
	},
}

// summonOptions is what every form that turns the entity may end with. The event runs in place
// of minecraft:entity_spawned.
type summonOptions struct {
	SpawnEvent command.Optional[entityEvent] `cmd:"spawnEvent"`
	NameTag    command.Optional[string]      `cmd:"nameTag"`
}

// summonRotated is /summon <entityType> [spawnPos] [yRot] [xRot] [spawnEvent] [nameTag].
type summonRotated struct {
	EntityType command.EntityType                 `cmd:"entityType"`
	SpawnPos   command.Optional[command.Position] `cmd:"spawnPos"`
	YRot       command.Optional[command.RelativeFloat]
	XRot       command.Optional[command.RelativeFloat]
	Options    summonOptions `cmd:",inline"`
}

// Run adds the entity facing yRot; xRot is not kept, as entities appear level on BDS too.
func (c summonRotated) Run(src command.Source, out *command.Output) {
	summonAt(src, out, c.EntityType, spawnPlace(src, c.SpawnPos), rotated(c.YRot, c.XRot), c.Options)
}

// summonNamed is /summon <entityType> <nameTag> [spawnPos].
type summonNamed struct {
	EntityType command.EntityType `cmd:"entityType"`
	NameTag    string             `cmd:"nameTag"`
	SpawnPos   command.Optional[command.Position]
}

// Run adds the entity with a name tag.
func (c summonNamed) Run(src command.Source, out *command.Output) {
	summonAt(src, out, c.EntityType, spawnPlace(src, c.SpawnPos), keepRotation, summonOptions{NameTag: command.Optional[string]{Value: c.NameTag, Set: true}})
}

// summonFacingPosition is /summon <entityType> [spawnPos] facing <lookAtPosition> ....
type summonFacingPosition struct {
	EntityType     command.EntityType                 `cmd:"entityType"`
	SpawnPos       command.Optional[command.Position] `cmd:"spawnPos"`
	Facing         teleportFacing
	LookAtPosition command.Position
	Options        summonOptions `cmd:",inline"`
}

// Run adds the entity looking at a point.
func (c summonFacingPosition) Run(src command.Source, out *command.Output) {
	summonAt(src, out, c.EntityType, spawnPlace(src, c.SpawnPos), facingPoint(c.LookAtPosition.Resolve(src)), c.Options)
}

// summonFacingEntity is /summon <entityType> [spawnPos] facing <lookAtEntity> ....
type summonFacingEntity struct {
	EntityType   command.EntityType                 `cmd:"entityType"`
	SpawnPos     command.Optional[command.Position] `cmd:"spawnPos"`
	Facing       teleportFacing
	LookAtEntity command.TargetsOrNone
	Options      summonOptions `cmd:",inline"`
}

// Run adds the entity looking at another.
func (c summonFacingEntity) Run(src command.Source, out *command.Output) {
	summonAt(src, out, c.EntityType, spawnPlace(src, c.SpawnPos), facingTarget(out, c.LookAtEntity), c.Options)
}

// spawnPlace is the point given, or the runner's feet.
func spawnPlace(src command.Source, given command.Optional[command.Position]) mgl32.Vec3 {
	if !given.Set {
		return src.Position()
	}
	return given.Value.Resolve(src)
}

// facingTarget turns an entity towards the one target. None or several is told, but BDS summons
// all the same.
func facingTarget(out *command.Output, t command.TargetsOrNone) facingRule {
	if len(t.List) == 0 {
		out.Fail(command.KeyNoTarget)
		return keepRotation
	}
	if at, ok := lookTarget(out, command.Targets(t)); ok {
		return facingPoint(at)
	}
	return keepRotation
}

// summonAt adds an entity at pos in the source's dimension, on the runner's region, turned from
// the way the runner faces.
func summonAt(src command.Source, out *command.Output, entity command.EntityType, pos mgl32.Vec3, face facingRule, o summonOptions) {
	typ := identifier.Full(string(entity))
	yaw, pitch := src.Rotation()
	// The new entity's eye height is not known before it is made: its eyes are taken to be a
	// standing player's height above pos, as before.
	yaw = face(world.Rotation{Yaw: yaw, HeadYaw: yaw, Pitch: pitch}, pos.Add(mgl32.Vec3{0, player.StandEyeHeight, 0})).Yaw
	h, ok := player.SourceHost(src)
	d := player.SourceDimension(src)
	if !ok || d == nil || !h.CanSummon(typ) {
		out.Fail(keySummonFailed)
		return
	}
	add := func(src command.Source, out *command.Output) {
		if made := h.Summon(player.SourcePlace(src, d), typ, pos, yaw, string(o.SpawnEvent.Value), o.NameTag.Value); made {
			if p, ok := player.SourcePlayer(src); ok {
				p.Summoned(typ)
			}
		}
		out.Success(messagekey.CommandsSummonSuccess)
	}
	at := world.BlockAt(pos)
	if r := player.SourceRegion(src); r != nil {
		chunk := mcdb.ChunkPos{int32(at[0] >> 4), int32(at[2] >> 4)} //nolint:gosec // typed coordinates out of range name a chunk nobody holds
		if r.Dimension() == d && r.ChunkLoaded(chunk) || d.RunIfLoaded(chunk, func(*world.Region) {}) {
			add(src, out)
			return
		}
	} else if player.RunAtLoaded(src, out, at, add) {
		return
	}
	out.Fail(keySummonFailed)
}

// keySummonFailed is BDS's answer for a type it cannot make and a place that is not loaded.
const keySummonFailed = messagekey.CommandsSummonFailed
