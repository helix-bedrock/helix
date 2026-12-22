package world

import (
	"slices"
	"sync"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// TestSimulationEdge checks the chunks beside a simulation zone are loaded but not ticked, and
// that a saved entity there comes into the world when its chunk first ticks, then is there
// whenever the chunk is loaded.
func TestSimulationEdge(t *testing.T) {
	reg := vanillaRegistry(t)
	d, db := openDim(t, reg, t.TempDir())
	defer func() { _ = db.Close() }()
	defer func() { _ = d.Close() }()
	edge := mcdb.ChunkPos{5, 0}
	save := func(*Entity) (chunk.Entity, bool) {
		return chunk.Entity{ID: 7, Data: map[string]any{"identifier": "minecraft:cow"}}, true
	}
	d.SetEntityLoader(func(r *Region, pos mcdb.ChunkPos, saved chunk.Entity) bool {
		if saved.ID == 7 {
			r.AddLoadedEntity(pos, EntityConfig{Pos: mgl32.Vec3{88, 0, 8}, UniqueID: 7, RuntimeID: 7, Save: save})
		}
		return saved.ID == 7
	})
	ticket := d.KeepLoaded(Chunks(edge), false)
	runAt(t, d, edge, func(r *Region) {
		r.AddLoadedEntity(edge, EntityConfig{Pos: mgl32.Vec3{88, 0, 8}, UniqueID: 7, RuntimeID: 7, Save: save})
	})
	ticket.Release()
	waitFor(t, "the chunk to unload", func() bool { return loadedChunks(d) == 0 })

	d.SetBlockEntities(reachers{})
	reach := cube.Pos{79, 0, 7}
	runAt(t, d, mcdb.ChunkPos{4, 0}, func(r *Region) {
		c := r.chunks[mcdb.ChunkPos{4, 0}]
		c.addBlockEntity(reach, reacher{})
		c.dirty = true
	})

	v := d.AddViewer(func(packet.Packet) {}, func() {})
	defer v.Close()
	const radius = 8
	// look reports the edge chunk without holding it: whether it is loaded, ticking, and how
	// many entities are there.
	look := func() (loaded, ticking bool, n int) {
		done := make(chan struct{})
		if !d.RunIfLoaded(edge, func(r *Region) {
			ticking, loaded = r.ChunkTicked(edge)
			n = len(r.byChunk[edge])
			close(done)
		}) {
			return false, false, 0
		}
		<-done
		return loaded, ticking, n
	}
	at := func(x int32, wantLoaded, wantTicking bool, wantEntities int) {
		t.Helper()
		v.Move(mcdb.ChunkPos{x, 0}, radius)
		waitFor(t, "the edge chunk", func() bool {
			loaded, ticking, n := look()
			return loaded == wantLoaded && ticking == wantTicking && n == wantEntities
		})
	}
	at(0, true, false, 0)   // beside the zone, never ticked
	at(1, true, true, 1)    // in the zone
	at(0, true, false, 1)   // beside it again
	at(-2, false, false, 0) // out of the zone, still in view
	at(0, true, false, 1)   // loaded again
	at(-8, false, false, 0) // out of view
	at(0, true, false, 1)
	// The chunks stay only for the blocks that reach them.
	zone := chunksInRadius(nil, mcdb.ChunkPos{}, d.conf.SimulationDistance)
	change := func(fn func(c *Chunk), beside ...mcdb.ChunkPos) {
		t.Helper()
		want := len(zone)
		for _, pos := range beside {
			if !slices.Contains(zone, pos) {
				want++
			}
		}
		runAt(t, d, mcdb.ChunkPos{4, 0}, func(r *Region) { fn(r.chunks[mcdb.ChunkPos{4, 0}]) })
		waitFor(t, "the chunks held", func() bool { return loadedChunks(d) == want })
	}
	low := []mcdb.ChunkPos{{5, 0}, {5, -1}, {4, -1}}
	both := append([]mcdb.ChunkPos{{5, 1}, {4, 1}}, low...)
	change(func(c *Chunk) { c.removeBlockEntity(reach) })
	change(func(c *Chunk) { c.addBlockEntity(reach, reacher{}) }, low...)
	change(func(c *Chunk) { c.addBlockEntity(cube.Pos{79, 0, 15}, reacher{}) }, both...)
	change(func(c *Chunk) { c.removeBlockEntity(reach) }, both[0], both[1], both[2])
}

// reachers makes a reacher of every saved block entity.
type reachers struct{}

func (reachers) Load(cube.Pos, map[string]any) (BlockEntity, bool) { return reacher{}, true }
func (reachers) New(uint32) BlockEntity                            { return nil }

// reacher is a block entity acting on what stands beside it.
type reacher struct{}

func (reacher) SaveData(cube.Pos) map[string]any    { return map[string]any{"id": "Dispenser"} }
func (reacher) NetworkData(cube.Pos) map[string]any { return nil }
func (reacher) ReachesBeside() bool                 { return true }

// mobMaker is a generator of one mob a chunk, which RestoreMobs makes again.
type mobMaker struct {
	Generator
	mu       sync.Mutex
	mobs     map[mcdb.ChunkPos]int
	restored map[mcdb.ChunkPos]int
}

func (m *mobMaker) TakeMobs(pos mcdb.ChunkPos) []GeneratedMob {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := m.mobs[pos]
	delete(m.mobs, pos)
	return make([]GeneratedMob, n)
}

func (m *mobMaker) RestoreMobs(pos mcdb.ChunkPos) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.mobs[pos] = 1
	m.restored[pos]++
}

