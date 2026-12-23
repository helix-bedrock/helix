package vanilla

import (
	"errors"
	"math"
	"strconv"
	"strings"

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
	Name: "locate", Description: "commands.locate.description", Permission: command.GameDirectors,
	Overloads: []command.Runnable{locateStructure{}, locateBiome{}},
}

// LocateStructures are the names of /locate structure, in BDS's order: the values of its
// StructureFeature list.
var LocateStructures = []string{
	"minecraft:end_city", "minecraft:fortress", "minecraft:mineshaft", "minecraft:monument",
	"minecraft:stronghold", "minecraft:temple", "minecraft:village", "minecraft:mansion",
	"minecraft:shipwreck", "minecraft:buried_treasure", "minecraft:ruins",
	"minecraft:pillager_outpost", "minecraft:ruined_portal", "minecraft:bastion_remnant",
	"minecraft:ancient_city", "minecraft:trail_ruins", "minecraft:trial_chambers",
	"minecraft:abandoned_camp_birch_forest", "minecraft:abandoned_camp_bamboo_jungle",
	"minecraft:abandoned_camp_cherry_grove", "minecraft:abandoned_camp_dappled_forest",
	"minecraft:abandoned_camp_extreme_hills_plus_trees", "minecraft:abandoned_camp_flower_forest",
	"minecraft:abandoned_camp_pale_garden", "minecraft:abandoned_camp_swampland",
	"minecraft:abandoned_camp_birch_forest_mutated", "minecraft:abandoned_camp_cold_taiga",
	"minecraft:abandoned_camp_forest", "minecraft:abandoned_camp_jungle_edge",
	"minecraft:abandoned_camp_meadow", "minecraft:abandoned_camp_mega_taiga",
	"minecraft:abandoned_camp_mesa_plateau_stone", "minecraft:abandoned_camp_redwood_taiga_mutated",
	"minecraft:abandoned_camp_savanna", "minecraft:abandoned_camp_taiga",
}

// locateAliases are the old one-word names BDS still takes for a structure.
var locateAliases = map[string]string{
	"endcity": "end_city", "ruinedportal": "ruined_portal", "buriedtreasure": "buried_treasure",
	"pillageroutpost": "pillager_outpost", "bastionremnant": "bastion_remnant", "ancientcity": "ancient_city",
}

// LocateStructureName is the structure name a typed word means, with its namespace
// (village and minecraft:village are minecraft:village; old names such as endcity are
// taken too); false for a word that is no structure.
func LocateStructureName(word string) (string, bool) {
	w := strings.TrimPrefix(strings.ToLower(word), "minecraft:")
	if a, ok := locateAliases[w]; ok {
		w = a
	}
	name := "minecraft:" + w
	for _, n := range LocateStructures {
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
func (structureFeature) Type() string { return "StructureFeature" }

// Dynamic makes the list a soft enum, as BDS sends it.
func (structureFeature) Dynamic() {}

// Options are the structure names.
func (structureFeature) Options(command.Source) []string { return LocateStructures }

// locateStructureWord is BDS's LocateSubcommandStructure list, the one word "structure".
type locateStructureWord string

// Type is the list's name in BDS.
func (locateStructureWord) Type() string { return "LocateSubcommandStructure" }

// Options is the list's one word.
func (locateStructureWord) Options(command.Source) []string { return []string{"structure"} }

// locateBiomeWord is BDS's LocateSubcommandBiome list, the one word "biome".
type locateBiomeWord string

// Type is the list's name in BDS.
func (locateBiomeWord) Type() string { return "LocateSubcommandBiome" }

// Options is the list's one word.
func (locateBiomeWord) Options(command.Source) []string { return []string{"biome"} }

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
		out.Fail("commands.locate.structure.fail.noplayer")
		return
	}
	name, ok := LocateStructureName(string(c.Structure))
	if !ok {
		out.Fail("commands.locate.structure.fail.nostructurefound")
		return
	}
	x, _, z := locateOrigin(src)
	var skip func(cx, cz int32) bool
	if c.UseNewChunksOnly.Set && c.UseNewChunksOnly.Value {
		skip = func(cx, cz int32) bool { return ChunkSaved(dim, cx, cz) }
	}
	ls, ok := dim.LocateStructure(name, x, z, skip)
	if !ok {
		out.Fail("commands.locate.structure.fail.nostructurefound")
		return
	}
	out.Success("commands.locate.structure.success", name, strconv.Itoa(ls.Pos[0]), strconv.Itoa(ls.Pos[2]),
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
		out.Fail("commands.locate.biome.fail", string(c.Biome))
		return
	}
	x, y, z := locateOrigin(src)
	pos, ok := dim.LocateBiome(uint32(b.ID), cube.Pos{int(x), int(y), int(z)}) //nolint:gosec // biome IDs are not negative once frozen
	if !ok {
		out.Fail("commands.locate.biome.fail", b.Name)
		return
	}
	out.Success("commands.locate.biome.success", b.Name, strconv.Itoa(pos[0]), strconv.Itoa(pos[1]), strconv.Itoa(pos[2]),
		locateDistance(x, z, int32(pos[0]), int32(pos[2]))) //nolint:gosec // block coordinates fit
}
