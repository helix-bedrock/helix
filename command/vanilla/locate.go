package vanilla

import (
	"errors"
	"math"
	"strconv"
	"strings"

	"github.com/helix-bedrock/helix-data/commandenum"
	"github.com/helix-bedrock/helix-data/commandname"
	"github.com/helix-bedrock/helix-data/identifier"
	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix-data/structurename"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// BDS 1.26.70's /locate: locate structure <structure> [useNewChunksOnly] and locate biome
// <biome>, for game directors. The structure is searched for in the source's dimension
// with the generator's own placement, so the spot is where the structure is built; one
// another dimension holds is not found there, with the same message as none at all (as
// in BDS). The distance is horizontal, cut to a whole number. BDS's poi form (villager job
// sites and other points of interest) is not built yet.

var locateSpec = command.Spec{
	Name: commandname.Locate, Permission: command.GameDirectors,
	Overloads: []command.Runnable{locateStructure{}, locateBiome{}},
}

// LocateStructures are the names of /locate structure, in BDS's order.
func LocateStructures() []string { return command.EnumWords(commandenum.StructureFeature) }

// locateAliases are the structures by the old one-word names BDS still takes.
var locateAliases = map[string]string{
	"endcity": structurename.EndCity, "ruinedportal": structurename.RuinedPortal, "buriedtreasure": structurename.BuriedTreasure,
	"pillageroutpost": structurename.PillagerOutpost, "bastionremnant": structurename.BastionRemnant, "ancientcity": structurename.AncientCity,
}

// LocateStructureName is the structure name a typed word means, with its namespace
// (village and minecraft:village are minecraft:village; old names such as endcity are
// taken too); false for a word that is no structure.
func LocateStructureName(word string) (string, bool) {
	name := identifier.Full(strings.ToLower(word))
	if now, ok := locateAliases[identifier.Short(name)]; ok {
		name = now
	}
	for _, n := range LocateStructures() {
		if n == name {
			return name, true
		}
	}
	return "", false
}

// structureFeature is BDS's StructureFeature list, a soft enum: any word is read, and the
// list only suggests.
type structureFeature string

// Type is the list's name in BDS.
func (structureFeature) Type() string { return commandenum.StructureFeature }

// Dynamic makes the list a soft enum, as BDS sends it.
func (structureFeature) Dynamic() {}

// locateStructureWord is BDS's LocateSubcommandStructure list, the one word "structure".
type locateStructureWord string

// Type is the list's name in BDS.
func (locateStructureWord) Type() string { return commandenum.LocateSubcommandStructure }

// locateBiomeWord is BDS's LocateSubcommandBiome list, the one word "biome".
type locateBiomeWord string

// Type is the list's name in BDS.
func (locateBiomeWord) Type() string { return commandenum.LocateSubcommandBiome }

// locateStructure is /locate structure <structure> [useNewChunksOnly].
type locateStructure struct {
	// Subcommand is the word "structure".
	Subcommand locateStructureWord `cmd:"subcommand"`
	// Structure is the structure's name, with or without its namespace.
	Structure structureFeature `cmd:"structure"`
	// UseNewChunksOnly skips structures in chunks the world has saved already.
	UseNewChunksOnly command.Optional[bool] `cmd:"useNewChunksOnly"`
}

// locateBiome is /locate biome <biome>.
type locateBiome struct {
	// Subcommand is the word "biome".
	Subcommand locateBiomeWord `cmd:"subcommand"`
	// Biome is the biome's namespaced name.
	Biome command.Biome `cmd:"biome"`
}

// locateOrigin is the block column the search starts from: the source's position, floored.
func locateOrigin(src command.Source) (x, y, z int32) {
	p := src.Position()
	return int32(math.Floor(float64(p[0]))), int32(math.Floor(float64(p[1]))), int32(math.Floor(float64(p[2])))
}

// locateDistance is BDS's distance in /locate's answers: horizontal, cut to a whole number.
func locateDistance(x0, z0, x1, z1 int32) string {
	dx, dz := float64(x1-x0), float64(z1-z0)
	return strconv.Itoa(int(math.Sqrt(dx*dx + dz*dz)))
}

// Run finds the structure. The search generates terrain and runs on the command's
// goroutine, as BDS runs it on its main thread.
func (c locateStructure) Run(src command.Source, out *command.Output) {
	dim := player.SourceDimension(src)
	if dim == nil {
		out.Fail(messagekey.CommandsLocateStructureFailNoplayer)
		return
	}
	name, ok := LocateStructureName(string(c.Structure))
	if !ok {
		out.Fail(messagekey.CommandsLocateStructureFailNostructurefound)
		return
	}
	x, _, z := locateOrigin(src)
	var skip func(cx, cz int32) bool
	if c.UseNewChunksOnly.Set && c.UseNewChunksOnly.Value {
		skip = func(cx, cz int32) bool { return ChunkSaved(dim, cx, cz) }
	}
	ls, ok := dim.LocateStructure(name, x, z, skip)
	if !ok {
		out.Fail(messagekey.CommandsLocateStructureFailNostructurefound)
		return
	}
	out.Success(messagekey.CommandsLocateStructureSuccess, name, strconv.Itoa(ls.Pos[0]), strconv.Itoa(ls.Pos[2]),
		locateDistance(x, z, int32(ls.Pos[0]), int32(ls.Pos[2]))) //nolint:gosec // block coordinates fit
}

// ChunkSaved reports whether the world has saved the chunk at chunk coordinates (cx, cz)
// of a dimension: one /locate structure ... true skips.
func ChunkSaved(dim *world.Dimension, cx, cz int32) bool {
	_, err := dim.Store().LoadColumn(mcdb.ChunkPos{cx, cz}, dim.ID())
	return err == nil || !errors.Is(err, mcdb.ErrNotFound)
}

// Run finds the biome.
func (c locateBiome) Run(src command.Source, out *command.Output) {
	dim := player.SourceDimension(src)
	h, ok := player.SourceHost(src)
	if dim == nil || !ok {
		return
	}
	b, ok := h.Registry().Biomes.ByName(string(c.Biome))
	if !ok {
		out.Fail(messagekey.CommandsLocateBiomeFail, string(c.Biome))
		return
	}
	x, y, z := locateOrigin(src)
	pos, ok := dim.LocateBiome(uint32(b.ID), cube.Pos{int(x), int(y), int(z)}) //nolint:gosec // biome IDs are not negative once frozen
	if !ok {
		out.Fail(messagekey.CommandsLocateBiomeFail, b.Name)
		return
	}
	out.Success(messagekey.CommandsLocateBiomeSuccess, b.Name, strconv.Itoa(pos[0]), strconv.Itoa(pos[1]), strconv.Itoa(pos[2]),
		locateDistance(x, z, int32(pos[0]), int32(pos[2]))) //nolint:gosec // block coordinates fit
}
