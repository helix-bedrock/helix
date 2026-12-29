// Package generator holds the world generators a server can pick by name:
// vanilla terrain from the worldgen library, BDS's flat world and the void,
// and the table plugins add their own to. See [Types].
//
// API: stable
package generator

import (
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/identifier"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/worldgen/blocks"
	"github.com/helix-bedrock/worldgen/overworld"
	"github.com/helix-bedrock/worldgen/structure"
)

// cacheChunks is how many chunks of undecorated terrain and structure placements worldgen keeps
// at most, in each dimension, for the decoration of their neighbours. The caches grow to it only
// when asked for: it is enough for some ten players who fly over new land in different places
// (about 190 MB then in the Nether, 160 MB in the overworld and 75 MB in the End, and some 65 MB
// for two).
const cacheChunks = 3072

// Vanilla is BDS 1.26.60's overworld from the worldgen library: terrain,
// biomes, caves, ores, plants, trees and structures, the same world BDS makes
// from the seed. Structures bring their block entities (chests keep their loot
// table and seed), and springs their pending tick, so they flow. It is safe for use by many goroutines at once.
type Vanilla struct {
	gen   *overworld.Overworld `image:"-"` // the same for good
	cache idleCache[overworld.TerrainCache]
	// water is the source water state, kept in the second layer of blocks
	// worldgen marks waterlogged.
	water, air uint32
	pool       sync.Pool
	// mobs are the structure mobs of generated chunks, until their first tick.
	mobs mobStash
}

var (
	_ world.ColumnGenerator = (*Vanilla)(nil)
	_ world.SpawnFinder     = (*Vanilla)(nil)
	_ world.Spawner         = (*Vanilla)(nil)
	_ world.MobGenerator    = (*Vanilla)(nil)
	_ world.MobRestorer     = (*Vanilla)(nil)
	_ world.PlayerCounter   = (*Vanilla)(nil)
)

// TakeMobs is world.MobGenerator's: the villagers, golems, animals, pillagers and
// other mobs the chunk's structures placed.
func (v *Vanilla) TakeMobs(pos mcdb.ChunkPos) ([]world.GeneratedMob, bool) { return v.mobs.take(pos) }

// SetPlayers is world.PlayerCounter's: the terrain cache stays while players are there, as large
// as they need.
func (v *Vanilla) SetPlayers(players, across int) { v.cache.setPlayers(players, across) }

// SpawnAreas implements world.SpawnAreaGenerator with worldgen's structure spawn areas.
func (v *Vanilla) SpawnAreas(pos mcdb.ChunkPos, dst []chunk.SpawnArea) []chunk.SpawnArea {
	return appendSpawnAreas(dst, v.gen.SpawnAreas(pos[0], pos[1], nil))
}

// appendSpawnAreas appends worldgen's spawn areas to dst as the world format's.
func appendSpawnAreas(dst []chunk.SpawnArea, areas []structure.SpawnArea) []chunk.SpawnArea {
	for _, a := range areas {
		b := a.Box
		dst = append(dst, chunk.SpawnArea{MinX: b.X0, MinY: b.Y0, MinZ: b.Z0, MaxX: b.X1, MaxY: b.Y1, MaxZ: b.Z1,
			Type: chunk.SpawnAreaType(a.Type)})
	}
	return dst
}

// RestoreMobs is world.MobRestorer's: it generates the chunk again for its mobs, if it has any.
func (v *Vanilla) RestoreMobs(pos mcdb.ChunkPos) []world.GeneratedMob {
	if mobs, ok := v.mobs.take(pos); ok {
		return mobs
	}
	wc, ok := v.pool.Get().(*overworld.Chunk)
	if !ok {
		wc = new(overworld.Chunk)
	}
	defer v.pool.Put(wc)
	v.cache.get().Generate(pos[0], pos[1], wc)
	mobs := v.mobs.made(pos, wc.Entities)
	wc.BlockEntities, wc.Entities, wc.Ticks = wc.BlockEntities[:0], wc.Entities[:0], wc.Ticks[:0]
	return mobs
}

