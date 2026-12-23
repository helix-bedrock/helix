package world

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// TestSimulationEdge checks the ring of chunks beside a simulation zone is loaded but not ticked, and
// that a saved entity there comes into the world when its chunk first ticks, then is there
// whenever the chunk is loaded until it left every view.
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
	d.SetEntityLook(func(*Entity, *Seen, bool) {})
	ticket := d.KeepLoaded(Chunks(edge), false)
	runAt(t, d, edge, func(r *Region) {
		r.AddLoadedEntity(edge, EntityConfig{Pos: mgl32.Vec3{88, 0, 8}, UniqueID: 7, RuntimeID: 7, Save: save})
	})
	ticket.Release()
	// The region's own answer, not its published stats, which may still be from before the load.
	waitFor(t, "the chunk to unload", func() bool {
		done := make(chan bool, 1)
		if !d.RunIfLoaded(edge, func(r *Region) { done <- r.ChunkLoaded(edge) }) {
			return true
		}
		return !<-done
	})
	// forgotten waits until the released cow is forgotten, as no player sees its chunk.
	forgotten := func() { waitFor(t, "the entity to be forgotten", func() bool { return d.RestingCount() == 0 }) }
	forgotten()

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
	forgotten()
	at(0, true, false, 0) // unloaded meanwhile: asleep until it ticks
	at(1, true, true, 1)
	at(0, true, false, 1)
	// The ring is every chunk beside the zone, in the view, and nothing more.
	held := heldChunks(d.conf.SimulationDistance, radius)
	for deadline := time.Now().Add(time.Minute); loadedChunks(d) != len(held); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%d chunks loaded, want the zone and its ring, %d:%s", loadedChunks(d), len(held), chunkReport(d, v, held))
		}
	}
}

// TestUntickedTicketKeepsAsleep checks a chunk loaded only by a ticket that does not tick it
// keeps its saved entities out of the world until something ticks it.
func TestUntickedTicketKeepsAsleep(t *testing.T) {
	reg := vanillaRegistry(t)
	d, db := openDim(t, reg, t.TempDir())
	defer func() { _ = db.Close() }()
	defer func() { _ = d.Close() }()
	pos := mcdb.ChunkPos{5, 0}
	save := func(*Entity) (chunk.Entity, bool) {
		return chunk.Entity{ID: 7, Data: map[string]any{"identifier": "minecraft:cow"}}, true
	}
	d.SetEntityLoader(func(r *Region, at mcdb.ChunkPos, saved chunk.Entity) bool {
		if saved.ID == 7 {
			r.AddLoadedEntity(at, EntityConfig{Pos: mgl32.Vec3{88, 0, 8}, UniqueID: 7, RuntimeID: 7, Save: save})
		}
		return saved.ID == 7
	})
	ticket := d.KeepLoaded(Chunks(pos), false)
	runAt(t, d, pos, func(r *Region) {
		r.AddLoadedEntity(pos, EntityConfig{Pos: mgl32.Vec3{88, 0, 8}, UniqueID: 7, RuntimeID: 7, Save: save})
	})
	ticket.Release()
	// count is the chunk's entities, or -1 while it is not loaded.
	count := func() int {
		done := make(chan int, 1)
		if !d.RunIfLoaded(pos, func(r *Region) {
			if !r.ChunkLoaded(pos) {
				done <- -1
				return
			}
			done <- len(r.byChunk[pos])
		}) {
			return -1
		}
		return <-done
	}
	waitFor(t, "the chunk to unload", func() bool { return count() < 0 })
	frozen := d.KeepLoaded(Chunks(pos), false)
	defer frozen.Release()
	waitFor(t, "the chunk to load", func() bool { return count() >= 0 })
	for range 3 {
		runAt(t, d, pos, func(*Region) {})
	}
	if n := count(); n != 0 {
		t.Fatalf("an unticked ticket woke %d saved entities of a chunk that never ticked", n)
	}
	ticking := d.KeepLoaded(Chunks(pos), true)
	defer ticking.Release()
	waitFor(t, "a ticking ticket to wake the entity", func() bool { return count() == 1 })
}

// heldChunks are the chunks a lone viewer at chunk 0, 0 with view radius radius keeps
// loaded: its simulation zone of radius sim and the ring of chunks beside it in the view.
func heldChunks(sim, radius int32) []mcdb.ChunkPos {
	zone := chunksInRadius(nil, mcdb.ChunkPos{}, sim)
	held := slices.Clone(zone)
	for x := -radius; x <= radius; x++ {
		for z := -radius; z <= radius; z++ {
			pos := mcdb.ChunkPos{x, z}
			if slices.Contains(zone, pos) || dist2(pos, mcdb.ChunkPos{}) > int64(radius)*int64(radius) {
				continue
			}
			for _, in := range zone {
				if dx, dz := in[0]-x, in[1]-z; dx >= -1 && dx <= 1 && dz >= -1 && dz <= 1 {
					held = append(held, pos)
					break
				}
			}
		}
	}
	return held
}

