package world

import (
	"encoding/json"
	"fmt"

	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// Generator makes the chunks a world has not saved yet.
type Generator interface {
	// Generate fills c, a new chunk of air at pos. It is called on worker
	// goroutines, many at once, so it must not keep state between calls
	// that is not safe for concurrent use.
	Generate(pos mcdb.ChunkPos, c *chunk.Chunk) error
}

// ColumnGenerator is a Generator that also makes block entities, such as the
// chests and beds of structures. The dimension calls GenerateColumn instead
// of Generate; the block entities are added to col.BlockEntities in their
// saved form, as if the chunk had been loaded.
type ColumnGenerator interface {
	Generator
	GenerateColumn(pos mcdb.ChunkPos, col *chunk.Column) error
}

// GeneratedMob is a mob generation placed in a chunk (a village's villagers, an
// outpost's pillagers), for the server to spawn on the chunk's first tick.
type GeneratedMob struct {
	// Identifier is the entity type, Event the spawn event that picks its
	// component groups (empty for the definition's own).
	Identifier, Event string
	// X, Y, Z are its feet, Yaw its facing in degrees.
	X, Y, Z float32
	Yaw     float32
	// Persistent marks a mob that never despawns, as BDS sets on every mob a
	// structure places.
	Persistent bool
	// Source names what placed it ("jigsaw" for village pieces, "structure",
	// SourceEndPillar).
	Source string
	// OneIn, when above 0, makes this only a possible spot, spawned by a 1 in
	// OneIn chance if the blocks there allow it (a mineshaft's chest carts).
	OneIn int32
	// LootTable is the loot table of a container entity, empty for none.
	LootTable string
	// Variant is the saved variant of the entity: a cushion's colour in dye
	// order (black 0 ... white 15); 0 for entities without one.
	Variant int32
	// Saved is the whole save of a mob the structure's template holds (a bastion's piglins),
	// its places and turn already the world's but its unique IDs the template's; nil for a mob
	// made new by its Event.
	Saved map[string]any
}

// SourceEndPillar is the Source of the End crystals the End generator stands on top of its
// obsidian pillars.
const SourceEndPillar = "end_spike"

// MobGenerator is a Generator whose chunks hold mobs. TakeMobs returns the
// mobs of the chunk at pos that GenerateColumn made, and forgets them, so each
// is handed out once. ok is false when it does not know them: it never made the
// chunk, or gave its mobs away already. It may be called from any goroutine.
type MobGenerator interface {
	TakeMobs(pos mcdb.ChunkPos) (mobs []GeneratedMob, ok bool)
}

// MobRestorer is a MobGenerator that can work out a chunk's mobs again. RestoreMobs returns
// the mobs of a chunk that TakeMobs no longer knows before its first tick: it was saved and the
// server stopped, or it was made twice at once, for its region and for a player's view, and the
// view dropped them. It is called on worker goroutines, many at once.
type MobRestorer interface {
	RestoreMobs(pos mcdb.ChunkPos) []GeneratedMob
}

// mobState is how far the world is with the generated mobs of a chunk that has not ticked yet.
type mobState uint8

const (
	// mobsWanted: nobody asked the generator for them yet.
	mobsWanted mobState = iota
	// mobsComing: a worker is working them out again.
	mobsComing
	// mobsHere: the chunk has them (Chunk.generated).
	mobsHere
)

// mobsReady reports whether c can tick as far as its generated mobs go. The first call for a
// chunk before its first tick takes them from the generator, or has a worker make them again
// when it no longer knows them; the chunk ticks once they are there. That waits for the first
// tick because it may mean generating the chunk again, which a chunk that is loaded and never
// ticks (edge.go) does not need.
func (r *Region) mobsReady(c *Chunk) bool {
	if c.col.Finalisation != chunk.FinalisationNeedsPopulation {
		return true
	}
	if c.mobs == mobsWanted {
		r.takeMobs(c)
	}
	return c.mobs == mobsHere
}

// takeMobs gives c the mobs its generator placed in it, now or once a worker made them again.
func (r *Region) takeMobs(c *Chunk) {
	d, pos := r.d, c.pos
	c.mobs = mobsHere
	g, ok := d.conf.Generator.(MobGenerator)
	if !ok {
		return
	}
	if c.generated, ok = g.TakeMobs(pos); ok {
		return
	}
	again, ok := g.(MobRestorer)
	if !ok {
		return
	}
	c.mobs = mobsComing
	d.pool.do(pos, prioNeeded, func() {
		defer d.sched.recovered(d.log)
		mobs := d.restoreMobs(again, pos)
		d.RunIfLoaded(pos, func(r *Region) {
			// Loaded again meanwhile, its own first tick asks for them.
			if r.chunks[pos] == c {
				c.generated, c.mobs = mobs, mobsHere
			}
		})
	})
}

// restoreMobs asks the generator for the mobs of a chunk that has not had its first
// tick, recovering a panic in it so one bad chunk does not keep the chunk from ticking.
func (d *Dimension) restoreMobs(g MobRestorer, pos mcdb.ChunkPos) (mobs []GeneratedMob) {
	defer func() {
		if r := recover(); r != nil {
			d.log.Error("restore chunk mobs", "pos", pos, "panic", r)
		}
	}()
	return g.RestoreMobs(pos)
}

// GeneratedMobs takes the mobs the dimension's generator placed in the chunk at pos, which is on
// its first tick; nil at any other time and once taken. Runs: owner of the chunk.
func (r *Region) GeneratedMobs(pos mcdb.ChunkPos) []GeneratedMob {
	c, ok := r.chunks[pos]
	if !ok {
		return nil
	}
	mobs := c.generated
	c.generated = nil
	return mobs
}

// dropMobs has the generator forget the mobs of a chunk that will not tick for now: its first
// tick has them made again, so the generator keeps nothing meanwhile.
func (d *Dimension) dropMobs(pos mcdb.ChunkPos) {
	if g, ok := d.conf.Generator.(MobGenerator); ok {
		g.TakeMobs(pos)
	}
}

// PlayerCounter is a Generator that keeps what it worked out for the land around players, so that
// the next chunks beside it cost less. SetPlayers tells it how many players are in the dimension
// and how many chunks wide their views are together, each time one comes, goes or sees farther
// or less far: with none left nobody needs it soon. It may be called from any goroutine and must
// be quick.
type PlayerCounter interface {
	SetPlayers(n, across int)
}

// countPlayers tells the generator how many players are in the dimension and how much they see.
// Under d.mu.
func (d *Dimension) countPlayers() {
	if g, ok := d.conf.Generator.(PlayerCounter); ok {
		across := 0
		for v := range d.viewers {
			across += v.across
		}
		g.SetPlayers(len(d.viewers), across)
	}
}

// SpawnAreaGenerator is a Generator whose structures keep spawning their mobs: SpawnAreas
// appends to dst the structure spawn areas of the chunk at pos, clipped to it (fortresses,
// swamp huts, monuments, outposts). They follow from the seed, so they are worked out again
// rather than saved, as BDS 1.26.70 no longer saves them. It may be called from any goroutine.
type SpawnAreaGenerator interface {
	SpawnAreas(pos mcdb.ChunkPos, dst []chunk.SpawnArea) []chunk.SpawnArea
}

// SpawnAreas appends the structure spawn areas of the chunk at pos to dst (see
// SpawnAreaGenerator); dst unchanged when the generator has none. Runs: anywhere.
func (d *Dimension) SpawnAreas(pos mcdb.ChunkPos, dst []chunk.SpawnArea) []chunk.SpawnArea {
	if g, ok := d.conf.Generator.(SpawnAreaGenerator); ok {
		return g.SpawnAreas(pos, dst)
	}
	return dst
}

// EnderEyeTargeter is a Generator that places strongholds. EnderEyeTarget returns where an
// eye of ender thrown at block (x, z) flies to, false when there is none. It may be called
// from any goroutine.
type EnderEyeTargeter interface {
	EnderEyeTarget(x, z int32) (cube.Pos, bool)
}

// EnderEyeTarget asks the dimension's generator where an eye of ender thrown at block (x, z)
// flies to (see EnderEyeTargeter); false when the generator places no strongholds, as in the
// Nether and the End. Runs: anywhere.
func (d *Dimension) EnderEyeTarget(x, z int32) (cube.Pos, bool) {
	if g, ok := d.conf.Generator.(EnderEyeTargeter); ok {
		return g.EnderEyeTarget(x, z)
	}
	return cube.Pos{}, false
}

// LocatedStructure is a structure a StructureLocator found.
type LocatedStructure struct {
	// Chunk is the structure's start chunk, which a skip function is asked about.
	Chunk mcdb.ChunkPos
	// Pos is the spot /locate reports: X and Z as BDS gives them, Y the height the
	// generator put the structure at.
	Pos cube.Pos
	// Inside is a spot in the structure a player can be sent to (a room of an underground
	// structure, the floor of a building); the zero value when the generator has none,
	// and then Pos's column is the place to look.
	Inside cube.Pos
	// HasInside reports whether Inside is set.
	HasInside bool
	// Underground marks a structure that is built below the surface (mineshafts,
	// strongholds, trial chambers, ancient cities), so a visitor belongs at Inside, not on
	// the ground above it.
	Underground bool
}

// StructureLocator is a Generator that can find its structures, for /locate. Structures
// lists the structure names it knows, with their namespace (minecraft:village).
// LocateStructure finds the structure named near block (x, z) as BDS's /locate does,
// passing over the start chunks skip reports (nil skips none; /locate's useNewChunksOnly
// and the test command's "next" use it); false when none is in reach. It may be called from any goroutine and may take long: it generates terrain.
type StructureLocator interface {
	Structures() []string
	LocateStructure(name string, x, z int32, skip func(chunkX, chunkZ int32) bool) (LocatedStructure, bool)
}

// LocateStructure asks the dimension's generator for the structure named nearest to block
// (x, z) (see StructureLocator); false when the generator places none of it. Runs:
// anywhere, off the tick (it generates terrain).
func (d *Dimension) LocateStructure(name string, x, z int32, skip func(chunkX, chunkZ int32) bool) (LocatedStructure, bool) {
	if g, ok := d.conf.Generator.(StructureLocator); ok {
		return g.LocateStructure(name, x, z, skip)
	}
	return LocatedStructure{}, false
}

// Structures are the structure names the dimension's generator can find (see
// StructureLocator); nil when it finds none. Runs: anywhere.
func (d *Dimension) Structures() []string {
	if g, ok := d.conf.Generator.(StructureLocator); ok {
		return g.Structures()
	}
	return nil
}

// ExplorerMapper is a Generator explorer maps can be drawn for. LocateTagged finds a
// structure as LocateStructure does, for a map: at most radius placement cells out, and of
// the structures placed by biome only one whose start has a biome with the tag (any with an
// empty tag). BiomeAt is the biome the generator gives a block, whether its chunk exists or
// not. Both may be called from any goroutine; LocateTagged may take long.
type ExplorerMapper interface {
	LocateTagged(name, tag string, radius, x, z int32, skip func(chunkX, chunkZ int32) bool) (LocatedStructure, bool)
	BiomeAt(pos cube.Pos) uint32
}

// ExplorerMapper is the dimension's generator for explorer maps, false when it cannot make
// them (the flat, Nether and End generators). Runs: anywhere.
func (d *Dimension) ExplorerMapper() (ExplorerMapper, bool) {
	g, ok := d.conf.Generator.(ExplorerMapper)
	return g, ok
}

// BiomeLocator is a Generator that can find its biomes, for /locate biome. LocateBiome
// finds the nearest spot to block pos where the biome with the ID is, as BDS's search
// does; false when it is not in reach. It may be called from any goroutine and may take
// long.
type BiomeLocator interface {
	LocateBiome(biome uint32, pos cube.Pos) (cube.Pos, bool)
}

// LocateBiome asks the dimension's generator for the nearest spot of a biome (see
// BiomeLocator); false when the generator cannot search. Runs: anywhere, off the tick.
func (d *Dimension) LocateBiome(biome uint32, pos cube.Pos) (cube.Pos, bool) {
	if g, ok := d.conf.Generator.(BiomeLocator); ok {
		return g.LocateBiome(biome, pos)
	}
	return cube.Pos{}, false
}

// GenerateScratch generates the chunk at pos into a new chunk that the dimension does not
// keep: the blocks the generator makes there, not the saved or loaded chunk, which players
// may have changed. Tools use it to look at a far place without loading it. Runs:
// anywhere.
func (d *Dimension) GenerateScratch(pos mcdb.ChunkPos) (*chunk.Chunk, error) {
	c := chunk.New(d.conf.Blocks, d.r)
	if err := d.conf.Generator.Generate(pos, c); err != nil {
		return nil, fmt.Errorf("world: generate chunk %v: %w", pos, err)
	}
	return c, nil
}

// Spawner is a Generator that knows where a player can stand: the Y of the
// block above the ground of the column at x, z. Joining players start there
// while the world has not placed its spawn. It may be called from any
// goroutine.
type Spawner interface {
	SpawnHeight(x, z int32) int32
}

// SpawnFinder is a Generator that picks a new world's spawn column, as BDS's
// generators do when a world is made. Worlds made with a generator that is not
// one spawn at 0, 0.
type SpawnFinder interface {
	FindSpawn() (x, z int32)
}

// Empty generates nothing: every chunk stays air. It is BDS's void world.
type Empty struct{}

// Generate leaves c as it is.
func (Empty) Generate(mcdb.ChunkPos, *chunk.Chunk) error { return nil }

// FlatLayer is a layer of a flat world, from the bottom up.
type FlatLayer struct {
	// Block is the block state ID the layer is made of.
	Block uint32
	// Count is how many blocks thick the layer is.
	Count int
}

// Flat generates BDS's flat world: the same layers in every column from
// Bottom up, in one biome.
type Flat struct {
	Layers []FlatLayer
	// Biome is the biome ID of every block.
	Biome uint32
	// Bottom is the Y of the lowest layer.
	Bottom int16
}

// Generate places the layers.
func (f Flat) Generate(_ mcdb.ChunkPos, c *chunk.Chunk) error {
	top := int16(c.Range()[1]) //nolint:gosec // dimension heights fit int16
	y := f.Bottom
	for _, l := range f.Layers {
		for range l.Count {
			if y > top {
				break
			}
			if y >= int16(c.Range()[0]) { //nolint:gosec // as above
				for x := range uint8(16) {
					for z := range uint8(16) {
						c.SetBlock(x, y, z, 0, l.Block)
					}
				}
			}
			y++
		}
	}
	if f.Biome != 0 {
		c.ReplaceBiomes(func(uint32) uint32 { return f.Biome })
	}
	return nil
}

// DefaultFlatWorldLayers is the flat world BDS 1.26.60 makes when level.dat
// has none (the template in the server binary, with world_version filled
// in as BDS does for new worlds): bedrock, two dirt and grass in plains.
const DefaultFlatWorldLayers = `{"biome_id":1,"block_layers":[{"block_name":"minecraft:bedrock","count":1},` +
	`{"block_name":"minecraft:dirt","count":2},{"block_name":"minecraft:grass_block","count":1}],` +
	`"encoding_version":6,"structure_options":null,"world_version":"version.post_1_18"}`

// flatWorldLayers is level.dat's FlatWorldLayers JSON.
type flatWorldLayers struct {
	BiomeID     int16 `json:"biome_id"`
	BlockLayers []struct {
		BlockName string `json:"block_name"`
		Count     int    `json:"count"`
	} `json:"block_layers"`
	WorldVersion string `json:"world_version"`
}

// ParseFlat builds the flat generator of level.dat's FlatWorldLayers; an
// empty string means BDS's default. Worlds made before 1.18 start their
// layers at Y 0, later ones at the bottom of the dimension.
func ParseFlat(layers string, blocks *registry.Blocks, biomes *registry.Biomes, r cube.Range) (Flat, error) {
	if layers == "" {
		layers = DefaultFlatWorldLayers
	}
	var l flatWorldLayers
	if err := json.Unmarshal([]byte(layers), &l); err != nil {
		return Flat{}, fmt.Errorf("world: flat world layers: %w", err)
	}
	f := Flat{Biome: uint32(biomes.Resolve(l.BiomeID)), Bottom: int16(r[0])} //nolint:gosec // biome IDs are not negative after Resolve; heights fit int16
	if l.WorldVersion != "version.post_1_18" {
		f.Bottom = 0
	}
	for _, bl := range l.BlockLayers {
		id, ok := blocks.Block(bl.BlockName)
		if !ok {
			id = blocks.Unknown()
		}
		if bl.Count > 0 {
			f.Layers = append(f.Layers, FlatLayer{Block: id, Count: bl.Count})
		}
	}
	return f, nil
}