// NewVanilla builds the vanilla overworld for seed over the server's own
// blocks and biomes: worldgen places the registry's state IDs, so a block a
// plugin replaced or deleted follows the registry. conf changes the world
// (biomes, features, structures, terrain; see worldgen's overworld.Config);
// nil is vanilla.
func NewVanilla(reg *registry.Registry, seed int64, conf *overworld.Config) (*Vanilla, error) {
	list, err := blockList(reg.Blocks)
	if err != nil {
		return nil, err
	}
	opts := []overworld.Option{}
	if conf != nil {
		opts = append(opts, overworld.WithConfig(conf))
	}
	gen, err := overworld.NewOverworld(seed, list, biomeIDs(reg.Biomes), opts...)
	if err != nil {
		return nil, fmt.Errorf("generator: vanilla: %w", err)
	}
	water, ok := reg.Blocks.Block(blockname.Water)
	if !ok {
		return nil, fmt.Errorf("generator: vanilla: minecraft:water is not registered")
	}
	v := &Vanilla{gen: gen, water: water, air: reg.Blocks.Air()}
	v.cache.shrink = (*overworld.TerrainCache).Shrink
	v.cache.expect = (*overworld.TerrainCache).Expect
	v.cache.make = func() *overworld.TerrainCache { return overworld.NewTerrainCache(gen, cacheChunks) }
	v.pool.New = func() any { return new(overworld.Chunk) }
	return v, nil
}

// blockList hands worldgen the registry's states in ID order, so the indices
// it returns are the server's state IDs.
func blockList(b *registry.Blocks) (*blocks.Registry, error) {
	n := b.Count()
	src := blocks.Source{
		States:       make([]blocks.State, n),
		Defaults:     map[string]uint32{},
		Tags:         map[string][]string{},
		Light:        make([]uint8, n),
		Translucency: make([]float32, n),
	}
	for i := range n {
		id := uint32(i) //nolint:gosec // state counts fit uint32
		name := b.Name(id)
		src.States[i] = blocks.State{Name: name, Props: b.States(id)}
		if _, ok := src.Defaults[name]; !ok {
			src.Defaults[name] = b.Default(id)
			src.Tags[name] = b.Tags(id)
		}
		p := b.Properties(id)
		src.Light[i], src.Translucency[i] = p.LightDampening, p.Translucency
	}
	list, err := blocks.New(src)
	if err != nil {
		return nil, fmt.Errorf("generator: vanilla: %w", err)
	}
	return list, nil
}

// biomeIDs are the registry's biome IDs by name without the minecraft:
// namespace, as worldgen names vanilla biomes.
func biomeIDs(b *registry.Biomes) map[string]uint32 {
	ids := make(map[string]uint32, b.Count())
	for _, bi := range b.All() {
		if bi.ID >= 0 {
			ids[identifier.Short(bi.Name)] = uint32(bi.ID)
		}
	}
	return ids
}

// Generate fills c with the chunk at pos, without block entities.
func (v *Vanilla) Generate(pos mcdb.ChunkPos, c *chunk.Chunk) error {
	v.fill(pos, c, nil)
	return nil
}

// GenerateColumn fills col's chunk and adds the block entities of the
// structures in it (chests, beds, bells, spawners), which the client needs
// to draw them.
func (v *Vanilla) GenerateColumn(pos mcdb.ChunkPos, col *chunk.Column) error {
	v.fill(pos, col.Chunk, col)
	return nil
}

// fill copies worldgen's chunk into c; with col set, its block entities too.
func (v *Vanilla) fill(pos mcdb.ChunkPos, c *chunk.Chunk, col *chunk.Column) {
	wc, ok := v.pool.Get().(*overworld.Chunk)
	if !ok {
		wc = new(overworld.Chunk)
	}
	defer v.pool.Put(wc)
	v.cache.get().Generate(pos[0], pos[1], wc)
	r := c.Range()
	lo, hi := max(overworld.MinY, r[0]), min(overworld.MaxY-1, r[1])
	copyBlocks(c, lo, hi, wc, v.air, v.water)
	copyBiomes(c, lo, hi, wc)
	if col == nil {
		return
	}
	v.mobs.put(pos, wc.Entities)
	for _, be := range wc.BlockEntities {
		col.BlockEntities = append(col.BlockEntities, chunk.BlockEntity{
			Pos: cube.Pos{int(be.X), int(be.Y), int(be.Z)}, Data: be.Data,
		})
	}
	// Ticks generation left pending (springs) go on the chunk's queue, counted on
	// its clock as BDS saves them; the world's liquids run them like any other.
	col.ScheduledBlocks = slices.Grow(col.ScheduledBlocks, len(wc.Ticks))
	for _, t := range wc.Ticks {
		col.ScheduledBlocks = append(col.ScheduledBlocks, chunk.ScheduledBlockUpdate{
			Pos: cube.Pos{int(t.X), int(t.Y), int(t.Z)}, Block: t.Block, Tick: col.Tick + int64(t.Delay),
		})
	}
	wc.BlockEntities, wc.Entities, wc.Ticks = wc.BlockEntities[:0], wc.Entities[:0], wc.Ticks[:0]
}