// chunkReport tells of every chunk that is loaded and not in want, or in want and not loaded,
// what its region and the players waiting for it know of it.
func chunkReport(d *Dimension, v *Viewer, want []mcdb.ChunkPos) string {
	var b strings.Builder
	d.mu.Lock()
	regions := slices.Clone(d.regions)
	d.mu.Unlock()
	for _, r := range regions {
		d.mu.Lock()
		fmt.Fprintf(&b, "\nregion %d: state %d, %d sections, published %d chunks", r.id, r.state, len(r.sections), r.info.Chunks)
		d.mu.Unlock()
		done := make(chan struct{})
		r.post(entry{fn: func(r *Region) {
			defer close(done)
			fmt.Fprintf(&b, ", has %d", len(r.chunks))
			tell := func(pos mcdb.ChunkPos, what string) {
				c, loaded := r.chunks[pos]
				d.loadMu.Lock()
				fmt.Fprintf(&b, "\n  %v %s: owned %v, loaded %v, holds %d, loading %v, awaiting %d, waiters %d, pending %v, viewer waits %v, has it %v",
					pos, what, r.owns(pos), loaded, r.holds[pos], r.loading[pos] != nil, len(r.awaiting[pos]), len(d.waiters[pos]), d.pending[pos],
					v.waiting[pos], v.held[pos])
				d.loadMu.Unlock()
				if c != nil {
					fmt.Fprintf(&b, ", dirty %v, saving %d, discard %v", c.dirty, c.saving.Load(), c.discard)
				}
			}
			for _, pos := range want {
				if r.chunks[pos] == nil && r.owns(pos) {
					tell(pos, "missing")
				}
			}
			for pos := range r.chunks {
				if !slices.Contains(want, pos) {
					tell(pos, "too many")
				}
			}
		}})
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			return b.String() + ", never ticked"
		}
	}
	return b.String()
}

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

// TestTouchedChunk checks a chunk of the view past the ring is not loaded by a plain read, is
// loaded, unticked, when something reaches it, and is let go once it leaves the view.
func TestTouchedChunk(t *testing.T) {
	reg := vanillaRegistry(t)
	d, db := openDim(t, reg, t.TempDir())
	defer func() { _ = db.Close() }()
	defer func() { _ = d.Close() }()
	v := d.AddViewer(func(packet.Packet) {}, func() {})
	defer v.Close()
	const radius = 8
	v.Move(mcdb.ChunkPos{}, radius)
	held := len(heldChunks(d.conf.SimulationDistance, radius))
	waitFor(t, "the zone and its ring", func() bool { return loadedChunks(d) == held })
	far := mcdb.ChunkPos{7, 0}
	// loaded reports whether the far chunk is loaded and, if so, not ticking.
	loaded := func() (in, unticked bool) {
		done := make(chan [2]bool, 1)
		if !d.RunIfLoaded(far, func(r *Region) {
			ticking, ok := r.ChunkTicked(far)
			done <- [2]bool{ok, !ticking}
		}) {
			return false, false
		}
		got := <-done
		return got[0], got[1]
	}
	for range 3 {
		runAt(t, d, mcdb.ChunkPos{}, func(r *Region) {
			if _, ok := r.Block(cube.Pos{7*16 + 3, 64, 5}, 0); ok {
				t.Error("the chunk past the ring is loaded before anything reached it")
			}
		})
	}
	// Two more ticks: a chunk the reads had reached would be loading by now.
	runAt(t, d, mcdb.ChunkPos{}, func(*Region) {})
	runAt(t, d, mcdb.ChunkPos{}, func(*Region) {})
	if in, _ := loaded(); in {
		t.Fatal("a plain read past the ring loaded the chunk")
	}
	runAt(t, d, mcdb.ChunkPos{}, func(r *Region) {
		if r.SetBlock(cube.Pos{7*16 + 3, 64, 5}, 0, reg.Blocks.Air()) {
			t.Error("a write past the ring found the chunk loaded")
		}
	})
	waitFor(t, "the reached chunk", func() bool {
		in, unticked := loaded()
		return in && unticked
	})
	waitFor(t, "the zone, its ring and the reached chunk alone", func() bool { return loadedChunks(d) == held+1 })
	v.Move(mcdb.ChunkPos{-2, 0}, radius)
	waitFor(t, "the reached chunk to unload", func() bool {
		in, _ := loaded()
		return !in
	})
}