// populated is a Spawner counting the generated mobs each chunk's first tick finds.
type populated struct {
	mu   sync.Mutex
	mobs map[mcdb.ChunkPos]int
}

func (*populated) SpawnTick(*Region, mcdb.ChunkPos) {}

func (p *populated) PopulationSpawn(r *Region, pos mcdb.ChunkPos) {
	n := len(r.d.GeneratedMobs(pos))
	p.mu.Lock()
	defer p.mu.Unlock()
	p.mobs[pos] += n
}

// TestGeneratedMobsAtFirstTick checks a chunk read from the store that never ticked has its
// generated mobs made again for its first tick, once, and not for being loaded alone.
func TestGeneratedMobsAtFirstTick(t *testing.T) {
	gen := &mobMaker{mobs: map[mcdb.ChunkPos]int{}, restored: map[mcdb.ChunkPos]int{}}
	sp := &populated{mobs: map[mcdb.ChunkPos]int{}}
	d, db := openDimWith(t, vanillaRegistry(t), t.TempDir(), func(c *Config) {
		gen.Generator, c.Generator, c.Spawner = c.Generator, gen, sp
	})
	defer func() { _ = db.Close() }()
	defer func() { _ = d.Close() }()
	pos := mcdb.ChunkPos{3, 3}
	load := func() *Ticket {
		ticket := d.KeepLoaded(Chunks(pos), false)
		runAt(t, d, pos, func(*Region) {})
		return ticket
	}
	unload := func(ticket *Ticket) {
		ticket.Release()
		waitFor(t, "the chunk to unload", func() bool { return loadedChunks(d) == 0 })
	}
	count := func(m map[mcdb.ChunkPos]int, mu *sync.Mutex) int {
		mu.Lock()
		defer mu.Unlock()
		return m[pos]
	}
	ticket := load()
	runAt(t, d, pos, func(r *Region) { r.chunks[pos].dirty = true })
	unload(ticket)
	ticket = load()
	if n := count(gen.restored, &gen.mu); n != 0 {
		t.Errorf("loading made the mobs again %d times", n)
	}
	unload(ticket)
	for range 2 {
		ticket = d.KeepLoaded(Chunks(pos), true)
		waitFor(t, "the first tick", func() bool { return count(sp.mobs, &sp.mu) == 1 })
		waitFor(t, "the chunk to tick", func() bool {
			ticking := false
			runAt(t, d, pos, func(r *Region) { ticking, _ = r.ChunkTicked(pos) })
			return ticking
		})
		unload(ticket)
	}
	if n := count(gen.restored, &gen.mu); n != 1 {
		t.Errorf("made the mobs again %d times, want once", n)
	}
	if n := count(sp.mobs, &sp.mu); n != 1 {
		t.Errorf("the chunk got %d mobs, want 1", n)
	}
}
