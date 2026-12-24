package vanilla

import (
	"fmt"
	"math"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/commandenum"
	"github.com/helix-bedrock/helix-data/commandname"
	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// BDS 1.26.60's /teleport, alias /tp (TeleportCommand: setup, execute),
// with its ten overloads in BDS's order. A position destination is read from
// the command's source, ~ rotations from each victim's own. Not built yet: the
// safe-teleport half of checkForBlocks (commands.tp.safeTeleportFail) and commands.tp.far;
// its loaded half (commands.tp.outOfWorld) is in tpLoaded. Helix always
// puts a player at the given position after a dimension change, which is what
// forceProvidedPositionOnDimensionChange asks for.

var teleport = command.Spec{
	Name: commandname.Teleport, Permission: command.GameDirectors,
	Overloads: []command.Runnable{
		tpToPosition{}, tpToPositionRotated{}, tpToPositionFacingPosition{}, tpToPositionFacingEntity{},
		tpVictimToPositionRotated{}, tpVictimToPosition{}, tpVictimToPositionFacingPosition{},
		tpVictimToPositionFacingEntity{}, tpToEntity{}, tpVictimToEntity{},
	},
}

// teleportFacing is BDS's TeleportFacing enum, the one word "facing".
type teleportFacing string

// Type is the enum's name in BDS.
func (teleportFacing) Type() string { return commandenum.TeleportFacing }

// tpToPosition is /tp <destination: x y z> [checkForBlocks] [force...].
type tpToPosition struct {
	Destination                            command.Position
	CheckForBlocks                         command.Optional[bool]
	ForceProvidedPositionOnDimensionChange command.Optional[bool]
}

// Run moves the runner.
func (c tpToPosition) Run(src command.Source, out *command.Output) {
	tpPosition(src, out, nil, c.Destination, keepRotation, c.CheckForBlocks.Value)
}

// tpToPositionRotated is /tp <destination> [yRot] [xRot] ....
type tpToPositionRotated struct {
	Destination                            command.Position
	YRot                                   command.Optional[command.RelativeFloat]
	XRot                                   command.Optional[command.RelativeFloat]
	CheckForBlocks                         command.Optional[bool]
	ForceProvidedPositionOnDimensionChange command.Optional[bool]
}

// Run moves and turns the runner.
func (c tpToPositionRotated) Run(src command.Source, out *command.Output) {
	tpPosition(src, out, nil, c.Destination, rotated(c.YRot, c.XRot), c.CheckForBlocks.Value)
}

// tpToPositionFacingPosition is /tp <destination> facing <lookAtPosition> ....
type tpToPositionFacingPosition struct {
	Destination                            command.Position
	Facing                                 teleportFacing
	LookAtPosition                         command.Position
	CheckForBlocks                         command.Optional[bool]
	ForceProvidedPositionOnDimensionChange command.Optional[bool]
}

// Run moves the runner, looking at a point.
func (c tpToPositionFacingPosition) Run(src command.Source, out *command.Output) {
	tpPosition(src, out, nil, c.Destination, facingPoint(c.LookAtPosition.Resolve(src)), c.CheckForBlocks.Value)
}

// tpToPositionFacingEntity is /tp <destination> facing <lookAtEntity> ....
type tpToPositionFacingEntity struct {
	Destination                            command.Position
	Facing                                 teleportFacing
	LookAtEntity                           command.Targets
	CheckForBlocks                         command.Optional[bool]
	ForceProvidedPositionOnDimensionChange command.Optional[bool]
}

// Run moves the runner, looking at an entity.
func (c tpToPositionFacingEntity) Run(src command.Source, out *command.Output) {
	if at, ok := lookTarget(out, c.LookAtEntity); ok {
		tpPosition(src, out, nil, c.Destination, facingPoint(at), c.CheckForBlocks.Value)
	}
}

// tpVictimToPositionRotated is /tp <victim> <destination> [yRot] [xRot] ....
type tpVictimToPositionRotated struct {
	Victim                                 command.Targets
	Destination                            command.Position
	YRot                                   command.Optional[command.RelativeFloat]
	XRot                                   command.Optional[command.RelativeFloat]
	CheckForBlocks                         command.Optional[bool]
	ForceProvidedPositionOnDimensionChange command.Optional[bool]
}

// Run moves and turns the victims.
func (c tpVictimToPositionRotated) Run(src command.Source, out *command.Output) {
	tpPosition(src, out, c.Victim.List, c.Destination, rotated(c.YRot, c.XRot), c.CheckForBlocks.Value)
}

// tpVictimToPosition is /tp <victim> <destination> ....
type tpVictimToPosition struct {
	Victim                                 command.Targets
	Destination                            command.Position
	CheckForBlocks                         command.Optional[bool]
	ForceProvidedPositionOnDimensionChange command.Optional[bool]
}

// Run moves the victims.
func (c tpVictimToPosition) Run(src command.Source, out *command.Output) {
	tpPosition(src, out, c.Victim.List, c.Destination, keepRotation, c.CheckForBlocks.Value)
}

// tpVictimToPositionFacingPosition is /tp <victim> <destination> facing <lookAtPosition> ....
type tpVictimToPositionFacingPosition struct {
	Victim                                 command.Targets
	Destination                            command.Position
	Facing                                 teleportFacing
	LookAtPosition                         command.Position
	CheckForBlocks                         command.Optional[bool]
	ForceProvidedPositionOnDimensionChange command.Optional[bool]
}

// Run moves the victims, looking at a point.
func (c tpVictimToPositionFacingPosition) Run(src command.Source, out *command.Output) {
	tpPosition(src, out, c.Victim.List, c.Destination, facingPoint(c.LookAtPosition.Resolve(src)), c.CheckForBlocks.Value)
}

// tpVictimToPositionFacingEntity is /tp <victim> <destination> facing <lookAtEntity> ....
type tpVictimToPositionFacingEntity struct {
	Victim                                 command.Targets
	Destination                            command.Position
	Facing                                 teleportFacing
	LookAtEntity                           command.Targets
	CheckForBlocks                         command.Optional[bool]
	ForceProvidedPositionOnDimensionChange command.Optional[bool]
}

// Run moves the victims, looking at an entity.
func (c tpVictimToPositionFacingEntity) Run(src command.Source, out *command.Output) {
	if at, ok := lookTarget(out, c.LookAtEntity); ok {
		tpPosition(src, out, c.Victim.List, c.Destination, facingPoint(at), c.CheckForBlocks.Value)
	}
}

// tpToEntity is /tp <destination: target>, with no other arguments in BDS.
type tpToEntity struct {
	Destination command.Targets
}

// Run moves the runner to the entity.
func (c tpToEntity) Run(src command.Source, out *command.Output) {
	tpEntity(src, out, nil, c.Destination)
}

// tpVictimToEntity is /tp <victim> <destination: target> ....
type tpVictimToEntity struct {
	Victim                                 command.Targets
	Destination                            command.Targets
	CheckForBlocks                         command.Optional[bool]
	ForceProvidedPositionOnDimensionChange command.Optional[bool]
}

// Run moves the victims to the entity.
func (c tpVictimToEntity) Run(src command.Source, out *command.Output) {
	tpEntity(src, out, c.Victim.List, c.Destination)
}

// facingRule is the rotation a victim gets from its own and where its eyes are where it
// lands.
type facingRule func(own world.Rotation, eyes mgl32.Vec3) world.Rotation

// keepRotation leaves the victim facing as it was.
func keepRotation(own world.Rotation, _ mgl32.Vec3) world.Rotation { return own }

// rotated is yRot and xRot, each kept when left out and ~ from the victim's own.
func rotated(yRot, xRot command.Optional[command.RelativeFloat]) facingRule {
	return func(own world.Rotation, _ mgl32.Vec3) world.Rotation {
		r := own
		if yRot.Set {
			r.Yaw = yRot.Value.Resolve(own.Yaw)
			r.HeadYaw = r.Yaw
		}
		if xRot.Set {
			r.Pitch = xRot.Value.Resolve(own.Pitch)
		}
		return r
	}
}

// facingPoint turns the victim's eyes at its landing place towards a point.
func facingPoint(at mgl32.Vec3) facingRule {
	return func(_ world.Rotation, eyes mgl32.Vec3) world.Rotation {
		d := at.Sub(eyes)
		yaw := float32(math.Atan2(float64(-d[0]), float64(d[2])) * 180 / math.Pi)
		pitch := float32(-math.Atan2(float64(d[1]), math.Hypot(float64(d[0]), float64(d[2]))) * 180 / math.Pi)
		return world.Rotation{Yaw: yaw, HeadYaw: yaw, Pitch: pitch}
	}
}

// lookTarget is the eyes of the one entity a facing overload looks at.
func lookTarget(out *command.Output, t command.Targets) (mgl32.Vec3, bool) {
	if len(t.List) != 1 {
		out.Fail(messagekey.CommandsGenericTooManyTargets)
		return mgl32.Vec3{}, false
	}
	feet, _, _, ok := player.TargetPosition(t.List[0])
	if !ok {
		out.Fail(command.KeyNoTarget)
		return mgl32.Vec3{}, false
	}
	return feet.Add(mgl32.Vec3{0, player.TargetEyeHeight(t.List[0]), 0}), true
}

// victimsOf are the players and entities to move: those named, or the one running the command.
func victimsOf(src command.Source, out *command.Output, list []command.Target) []command.Target {
	if list == nil {
		if p, ok := player.SourcePlayer(src); ok {
			return []command.Target{p}
		}
		if c, ok := src.(*player.ContextSource); ok && c.Executor() != nil {
			return []command.Target{c.Executor()}
		}
	}
	if len(list) == 0 {
		out.Fail(command.KeyNoTarget)
	}
	return list
}

// tpPosition moves the victims to a position: in the dimension an /execute context runs in
// (/execute in the_end run tp ~ ~ ~), else in their own dimensions.
func tpPosition(src command.Source, out *command.Output, list []command.Target, dest command.Position, face facingRule, check bool) {
	victims := victimsOf(src, out, list)
	h, ok := player.SourceHost(src)
	if len(victims) == 0 || !ok {
		return
	}
	var dim *world.Dimension
	if c, ok := src.(*player.ContextSource); ok {
		dim = c.Dimension()
	}
	feet := dest.Resolve(src)
	for i, v := range feet {
		feet[i] = mgl32.Clamp(v, -command.MaxCoord, command.MaxCoord)
	}
	if check && !tpLoaded(src, world.BlockAt(feet)) {
		out.Fail(messagekey.CommandsTpOutOfWorld)
		return
	}
	names := targetNames(victims)
	at := []string{fmt.Sprintf("%.2f", feet[0]), fmt.Sprintf("%.2f", feet[1]), fmt.Sprintf("%.2f", feet[2])}
	for _, v := range victims {
		moveVictim(h, v, dim, feet, face, strings.Join(at, ", "))
		out.Succeed()
	}
	out.Also(messagekey.CommandsTpSuccessCoordinates, append([]string{names}, at...)...)
}

// tpLoaded reports whether checkForBlocks lets a teleport go to the block at pos: BDS asks
// for a command area there, loaded and ticked this tick or the last. A destination another
// region owns is held by something there and counts as loaded.
func tpLoaded(src command.Source, pos cube.Pos) bool {
	r := player.SourceRegion(src)
	if r == nil || r.Dimension() != player.SourceDimension(src) {
		return false
	}
	chunk := mcdb.ChunkPos{int32(pos[0] >> 4), int32(pos[2] >> 4)} //nolint:gosec // block X and Z fit int32 chunks
	if id := r.Dimension().RegionIDAt(chunk); id != 0 && id != r.ID() {
		return true
	}
	return inArea(src, pos)
}

// tpEntity moves the victims to one entity, into its dimension if it is in another.
func tpEntity(src command.Source, out *command.Output, list []command.Target, dest command.Targets) {
	if len(dest.List) != 1 {
		out.Fail(messagekey.CommandsGenericTooManyTargets)
		return
	}
	to := dest.List[0]
	feet, _, dim, ok := player.TargetPosition(to)
	if !ok {
		out.Fail(command.KeyNoTarget)
		return
	}
	victims := victimsOf(src, out, list)
	h, ok := player.SourceHost(src)
	if len(victims) == 0 || !ok {
		return
	}
	names, toName := targetNames(victims), to.Name()
	for _, v := range victims {
		moveVictim(h, v, dim, feet, keepRotation, toName)
		out.Succeed()
	}
	out.Success(messagekey.CommandsTpSuccess, names, toName)
}

// moveVictim teleports a player, on its own region, who is told of the place by its name, or an
// entity, at once. Runs: the source's region.
func moveVictim(h *player.Host, t command.Target, dim *world.Dimension, feet mgl32.Vec3, face facingRule, name string) {
	switch v := t.(type) {
	case *player.Player:
		v.Run(func(p *player.Player) {
			own := world.Rotation{}
			if e := p.Entity(); e != nil {
				own = e.Rotation()
			}
			if p.Teleport(dim, feet, face(own, feet.Add(mgl32.Vec3{0, p.EyeHeight(), 0}))) {
				p.Dimension().CheckEntityChunks()
			}
			p.TellTeleported(name)
		})
	case player.EntityTarget:
		if v.Teleport(h, dim, feet, face(v.Rotation(), feet.Add(mgl32.Vec3{0, player.TargetEyeHeight(v), 0}))) {
			v.Dimension().CheckEntityChunks()
		}
	}
}