// TestReachAhead checks an entity that ticks anywhere, flying out of the simulation zone at an
// arrow's speed, finds every chunk of the view on its way loaded and is never stopped.
func TestReachAhead(t *testing.T) {
	reg := vanillaRegistry(t)
	d, db := openDim(t, reg, t.TempDir())
	defer func() { _ = db.Close() }()
	defer func() { _ = d.Close() }()
	v := d.AddViewer(func(packet.Packet) {}, func() {})
	defer v.Close()
	const radius = 8
	v.Move(mcdb.ChunkPos{}, radius)
	waitFor(t, "the zone and its ring", func() bool {
		return loadedChunks(d) == len(heldChunks(d.conf.SimulationDistance, radius))
	})
	var mu sync.Mutex
	stopped, end := 0, false
	d.AddEntity(EntityConfig{
		UniqueID: 9, RuntimeID: 9, Pos: mgl32.Vec3{40, 0, 14}, TickAnywhere: true,
		Input: func(e *Entity) {
			mu.Lock()
			defer mu.Unlock()
			if end {
				return
			}
			pos := e.Position()
			if pos[0] >= 8*16+8 {
				end = true
				return
			}
			if !e.Apply(Movement{Pos: pos.Add(mgl32.Vec3{3, 0, 0})}) {
				stopped++
			}
		},
	})
	waitFor(t, "the entity to fly out", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return end
	})
	if stopped > 0 {
		t.Errorf("stopped %d ticks at chunks still loading", stopped)
	}
	// It flew 2 blocks from the next row of chunks: a burst where it lands finds that row too
	// (chunk 8, 1 is out of the view).
	beside := mcdb.ChunkPos{7, 1}
	waitFor(t, "the chunk beside where it landed", func() bool {
		done := make(chan bool, 1)
		if !d.RunIfLoaded(beside, func(r *Region) { done <- r.ChunkLoaded(beside) }) {
			return false
		}
		return <-done
	})
}

// TestBlastReachesRing checks the farthest block a TNT blast in the outermost chunk of the
// simulation zone can change (its rays reach about 7 blocks) is in a loaded chunk at once: TNT
// does not tick past the zone, so the ring is all a blast needs, with nothing to load ahead.
func TestBlastReachesRing(t *testing.T) {
	reg := vanillaRegistry(t)
	d, db := openDim(t, reg, t.TempDir())
	defer func() { _ = db.Close() }()
	defer func() { _ = d.Close() }()
	v := d.AddViewer(func(packet.Packet) {}, func() {})
	defer v.Close()
	const radius = 8
	v.Move(mcdb.ChunkPos{}, radius)
	waitFor(t, "the zone and its ring", func() bool {
		return loadedChunks(d) == len(heldChunks(d.conf.SimulationDistance, radius))
	})
	sim := int(d.conf.SimulationDistance)
	for _, pos := range []cube.Pos{{sim*16 + 15 + 7, 64, 3}, {3, 64, sim*16 + 15 + 7}, {-sim*16 - 7, 64, 3}} {
		runAt(t, d, mcdb.ChunkPos{}, func(r *Region) {
			if !r.SetBlock(pos, 0, reg.Blocks.Air()) {
				t.Errorf("a blast from the zone's edge found no chunk at %v", pos)
			}
		})
	}
}

// TestBlastFromTickingAreaEdge checks that a chunk beside a ticking area, in a player's view
// but past the player's own ring, is loaded and unticked, so a blast at the area's edge changes
// it at once, as on BDS (measured on 1.26.70: a TNT in a ticking area broke the blocks of the
// next chunk in the view at once). One in no view stays unloaded.
func TestBlastFromTickingAreaEdge(t *testing.T) {
	reg := vanillaRegistry(t)
	d, db := openDim(t, reg, t.TempDir())
	defer func() { _ = db.Close() }()
	defer func() { _ = d.Close() }()
	v := d.AddViewer(func(packet.Packet) {}, func() {})
	defer v.Close()
	v.Move(mcdb.ChunkPos{}, 12)
	near := d.NewAreaHold(HolderTickingArea)
	defer near.Release()
	near.MoveBox(160, 16, 175, 31)
	far := d.NewAreaHold(HolderTickingArea)
	defer far.Release()
	far.MoveBox(480, 16, 495, 31)
	loaded := func(at mcdb.ChunkPos, pos cube.Pos) bool {
		ok := false
		runAt(t, d, at, func(r *Region) { _, ok = r.Block(pos, 0) })
		return ok
	}
	waitFor(t, "the chunk beside the ticking area", func() bool {
		return loaded(mcdb.ChunkPos{10, 1}, cube.Pos{159, 64, 20})
	})
	runAt(t, d, mcdb.ChunkPos{10, 1}, func(r *Region) {
		if !r.SetBlock(cube.Pos{159, 64, 20}, 0, reg.Blocks.Air()) {
			t.Errorf("a blast from the ticking area's edge found no chunk beside it")
		}
	})
	if loaded(mcdb.ChunkPos{30, 1}, cube.Pos{479, 64, 20}) {
		t.Errorf("a chunk beside a ticking area out of every view was loaded")
	}
}

