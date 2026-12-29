package generator

import (
	"fmt"
	"slices"
	"sync"

	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/worldgen/end"
	"github.com/helix-bedrock/worldgen/nether"
	"github.com/helix-bedrock/worldgen/structure"
)

// Nether is BDS 1.26.60's Nether from the worldgen library: terrain, biomes,
// features and structures (fortresses and bastions keep their chests' loot table
// and seed). It is safe for use by many goroutines at once.
type Nether struct {
	cache idleCache[nether.Cache]
	pool  sync.Pool
	// mobs are the structure mobs of generated chunks, until their first tick.
	mobs mobStash
	// gen is worldgen's Nether, for its fortresses' spawn areas.
	gen *nether.Nether `image:"-"` // the same for good
}

var (
	_ world.ColumnGenerator = (*Nether)(nil)
	_ world.MobGenerator    = (*Nether)(nil)
	_ world.MobRestorer     = (*Nether)(nil)
	_ world.PlayerCounter   = (*Nether)(nil)
)

// TakeMobs is world.MobGenerator's: the mobs the chunk's structures placed.
func (n *Nether) TakeMobs(pos mcdb.ChunkPos) ([]world.GeneratedMob, bool) { return n.mobs.take(pos) }

// SetPlayers is world.PlayerCounter's: the terrain cache stays while players are there, as large
// as they need.
func (n *Nether) SetPlayers(players, across int) { n.cache.setPlayers(players, across) }

// SpawnAreas implements world.SpawnAreaGenerator with the fortresses' spawn areas.
func (n *Nether) SpawnAreas(pos mcdb.ChunkPos, dst []chunk.SpawnArea) []chunk.SpawnArea {
	return appendSpawnAreas(dst, n.gen.SpawnAreas(pos[0], pos[1], nil))
}

// RestoreMobs is world.MobRestorer's: it generates the chunk again for its mobs, if it has any.
func (n *Nether) RestoreMobs(pos mcdb.ChunkPos) []world.GeneratedMob {
	if mobs, ok := n.mobs.take(pos); ok {
		return mobs
	}
	wc, ok := n.pool.Get().(*nether.Chunk)
	if !ok {
		wc = new(nether.Chunk)
	}
	defer n.pool.Put(wc)
	n.cache.get().Generate(pos[0], pos[1], wc)
	mobs := n.mobs.made(pos, wc.Entities)
	wc.BlockEntities, wc.Entities = wc.BlockEntities[:0], wc.Entities[:0]
	return mobs
}

// NewNether builds the vanilla Nether for seed over the server's own blocks and biomes.
func NewNether(reg *registry.Registry, seed int64) (*Nether, error) {
	list, err := blockList(reg.Blocks)
	if err != nil {
		return nil, err
	}
	gen, err := nether.New(seed, list, biomeIDs(reg.Biomes))
	if err != nil {
		return nil, fmt.Errorf("generator: nether: %w", err)
	}
	n := &Nether{gen: gen}
	n.cache.shrink = (*nether.Cache).Shrink
	n.cache.make = func() *nether.Cache { return nether.NewCache(gen, cacheChunks) }
	n.pool.New = func() any { return new(nether.Chunk) }
	return n, nil
}

// Generate fills c with the chunk at pos, without block entities.
func (n *Nether) Generate(pos mcdb.ChunkPos, c *chunk.Chunk) error {
	n.fill(pos, c, nil)
	return nil
}

// GenerateColumn fills col's chunk and adds its structures' block entities.
func (n *Nether) GenerateColumn(pos mcdb.ChunkPos, col *chunk.Column) error {
	n.fill(pos, col.Chunk, col)
	return nil
}

func (n *Nether) fill(pos mcdb.ChunkPos, c *chunk.Chunk, col *chunk.Column) {
	wc, ok := n.pool.Get().(*nether.Chunk)
	if !ok {
		wc = new(nether.Chunk)
	}
	defer n.pool.Put(wc)
	n.cache.get().Generate(pos[0], pos[1], wc)
	copyColumn(c, wc.Blocks[:], &wc.Biomes)
	if col != nil {
		col.BlockEntities = appendBlockEntities(col.BlockEntities, wc.BlockEntities)
		n.mobs.put(pos, wc.Entities)
	}
	wc.BlockEntities, wc.Entities = wc.BlockEntities[:0], wc.Entities[:0]
}