// copyBlocks copies worldgen's blocks from height lo to hi, whole sections, into c, with water
// on layer 1 at the blocks that hold it.
func copyBlocks(c *chunk.Chunk, lo, hi int, wc *overworld.Chunk, air, water uint32) {
	for base := lo; base <= hi; base += 16 {
		at := (base - overworld.MinY) << 8
		index := int(c.SubIndex(int16(base))) //nolint:gosec // heights fit
		blocks := (*[4096]uint16)(wc.Blocks[at:])
		c.FillBlocks(index, 0, blocks)
		wet := wc.Water[at>>6:][:4096>>6]
		if !slices.ContainsFunc(wet, func(w uint64) bool { return w != 0 }) {
			continue
		}
		var layer [4096]uint16
		for i, b := range blocks {
			layer[i] = uint16(air) //nolint:gosec // worldgen's cells hold every block's ID in 16 bits
			if uint32(b) != air && wet[i>>6]&(1<<(i&63)) != 0 {
				layer[i] = uint16(water) //nolint:gosec // as above
			}
		}
		c.FillBlocks(index, 1, &layer)
	}
}

// copyBiomes copies worldgen's biomes from height lo to hi, whole sections, into c.
func copyBiomes(c *chunk.Chunk, lo, hi int, wc *overworld.Chunk) {
	for base := lo; base <= hi; base += 16 {
		c.FillBiomes(int(c.SubIndex(int16(base))), (*[4096]uint16)(wc.Biomes[(base-overworld.MinY)<<8:])) //nolint:gosec // heights fit
	}
	c.CompactBiomes()
}

// EnderEyeTarget is where an eye of ender thrown at block (x, z) flies to: the stronghold the
// worldgen library's search finds (BDS's StrongholdFeature search).
func (v *Vanilla) EnderEyeTarget(x, z int32) (cube.Pos, bool) {
	bx, by, bz, ok := v.gen.EnderEyeTarget(x, z)
	return cube.Pos{int(bx), int(by), int(bz)}, ok
}

// SpawnHeight is the Y above the highest block of the column at x, z that
// is not air or water, in the undecorated terrain, never below sea level.
// BDS's own spawn search is not ported; this is a stand-in.
func (v *Vanilla) SpawnHeight(x, z int32) int32 {
	wc, ok := v.pool.Get().(*overworld.Chunk)
	if !ok {
		wc = new(overworld.Chunk)
	}
	defer v.pool.Put(wc)
	v.gen.GenerateChunk(x>>4, z>>4, wc)
	wc.BlockEntities = wc.BlockEntities[:0]
	lx, lz := int(x&15), int(z&15)
	for y := overworld.MaxY - 1; y > overworld.MinY; y-- {
		if b := wc.Block(lx, y, lz); b != v.air && b != v.water {
			return int32(max(y, overworld.SeaLevel) + 1) //nolint:gosec // heights fit
		}
	}
	return overworld.SeaLevel + 1
}

// Temperature is BDS's biome temperature at a block, the same worldgen freezes water and lays
// snow by, for the weather. Runs: any goroutine.
func (v *Vanilla) Temperature(biome uint32, x, y, z int32) float32 {
	return v.gen.Temperature(biome, x, y, z)
}

// FindSpawn is the column a new world spawns at, found from the climate as BDS's
// overworld finds it: inland, away from rivers, near 0, 0.
func (v *Vanilla) FindSpawn() (x, z int32) { return v.gen.SpawnPosition() }

var (
	_ world.StructureLocator = (*Vanilla)(nil)
	_ world.BiomeLocator     = (*Vanilla)(nil)
	_ world.ExplorerMapper   = (*Vanilla)(nil)
)

// Structures are the structures /locate finds in the overworld.
func (v *Vanilla) Structures() []string { return v.gen.LocateNames() }