// TestBlastIntoDeclaredArea checks that a chunk beside a ticking area that no player sees but a
// declared area covers (a player's spawn point, what a map follows) is loaded, unticked, as on
// BDS, where those areas are loaded: a blast at the ticking area's edge changes it at once. One
// in no area stays unloaded.
func TestBlastIntoDeclaredArea(t *testing.T) {
	reg := vanillaRegistry(t)
	d, db := openDim(t, reg, t.TempDir())
	defer func() { _ = db.Close() }()
	defer func() { _ = d.Close() }()
	spawn := d.NewAreaHold(HolderSpawn)
	defer spawn.Release()
	spawn.MoveAround(160, 20, 112)
	near := d.NewAreaHold(HolderTickingArea)
	defer near.Release()
	near.MoveBox(160, 16, 175, 31)
	far := d.NewAreaHold(HolderTickingArea)
	defer far.Release()
	far.MoveBox(480, 16, 495, 31)
	loaded := func(at mcdb.ChunkPos, pos cube.Pos) bool {
		ok := false
		runAt(t, d, at, func(r *Region) { _, ok = r.Block(pos, 0) })
		return ok
	}
	waitFor(t, "the chunk beside the ticking area", func() bool {
		return loaded(mcdb.ChunkPos{10, 1}, cube.Pos{159, 64, 20})
	})
	runAt(t, d, mcdb.ChunkPos{10, 1}, func(r *Region) {
		if !r.SetBlock(cube.Pos{159, 64, 20}, 0, reg.Blocks.Air()) {
			t.Errorf("a blast from the ticking area's edge found no chunk beside it")
		}
	})
	if loaded(mcdb.ChunkPos{30, 1}, cube.Pos{479, 64, 20}) {
		t.Errorf("a chunk beside a ticking area out of every area was loaded")
	}
}

// slowGenerator holds back the chunks of a section until told to go on.
type slowGenerator struct {
	Generator
	in, out chan struct{}
}

func (g slowGenerator) Generate(pos mcdb.ChunkPos, c *chunk.Chunk) error {
	if pos == (mcdb.ChunkPos{2, 2}) {
		g.in <- struct{}{}
		<-g.out
	}
	return g.Generator.Generate(pos, c)
}

// TestLeaveWhileLoading has a player leave a section while a chunk of it loads and come back
// after the load ended with nobody there to take it: the chunk is loaded again.
func TestLeaveWhileLoading(t *testing.T) {
	g := slowGenerator{in: make(chan struct{}, 8), out: make(chan struct{}, 8)}
	d, db := openDimWith(t, vanillaRegistry(t), t.TempDir(), func(c *Config) {
		g.Generator = c.Generator
		c.Generator = g
		c.DiscardGenerated = true
	})
	defer func() { _ = db.Close() }()
	defer func() { _ = d.Close() }()
	v := d.AddViewer(func(packet.Packet) {}, func() {})
	defer v.Close()
	const radius = 6
	v.Move(mcdb.ChunkPos{}, radius)
	<-g.in
	v.Move(mcdb.ChunkPos{-9, 0}, radius)
	gone := func() bool {
		d.mu.Lock()
		defer d.mu.Unlock()
		_, ok := d.sections[d.sectionOf(mcdb.ChunkPos{2, 2})]
		return !ok
	}
	waitFor(t, "the section to be left", gone)
	g.out <- struct{}{}
	waitFor(t, "the load to end", func() bool {
		d.pool.mu.Lock()
		defer d.pool.mu.Unlock()
		_, ok := d.pool.chains[mcdb.ChunkPos{2, 2}]
		return !ok
	})
	for range 4 {
		g.out <- struct{}{}
	}
	v.Move(mcdb.ChunkPos{}, radius)
	waitFor(t, "every chunk to load again", func() bool { return loadedChunks(d) == len(heldChunks(d.conf.SimulationDistance, radius)) })
}