// End is BDS 1.26.60's End from the worldgen library: the main island with its
// obsidian pillars, the outer islands, chorus, gateways and End cities. It is safe
// for use by many goroutines at once.
//
// The End crystals worldgen asks to spawn on the pillars are not spawned yet:
// Helix has no End crystal entity.
type End struct {
	gen   *end.End `image:"-"` // the same for good
	cache idleCache[end.Cache]
	pool  sync.Pool
	// mobs are the structure mobs of generated chunks (an End city's shulkers), until
	// their first tick.
	mobs mobStash
}

var (
	_ world.ColumnGenerator = (*End)(nil)
	_ world.MobGenerator    = (*End)(nil)
	_ world.MobRestorer     = (*End)(nil)
	_ world.PlayerCounter   = (*End)(nil)
)

// TakeMobs is world.MobGenerator's: the mobs the chunk's structures placed.
func (e *End) TakeMobs(pos mcdb.ChunkPos) ([]world.GeneratedMob, bool) { return e.mobs.take(pos) }

// SetPlayers is world.PlayerCounter's: the terrain cache stays while players are there, as large
// as they need.
func (e *End) SetPlayers(players, across int) { e.cache.setPlayers(players, across) }

// RestoreMobs is world.MobRestorer's: it generates the chunk again for its mobs, if it has any.
func (e *End) RestoreMobs(pos mcdb.ChunkPos) []world.GeneratedMob {
	if mobs, ok := e.mobs.take(pos); ok {
		return mobs
	}
	wc, ok := e.pool.Get().(*end.Chunk)
	if !ok {
		wc = new(end.Chunk)
	}
	defer e.pool.Put(wc)
	e.cache.get().Generate(pos[0], pos[1], wc)
	mobs := e.mobs.made(pos, endMobs(wc.Entities))
	wc.BlockEntities, wc.Entities = wc.BlockEntities[:0], wc.Entities[:0]
	return mobs
}

// endMobs keeps the entities the End places that the server spawns on a chunk's first
// tick: the mobs of its structures and the End crystals on its pillars.
func endMobs(spawns []structure.EntitySpawn) []structure.EntitySpawn {
	return slices.DeleteFunc(spawns, func(s structure.EntitySpawn) bool {
		return s.Source != "structure" && s.Source != world.SourceEndPillar
	})
}

// NewEnd builds the vanilla End for seed over the server's own blocks and biomes.
func NewEnd(reg *registry.Registry, seed int64) (*End, error) {
	list, err := blockList(reg.Blocks)
	if err != nil {
		return nil, err
	}
	gen, err := end.New(seed, list, biomeIDs(reg.Biomes))
	if err != nil {
		return nil, fmt.Errorf("generator: end: %w", err)
	}
	e := &End{gen: gen}
	e.cache.shrink = (*end.Cache).Shrink
	e.cache.make = func() *end.Cache { return end.NewCache(gen, cacheChunks) }
	e.pool.New = func() any { return new(end.Chunk) }
	return e, nil
}

// ExitPortal is the End's exit portal (the podium), closed or open, in world
// positions and the server's block IDs. The engine builds it: generation does not.
func (e *End) ExitPortal(open bool) []end.PodiumBlock { return e.gen.ExitPortal(open) }

// ChunkHasLand reports whether the terrain of chunk (chunkX, chunkZ) has any end stone,
// without building the chunk. End gateways read it to find land for a new gateway.
func (e *End) ChunkHasLand(chunkX, chunkZ int32) bool { return e.gen.ChunkHasLand(chunkX, chunkZ) }

// SpikeCount is how many obsidian pillars the End has. The dragon's respawn rebuilds
// each of them in turn.
func (e *End) SpikeCount() int { return e.gen.SpikeCount() }

// Spike is obsidian pillar i as the dragon's respawn builds it again: its blocks in the
// server's block IDs and placing order, the middle of its top block and where its new
// crystal's feet go; ok is false for an i out of range.
func (e *End) Spike(i int) (blocks []end.PodiumBlock, top [3]int32, crystal [3]float32, ok bool) {
	return e.gen.Spike(i)
}