// LocateStructure is world.StructureLocator's: worldgen's search, the order BDS's /locate
// searches in. Runs: any goroutine.
func (v *Vanilla) LocateStructure(name string, x, z int32, skip func(cx, cz int32) bool) (world.LocatedStructure, bool) {
	l, ok := v.gen.Locate(name, x, z, skip)
	return located(l), ok
}

// LocateTagged is world.ExplorerMapper's: worldgen's search for an explorer map's target.
// Runs: any goroutine.
func (v *Vanilla) LocateTagged(name, tag string, radius, x, z int32, skip func(cx, cz int32) bool) (world.LocatedStructure, bool) {
	l, ok := v.gen.LocateTagged(name, tag, radius, x, z, skip)
	return located(l), ok
}

// BiomeAt is world.ExplorerMapper's: the biome worldgen gives a block. Runs: any goroutine.
func (v *Vanilla) BiomeAt(pos cube.Pos) uint32 {
	return v.gen.BiomeAt(int32(pos[0]), int32(pos[1]), int32(pos[2])) //nolint:gosec // block coordinates fit
}

// LocateBiome is world.BiomeLocator's: worldgen's search, as BDS's /locate biome searches.
// Runs: any goroutine.
func (v *Vanilla) LocateBiome(biome uint32, pos cube.Pos) (cube.Pos, bool) {
	x, y, z, ok := v.gen.LocateBiome(biome, int32(pos[0]), int32(pos[2])) //nolint:gosec // block coordinates fit
	return cube.Pos{int(x), int(y), int(z)}, ok
}

// located is a worldgen search result as the world hands it on.
func located(l structure.Located) world.LocatedStructure {
	return world.LocatedStructure{
		Chunk:       mcdb.ChunkPos{l.ChunkX, l.ChunkZ},
		Pos:         cube.Pos{int(l.X), int(l.Y), int(l.Z)},
		Inside:      cube.Pos{int(l.Inside[0]), int(l.Inside[1]), int(l.Inside[2])},
		HasInside:   l.HasInside,
		Underground: l.Underground,
	}
}

// cacheIdle is how long no chunk may be generated in a dimension before its generator takes its
// worldgen cache back to what the players there need to walk on, or drops it when there are none:
// it would stay full for good otherwise.
const cacheIdle = time.Minute

// idleCache holds a worldgen cache while chunks are being generated and drops it once
// none was for between cacheIdle and twice that and no player is in the dimension; the next
// chunk makes a new one. While players are there it shrinks instead, to what those who stand still
// need: some 30 MB for one to three of them. Without it the first steps into new land would make
// the terrain around their whole view again, 750 chunks for one player at 4 ms of CPU each. The
// cache only saves repeated work, so a chunk comes out the same either way. Generations
// already running keep the cache they got. It is safe for use by many goroutines at once.
type idleCache[T any] struct {
	_ struct{} `image:"-"` // a chunk comes out the same without it: never part of a world's image (debug/playback)

	make func() *T
	// shrink drops what players do not need whose views are across chunks wide together.
	shrink func(c *T, across int)
	// expect makes room for players who load all they see, across as in shrink; nil for a cache
	// that only grows by what is asked of it.
	expect func(c *T, across int)

	mu   sync.Mutex
	c    *T
	used bool
	// players is how many players are in the dimension, and across how many chunks wide their
	// views are together.
	players, across int
	// expected is the across the cache last made room for.
	expected int
	timer    *time.Timer
}

// get returns the cache, making it when there is none, and marks it used.
func (c *idleCache[T]) get() *T {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.used = true
	if c.c == nil {
		c.c = c.make()
		if c.timer == nil {
			c.timer = time.AfterFunc(cacheIdle, c.check)
		} else {
			c.timer.Reset(cacheIdle)
		}
	}
	if c.expect != nil && c.across > c.expected {
		c.expect(c.c, c.across)
	}
	c.expected = c.across
	return c.c
}

// setPlayers sets how many players are in the dimension and how wide their views are together.
// When the last one leaves, the cache stays for cacheIdle more at least, for one who comes back
// at once.
func (c *idleCache[T]) setPlayers(n, across int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.players, c.across, c.used = n, across, true
}

// check runs every cacheIdle while there is a cache: it drops a cache unused since the
// last check, or shrinks it if players are in the dimension.
func (c *idleCache[T]) check() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.used && c.players == 0 {
		c.c, c.expected = nil, 0
		return
	}
	if !c.used {
		c.shrink(c.c, c.across)
	}
	c.used = false
	c.timer.Reset(cacheIdle)
}
