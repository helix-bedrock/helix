package vanilla

import (
	"errors"
	"math/rand/v2"
	"strconv"
	"strings"

	"github.com/helix-bedrock/helix-data/commandenum"
	"github.com/helix-bedrock/helix-data/commandname"
	"github.com/helix-bedrock/helix-data/commandword"
	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/game/structure"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// BDS 1.26.70's /structure save, load and delete, with its overloads, defaults and messages
// (read from the running server's help and checked on it). A name without a namespace is in
// mystructure. Save keeps the structure in memory unless saveMode is disk; load places it with
// its lowest corner at <to>, mirrored first, then turned.

var structureSpec = command.Spec{
	Name: commandname.Structure, Permission: command.GameDirectors,
	Overloads: []command.Runnable{
		structureSaveFull{}, structureSaveMode{},
		structureLoad{}, structureLoadWater{}, structureLoadAnimated{}, structureLoadAnimatedWater{},
		structureDelete{},
	},
}

// structureSaveFull is /structure save <name> <from> <to> [includeEntities] [saveMode]
// [includeBlocks].
type structureSaveFull struct {
	Save            command.Literal                   `cmd:"save"`
	Name            string                            `cmd:"name"`
	From            command.BlockPosition             `cmd:"from"`
	To              command.BlockPosition             `cmd:"to"`
	IncludeEntities command.Optional[bool]            `cmd:"includeEntities"`
	SaveMode        command.Optional[structureSaveTo] `cmd:"saveMode"`
	IncludeBlocks   command.Optional[bool]            `cmd:"includeBlocks"`
}

// structureSaveMode is /structure save <name> <from> <to> [saveMode].
type structureSaveMode struct {
	Save     command.Literal                   `cmd:"save"`
	Name     string                            `cmd:"name"`
	From     command.BlockPosition             `cmd:"from"`
	To       command.BlockPosition             `cmd:"to"`
	SaveMode command.Optional[structureSaveTo] `cmd:"saveMode"`
}

// structureLoad is /structure load <name> <to> [rotation] [mirror] [includeEntities]
// [includeBlocks] [integrity] [seed].
type structureLoad struct {
	Load            command.Literal                     `cmd:"load"`
	Name            string                              `cmd:"name"`
	To              command.BlockPosition               `cmd:"to"`
	Rotation        command.Optional[structureRotation] `cmd:"rotation"`
	Mirror          command.Optional[structureMirror]   `cmd:"mirror"`
	IncludeEntities command.Optional[bool]              `cmd:"includeEntities"`
	IncludeBlocks   command.Optional[bool]              `cmd:"includeBlocks"`
	Integrity       command.Optional[float32]           `cmd:"integrity"`
	Seed            command.Optional[string]            `cmd:"seed"`
}

// structureLoadWater is structureLoad with [waterlogged] before integrity.
type structureLoadWater struct {
	Load            command.Literal                     `cmd:"load"`
	Name            string                              `cmd:"name"`
	To              command.BlockPosition               `cmd:"to"`
	Rotation        command.Optional[structureRotation] `cmd:"rotation"`
	Mirror          command.Optional[structureMirror]   `cmd:"mirror"`
	IncludeEntities command.Optional[bool]              `cmd:"includeEntities"`
	IncludeBlocks   command.Optional[bool]              `cmd:"includeBlocks"`
	Waterlogged     command.Optional[bool]              `cmd:"waterlogged"`
	Integrity       command.Optional[float32]           `cmd:"integrity"`
	Seed            command.Optional[string]            `cmd:"seed"`
}

// structureLoadAnimated is /structure load <name> <to> [rotation] [mirror] [animationMode]
// [animationSeconds] [includeEntities] [includeBlocks] [integrity] [seed].
type structureLoadAnimated struct {
	Load             command.Literal                      `cmd:"load"`
	Name             string                               `cmd:"name"`
	To               command.BlockPosition                `cmd:"to"`
	Rotation         command.Optional[structureRotation]  `cmd:"rotation"`
	Mirror           command.Optional[structureMirror]    `cmd:"mirror"`
	AnimationMode    command.Optional[structureAnimation] `cmd:"animationMode"`
	AnimationSeconds command.Optional[float32]            `cmd:"animationSeconds"`
	IncludeEntities  command.Optional[bool]               `cmd:"includeEntities"`
	IncludeBlocks    command.Optional[bool]               `cmd:"includeBlocks"`
	Integrity        command.Optional[float32]            `cmd:"integrity"`
	Seed             command.Optional[string]             `cmd:"seed"`
}

// structureLoadAnimatedWater is structureLoadAnimated with [waterlogged] before integrity.
type structureLoadAnimatedWater struct {
	Load             command.Literal                      `cmd:"load"`
	Name             string                               `cmd:"name"`
	To               command.BlockPosition                `cmd:"to"`
	Rotation         command.Optional[structureRotation]  `cmd:"rotation"`
	Mirror           command.Optional[structureMirror]    `cmd:"mirror"`
	AnimationMode    command.Optional[structureAnimation] `cmd:"animationMode"`
	AnimationSeconds command.Optional[float32]            `cmd:"animationSeconds"`
	IncludeEntities  command.Optional[bool]               `cmd:"includeEntities"`
	IncludeBlocks    command.Optional[bool]               `cmd:"includeBlocks"`
	Waterlogged      command.Optional[bool]               `cmd:"waterlogged"`
	Integrity        command.Optional[float32]            `cmd:"integrity"`
	Seed             command.Optional[string]             `cmd:"seed"`
}

// structureDelete is /structure delete <name>.
type structureDelete struct {
	Delete command.Literal `cmd:"delete"`
	Name   string          `cmd:"name"`
}

// structureSaveTo is where a save goes: memory only, or the world too.
type structureSaveTo string

// Type is the list's name, as BDS's.
func (structureSaveTo) Type() string { return commandenum.StructureSaveMode }

// Options are memory and disk.
func (structureSaveTo) Options(command.Source) []string {
	return []string{commandword.Memory, commandword.Disk}
}

// structureRotation is a quarter-turn count by name.
type structureRotation string

// Type is the list's name, as BDS's.
func (structureRotation) Type() string { return commandenum.Rotation }

// structureRotations are the rotation names, by quarter turns.
var structureRotations = [...]string{commandword.N0Degrees, commandword.N90Degrees, commandword.N180Degrees, commandword.N270Degrees}

// structureMirror is a mirror by name.
type structureMirror string

// Type is the list's name, as BDS's.
func (structureMirror) Type() string { return commandenum.Mirror }

// structureMirrors are the mirror names, by protocol.StructureMirror value.
var structureMirrors = [...]string{commandword.None, commandword.X, commandword.Z, commandword.Xz}

// Options are the four mirrors.
func (structureMirror) Options(command.Source) []string { return structureMirrors[:] }

// structureAnimation is an animation mode by name.
type structureAnimation string

// Type is the list's name, as BDS's.
func (structureAnimation) Type() string { return commandenum.StructureAnimationMode }

// structureAnimations are the animation names, by protocol animation mode minus one.
var structureAnimations = [...]string{commandword.LayerByLayer, commandword.BlockByBlock}

// Options are the two animations.
func (structureAnimation) Options(command.Source) []string { return structureAnimations[:] }

// indexOf is where s is in names, 0 if it is not.
func indexOf(names []string, s string) uint8 {
	for i, n := range names {
		if n == s {
			return uint8(i) //nolint:gosec // the lists are short
		}
	}
	return 0
}

// validStructureName reports whether BDS takes a name: "name" or "namespace:name", neither
// part empty.
func validStructureName(name string) bool {
	ns, short, has := strings.Cut(name, ":")
	if !has {
		return name != ""
	}
	return ns != "" && short != "" && !strings.Contains(short, ":")
}

// Run saves with every flag.
func (c structureSaveFull) Run(src command.Source, out *command.Output) {
	runStructureSave(src, out, c.Name, c.From, c.To, structureSaveArgs{
		entities: !c.IncludeEntities.Set || c.IncludeEntities.Value,
		blocks:   !c.IncludeBlocks.Set || c.IncludeBlocks.Value,
		disk:     c.SaveMode.Set && c.SaveMode.Value == commandword.Disk,
	})
}

// Run saves blocks and entities.
func (c structureSaveMode) Run(src command.Source, out *command.Output) {
	runStructureSave(src, out, c.Name, c.From, c.To, structureSaveArgs{
		entities: true, blocks: true, disk: c.SaveMode.Set && c.SaveMode.Value == commandword.Disk,
	})
}

// structureSaveArgs are a save's flags.
type structureSaveArgs struct {
	entities, blocks, disk bool
}

// runStructureSave checks and runs a save, with BDS's messages.
func runStructureSave(src command.Source, out *command.Output, name string, from, to command.BlockPosition, a structureSaveArgs) {
	p, ok := player.SourcePlayer(src)
	if !ok || p.State().Region == nil {
		out.Fail(command.KeyNoTarget)
		return
	}
	r := p.State().Region
	if !validStructureName(name) {
		out.Fail(messagekey.CommandsStructureInvalidName)
		return
	}
	if !a.entities && !a.blocks {
		out.Fail(messagekey.CommandsStructureEmptySave)
		return
	}
	f, t := from.Resolve(src), to.Resolve(src)
	lo := cube.Pos{min(f[0], t[0]), min(f[1], t[1]), min(f[2], t[2])}
	hi := cube.Pos{max(f[0], t[0]), max(f[1], t[1]), max(f[2], t[2])}
	size := [3]int32{int32(hi[0] - lo[0] + 1), int32(hi[1] - lo[1] + 1), int32(hi[2] - lo[2] + 1)} //nolint:gosec // checked below
	rg := r.Dimension().Range()
	switch {
	case lo[1] < rg[0]:
		out.Fail(messagekey.CommandsStructureYTooLow, strconv.Itoa(rg[0]-1))
		return
	case hi[1] > rg[1]:
		out.Fail(messagekey.CommandsStructureYTooHigh, strconv.Itoa(rg[1]))
		return
	}
	full := mcdb.StructureName(name)
	host := p.Host()
	// The area is asked for once the size is known to fit; a box too big answers that instead.
	if limit := host.StructureLimits().MaxSize; limit <= 0 || size[0] <= limit && size[2] <= limit {
		if s, ok := spaceOf(src); !ok || !s.loaded(box{lo, hi}) {
			out.Fail(messagekey.CommandsGenericOutOfWorld)
			return
		}
	}
	var result error
	host.SaveStructureFrom(r, full, lo, size, player.StructureSave{IncludeEntities: a.entities, IncludeBlocks: a.blocks, Disk: a.disk}, func(err error) {
		result = err
	})
	switch {
	case errors.Is(result, player.ErrStructureTooBig):
		limit := host.StructureLimits().MaxSize
		out.Fail(messagekey.CommandsStructureSizeTooBig, itoa32(limit), strconv.Itoa(rg.Height()+1), itoa32(limit),
			itoa32(size[0]), itoa32(size[1]), itoa32(size[2]))
	case errors.Is(result, player.ErrStructureSize):
		out.Fail(messagekey.CommandsStructureSizeTooSmall, "1", "1", "1", itoa32(size[0]), itoa32(size[1]), itoa32(size[2]))
	case result != nil:
		out.Fail(messagekey.CommandsStructureError)
	default:
		out.Success(messagekey.CommandsStructureSaveSuccess, full)
	}
}

// itoa32 is an int32 in decimal.
func itoa32(v int32) string { return strconv.Itoa(int(v)) }

// structureLoadArgs are a load's arguments, as typed or their defaults.
type structureLoadArgs struct {
	name             string
	to               command.BlockPosition
	rotation         command.Optional[structureRotation]
	mirror           command.Optional[structureMirror]
	animation        command.Optional[structureAnimation]
	seconds          command.Optional[float32]
	entities, blocks command.Optional[bool]
	waterlogged      command.Optional[bool]
	integrity        command.Optional[float32]
	seed             command.Optional[string]
}

// Run loads without animation.
func (c structureLoad) Run(src command.Source, out *command.Output) {
	runStructureLoad(src, out, structureLoadArgs{
		name: c.Name, to: c.To, rotation: c.Rotation, mirror: c.Mirror,
		entities: c.IncludeEntities, blocks: c.IncludeBlocks, integrity: c.Integrity, seed: c.Seed,
	})
}

// Run loads without animation, with the waterlogged choice.
func (c structureLoadWater) Run(src command.Source, out *command.Output) {
	runStructureLoad(src, out, structureLoadArgs{
		name: c.Name, to: c.To, rotation: c.Rotation, mirror: c.Mirror,
		entities: c.IncludeEntities, blocks: c.IncludeBlocks, waterlogged: c.Waterlogged,
		integrity: c.Integrity, seed: c.Seed,
	})
}

// Run loads with an animation.
func (c structureLoadAnimated) Run(src command.Source, out *command.Output) {
	runStructureLoad(src, out, structureLoadArgs{
		name: c.Name, to: c.To, rotation: c.Rotation, mirror: c.Mirror, animation: c.AnimationMode,
		seconds: c.AnimationSeconds, entities: c.IncludeEntities, blocks: c.IncludeBlocks,
		integrity: c.Integrity, seed: c.Seed,
	})
}

// Run loads with an animation and the waterlogged choice.
func (c structureLoadAnimatedWater) Run(src command.Source, out *command.Output) {
	runStructureLoad(src, out, structureLoadArgs{
		name: c.Name, to: c.To, rotation: c.Rotation, mirror: c.Mirror, animation: c.AnimationMode,
		seconds: c.AnimationSeconds, entities: c.IncludeEntities, blocks: c.IncludeBlocks,
		waterlogged: c.Waterlogged, integrity: c.Integrity, seed: c.Seed,
	})
}

// runStructureLoad checks and runs a load, with BDS's messages.
func runStructureLoad(src command.Source, out *command.Output, a structureLoadArgs) {
	p, ok := player.SourcePlayer(src)
	if !ok || p.State().Region == nil {
		out.Fail(command.KeyNoTarget)
		return
	}
	r := p.State().Region
	if !validStructureName(a.name) {
		out.Fail(messagekey.CommandsStructureInvalidName)
		return
	}
	o := player.StructureLoad{
		Name:            a.name,
		IncludeEntities: !a.entities.Set || a.entities.Value,
		IncludeBlocks:   !a.blocks.Set || a.blocks.Value,
		Waterlogged:     a.waterlogged.Set && a.waterlogged.Value,
		Integrity:       100,
	}
	o.PlacedBy(p)
	if a.seconds.Set && a.seconds.Value < 0 {
		out.Fail(messagekey.CommandsStructureInvalidAnimationTime)
		return
	}
	if !o.IncludeEntities && !o.IncludeBlocks {
		out.Fail(messagekey.CommandsStructureEmptyLoad)
		return
	}
	if a.integrity.Set {
		if a.integrity.Value < 0 || a.integrity.Value > 100 {
			out.Fail(messagekey.CommandsStructureInvalidIntegrity)
			return
		}
		o.Integrity = a.integrity.Value
	}
	if a.rotation.Set {
		o.Rotation = indexOf(structureRotations[:], string(a.rotation.Value))
	}
	if a.mirror.Set {
		o.Mirror = indexOf(structureMirrors[:], string(a.mirror.Value))
	}
	if a.animation.Set && a.seconds.Set {
		o.AnimationMode = protocol.AnimationModeLayers + indexOf(structureAnimations[:], string(a.animation.Value))
		o.AnimationTicks = int32(a.seconds.Value * 20)
	}
	o.Seed = rand.Uint32() //nolint:gosec // integrity's pick, not a secret
	if a.seed.Set && a.seed.Value != "" {
		o.Seed = structure.Seed(a.seed.Value)
	}
	host := p.Host()
	t, err := host.Structure(a.name)
	if err != nil {
		out.Fail(messagekey.CommandsStructureNotFound, a.name)
		return
	}
	at := a.to.Resolve(src)
	to := cube.Pos{at[0], at[1], at[2]}
	rg := r.Dimension().Range()
	switch {
	case to[1] < rg[0]:
		out.Fail(messagekey.CommandsStructureYTooLow, strconv.Itoa(rg[0]-1))
		return
	case to[1]+int(t.Size[1])-1 > rg[1]:
		out.Fail(messagekey.CommandsStructureYTooHigh, strconv.Itoa(rg[1]-int(t.Size[1])+1))
		return
	}
	if host.LoadStructureAt(r, t, to, o) {
		out.Success(messagekey.CommandsStructureLoadQueued)
		return
	}
	out.Success(messagekey.CommandsStructureLoadSuccess, a.name)
}

// Run deletes a structure from memory and the world.
func (c structureDelete) Run(src command.Source, out *command.Output) {
	p, ok := player.SourcePlayer(src)
	if !ok {
		out.Fail(command.KeyNoTarget)
		return
	}
	if !validStructureName(c.Name) {
		out.Fail(messagekey.CommandsStructureInvalidName)
		return
	}
	full := mcdb.StructureName(c.Name)
	had, err := p.Host().DeleteStructure(full)
	switch {
	case err != nil:
		out.Fail(messagekey.CommandsStructureError)
	case !had:
		out.Fail(messagekey.CommandsStructureNotFound, full)
	default:
		out.Success(messagekey.CommandsStructureDeleteSuccess, full)
	}
}