// Generate fills c with the chunk at pos, without block entities.
func (e *End) Generate(pos mcdb.ChunkPos, c *chunk.Chunk) error {
	e.fill(pos, c, nil)
	return nil
}

// GenerateColumn fills col's chunk and adds its structures' block entities.
func (e *End) GenerateColumn(pos mcdb.ChunkPos, col *chunk.Column) error {
	e.fill(pos, col.Chunk, col)
	return nil
}

func (e *End) fill(pos mcdb.ChunkPos, c *chunk.Chunk, col *chunk.Column) {
	wc, ok := e.pool.Get().(*end.Chunk)
	if !ok {
		wc = new(end.Chunk)
	}
	defer e.pool.Put(wc)
	e.cache.get().Generate(pos[0], pos[1], wc)
	copyColumn(c, wc.Blocks[:], &wc.Biomes)
	if col != nil {
		col.BlockEntities = appendBlockEntities(col.BlockEntities, wc.BlockEntities)
		e.mobs.put(pos, endMobs(wc.Entities))
	}
	wc.BlockEntities, wc.Entities = wc.BlockEntities[:0], wc.Entities[:0]
}

// copyColumn copies a worldgen column into c: its blocks, which go up from height 0 with cell
// (x, y, z) at y<<8 | z<<4 | x, and its one biome per column, at z<<4 | x, at every height of c.
func copyColumn(c *chunk.Chunk, blocks []uint16, biomes *[256]uint16) {
	bottom, sections := int(c.SubIndex(0)), len(c.Sub())
	for i := 0; i < len(blocks)>>12 && bottom+i < sections; i++ {
		c.FillBlocks(bottom+i, 0, (*[4096]uint16)(blocks[i<<12:]))
	}
	if !mixedCells(biomes[:]) {
		for i := range sections {
			c.FillBiome(i, uint32(biomes[0]))
		}
		return
	}
	var cells [4096]uint16
	for y := range 16 {
		copy(cells[y<<8:], biomes[:])
	}
	for i := range sections {
		c.FillBiomes(i, &cells)
	}
	c.CompactBiomes()
}

// mixedCells reports whether cells holds more than one value.
func mixedCells(cells []uint16) bool {
	return slices.ContainsFunc(cells, func(v uint16) bool { return v != cells[0] })
}

// appendBlockEntities adds worldgen's block entities in their saved form.
func appendBlockEntities(dst []chunk.BlockEntity, src []structure.BlockEntity) []chunk.BlockEntity {
	for _, be := range src {
		dst = append(dst, chunk.BlockEntity{Pos: cube.Pos{int(be.X), int(be.Y), int(be.Z)}, Data: be.Data})
	}
	return dst
}

var (
	_ world.StructureLocator = (*Nether)(nil)
	_ world.StructureLocator = (*End)(nil)
)

// Structures are the structures /locate finds in the Nether.
func (n *Nether) Structures() []string { return n.gen.LocateNames() }

// LocateStructure is world.StructureLocator's: worldgen's search, the order BDS's /locate
// searches in. Runs: any goroutine.
func (n *Nether) LocateStructure(name string, x, z int32, skip func(cx, cz int32) bool) (world.LocatedStructure, bool) {
	l, ok := n.gen.Locate(name, x, z, skip)
	return located(l), ok
}

var _ world.BiomeLocator = (*Nether)(nil)

// LocateBiome is world.BiomeLocator's: worldgen's search, as BDS's /locate biome searches
// the Nether. Runs: any goroutine.
func (n *Nether) LocateBiome(biome uint32, pos cube.Pos) (cube.Pos, bool) {
	x, y, z, ok := n.gen.LocateBiome(biome, int32(pos[0]), int32(pos[2])) //nolint:gosec // block coordinates fit
	return cube.Pos{int(x), int(y), int(z)}, ok
}

// Structures are the structures /locate finds in the End.
func (e *End) Structures() []string { return e.gen.LocateNames() }

// LocateStructure is world.StructureLocator's: worldgen's search, the order BDS's /locate
// searches in. Runs: any goroutine.
func (e *End) LocateStructure(name string, x, z int32, skip func(cx, cz int32) bool) (world.LocatedStructure, bool) {
	l, ok := e.gen.Locate(name, x, z, skip)
	return located(l), ok
}
