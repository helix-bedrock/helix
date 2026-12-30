package world_test

import (
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/internal/inside"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/internal/testwait"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// TestSimulationEdge checks the ring of chunks beside a simulation zone is loaded but not ticked, and
// that a saved entity there comes into the world when its chunk first ticks, then is there
// whenever the chunk is loaded until it left every view.
func TestSimulationEdge(t *testing.T) {
	reg := regtest.Vanilla(t)
	d := regiontest.OpenFlat(t, reg, nil)
	edge := mcdb.ChunkPos{5, 0}
	save := func(*world.Entity) (chunk.Entity, bool) {
		return chunk.Entity{ID: 7, Data: map[string]any{"identifier": "minecraft:cow"}}, true
	}
	d.SetEntityLoader(func(r *world.Region, pos mcdb.ChunkPos, saved chunk.Entity) bool {
		if saved.ID == 7 {
			r.AddLoadedEntity(pos, world.EntityConfig{Pos: mgl32.Vec3{88, 0, 8}, UniqueID: 7, RuntimeID: 7, Save: save})
		}
		return saved.ID == 7
	})
	d.SetEntityLook(func(*world.Entity, *world.Seen, bool) {})
	ticket := d.KeepLoaded(world.Chunks(edge), false)
	regiontest.Run(d, edge, func(r *world.Region) {
		r.AddLoadedEntity(edge, world.EntityConfig{Pos: mgl32.Vec3{88, 0, 8}, UniqueID: 7, RuntimeID: 7, Save: save})
	})
	ticket.Release()
	// The region's own answer, not its published stats, which may still be from before the load.
	regiontest.Poll(t, "the chunk to unload", func() bool {
		done := make(chan bool, 1)
		if !d.RunIfLoaded(edge, func(r *world.Region) { done <- r.ChunkLoaded(edge) }) {
			return true
		}
		return !<-done
	})
	// forgotten waits until the released cow is forgotten, as no player sees its chunk.
	forgotten := func() { regiontest.Poll(t, "the entity to be forgotten", func() bool { return d.RestingCount() == 0 }) }
	forgotten()

	v := d.AddViewer(func(packet.Packet) {}, func() {})
	defer v.Close()
	const radius = 8
	// look reports the edge chunk without holding it: whether it is loaded, ticking, and how
	// many entities are there.
	look := func() (loaded, ticking bool, n int) {
		done := make(chan struct{})
		if !d.RunIfLoaded(edge, func(r *world.Region) {
			ticking, loaded = r.ChunkTicked(edge)
			n = len(regiontest.EntitiesIn(r, edge))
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
		regiontest.Poll(t, "the edge chunk", func() bool {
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
	held := heldChunks(d.SimulationDistance(), radius)
	for deadline := time.Now().Add(testwait.Limit); regiontest.LoadedChunks(d) != len(held); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%d chunks loaded, want the zone and its ring, %d:%s", regiontest.LoadedChunks(d), len(held), d.Inside(inside.Open()).Report(v, held))
		}
	}
}

// TestSetSimulationDistance checks the zone of a player who stands still grows and shrinks to a
// changed distance, with its ring, and that what left it is no longer ticked.
func TestSetSimulationDistance(t *testing.T) {
	d := regiontest.OpenFlat(t, regtest.Vanilla(t), nil)
	v := d.AddViewer(func(packet.Packet) {}, func() {})
	defer v.Close()
	const radius = 10
	v.Move(mcdb.ChunkPos{}, radius)
	start := d.SimulationDistance()
	for _, sim := range []int32{start, start + 3, start + 1, start} {
		d.SetSimulationDistance(sim)
		held := heldChunks(sim, radius)
		regiontest.Poll(t, "the zone to follow the distance", func() bool { return regiontest.LoadedChunks(d) == len(held) })
		for x := range int32(radius) {
			ticked := make(chan bool, 1)
			pos := mcdb.ChunkPos{x, 0}
			got := d.RunIfLoaded(pos, func(r *world.Region) {
				ticking, _ := r.ChunkTicked(pos)
				ticked <- ticking
			}) && <-ticked
			if want := x <= sim; got != want {
				t.Errorf("distance %d: the chunk %d away ticks: %t, want %t", sim, x, got, want)
			}
		}
	}
}

// TestUntickedTicketKeepsAsleep checks a chunk loaded only by a ticket that does not tick it
// keeps its saved entities out of the world until something ticks it.
func TestUntickedTicketKeepsAsleep(t *testing.T) {
	reg := regtest.Vanilla(t)
	d := regiontest.OpenFlat(t, reg, nil)
	pos := mcdb.ChunkPos{5, 0}
	save := func(*world.Entity) (chunk.Entity, bool) {
		return chunk.Entity{ID: 7, Data: map[string]any{"identifier": "minecraft:cow"}}, true
	}
	d.SetEntityLoader(func(r *world.Region, at mcdb.ChunkPos, saved chunk.Entity) bool {
		if saved.ID == 7 {
			r.AddLoadedEntity(at, world.EntityConfig{Pos: mgl32.Vec3{88, 0, 8}, UniqueID: 7, RuntimeID: 7, Save: save})
		}
		return saved.ID == 7
	})
	ticket := d.KeepLoaded(world.Chunks(pos), false)
	regiontest.Run(d, pos, func(r *world.Region) {
		r.AddLoadedEntity(pos, world.EntityConfig{Pos: mgl32.Vec3{88, 0, 8}, UniqueID: 7, RuntimeID: 7, Save: save})
	})
	ticket.Release()
	// count is the chunk's entities, or -1 while it is not loaded.
	count := func() int {
		done := make(chan int, 1)
		if !d.RunIfLoaded(pos, func(r *world.Region) {
			if !r.ChunkLoaded(pos) {
				done <- -1
				return
			}
			done <- len(regiontest.EntitiesIn(r, pos))
		}) {
			return -1
		}
		return <-done
	}
	regiontest.Poll(t, "the chunk to unload", func() bool { return count() < 0 })
	frozen := d.KeepLoaded(world.Chunks(pos), false)
	defer frozen.Release()
	regiontest.Poll(t, "the chunk to load", func() bool { return count() >= 0 })
	for range 3 {
		regiontest.Run(d, pos, func(*world.Region) {})
	}
	if n := count(); n != 0 {
		t.Fatalf("an unticked ticket woke %d saved entities of a chunk that never ticked", n)
	}
	ticking := d.KeepLoaded(world.Chunks(pos), true)
	defer ticking.Release()
	regiontest.Poll(t, "a ticking ticket to wake the entity", func() bool { return count() == 1 })
}

// heldChunks are the chunks a lone viewer at chunk 0, 0 with view radius radius keeps
// loaded: its simulation zone of radius sim and the ring of chunks beside it in the view.
func heldChunks(sim, radius int32) []mcdb.ChunkPos {
	zone := world.InsideZone(inside.Open(), mcdb.ChunkPos{}, sim)
	held := slices.Clone(zone)
	for x := -radius; x <= radius; x++ {
		for z := -radius; z <= radius; z++ {
			pos := mcdb.ChunkPos{x, z}
			if slices.Contains(zone, pos) || x*x+z*z > radius*radius {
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

// mobMaker is a generator of one mob a chunk, which it no longer knows once asked: RestoreMobs
// makes it again.
type mobMaker struct {
	world.Generator
	mu       sync.Mutex
	restored map[mcdb.ChunkPos]int
}

func (m *mobMaker) TakeMobs(mcdb.ChunkPos) ([]world.GeneratedMob, bool) { return nil, false }

func (m *mobMaker) RestoreMobs(pos mcdb.ChunkPos) []world.GeneratedMob {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.restored[pos]++
	return make([]world.GeneratedMob, 1)
}

// populated is a Spawner counting the generated mobs each chunk's first tick finds.
type populated struct {
	mu   sync.Mutex
	mobs map[mcdb.ChunkPos]int
}

func (*populated) SpawnTick(*world.Region, mcdb.ChunkPos) {}

func (p *populated) PopulationSpawn(r *world.Region, pos mcdb.ChunkPos) {
	n := len(r.GeneratedMobs(pos))
	p.mu.Lock()
	defer p.mu.Unlock()
	p.mobs[pos] += n
}

// TestGeneratedMobsAtFirstTick checks a chunk read from the store that never ticked has its
// generated mobs made again for its first tick, once, and not for being loaded alone.
func TestGeneratedMobsAtFirstTick(t *testing.T) {
	gen := &mobMaker{restored: map[mcdb.ChunkPos]int{}}
	sp := &populated{mobs: map[mcdb.ChunkPos]int{}}
	reg := regtest.Vanilla(t)
	stone, _ := reg.Blocks.Block(blockname.Stone)
	d := regiontest.OpenFlat(t, reg, func(c *world.Config) {
		gen.Generator, c.Generator, c.Spawner = c.Generator, gen, sp
	})
	pos := mcdb.ChunkPos{3, 3}
	load := func() *world.Ticket {
		ticket := d.KeepLoaded(world.Chunks(pos), false)
		regiontest.Run(d, pos, func(*world.Region) {})
		return ticket
	}
	unload := func(ticket *world.Ticket) {
		ticket.Release()
		regiontest.Poll(t, "the chunk to unload", func() bool { return regiontest.LoadedChunks(d) == 0 })
	}
	count := func(m map[mcdb.ChunkPos]int, mu *sync.Mutex) int {
		mu.Lock()
		defer mu.Unlock()
		return m[pos]
	}
	ticket := load()
	regiontest.Run(d, pos, func(r *world.Region) { r.SetBlock(cube.Pos{int(pos[0]) * 16, 100, int(pos[1]) * 16}, 0, stone) }) // changed, so it is saved
	unload(ticket)
	ticket = load()
	if n := count(gen.restored, &gen.mu); n != 0 {
		t.Errorf("loading made the mobs again %d times", n)
	}
	unload(ticket)
	for range 2 {
		ticket = d.KeepLoaded(world.Chunks(pos), true)
		regiontest.Poll(t, "the first tick", func() bool { return count(sp.mobs, &sp.mu) == 1 })
		regiontest.Poll(t, "the chunk to tick", func() bool {
			ticking := false
			regiontest.Run(d, pos, func(r *world.Region) { ticking, _ = r.ChunkTicked(pos) })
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

// TestGeneratedMobsTaken checks a chunk just generated gets its mobs though someone else, a view
// that made the same chunk, had the generator give them away before its first tick.
func TestGeneratedMobsTaken(t *testing.T) {
	gen := &mobMaker{restored: map[mcdb.ChunkPos]int{}}
	sp := &populated{mobs: map[mcdb.ChunkPos]int{}}
	d := regiontest.OpenFlat(t, regtest.Vanilla(t), func(c *world.Config) {
		gen.Generator, c.Generator, c.Spawner = c.Generator, gen, sp
	})
	pos := mcdb.ChunkPos{3, 3}
	ticket := d.KeepLoaded(world.Chunks(pos), true)
	defer ticket.Release()
	regiontest.Poll(t, "the mob at the first tick", func() bool {
		sp.mu.Lock()
		defer sp.mu.Unlock()
		return sp.mobs[pos] == 1
	})
}

// TestTouchedChunk checks a chunk of the view past the ring is not loaded by a plain read, is
// loaded, unticked, when something reaches it, and is let go once it leaves the view.
func TestTouchedChunk(t *testing.T) {
	reg := regtest.Vanilla(t)
	d := regiontest.OpenFlat(t, reg, nil)
	v := d.AddViewer(func(packet.Packet) {}, func() {})
	defer v.Close()
	const radius = 8
	v.Move(mcdb.ChunkPos{}, radius)
	held := len(heldChunks(d.SimulationDistance(), radius))
	regiontest.Poll(t, "the zone and its ring", func() bool { return regiontest.LoadedChunks(d) == held })
	far := mcdb.ChunkPos{7, 0}
	// loaded reports whether the far chunk is loaded and, if so, not ticking.
	loaded := func() (in, unticked bool) {
		done := make(chan [2]bool, 1)
		if !d.RunIfLoaded(far, func(r *world.Region) {
			ticking, ok := r.ChunkTicked(far)
			done <- [2]bool{ok, !ticking}
		}) {
			return false, false
		}
		got := <-done
		return got[0], got[1]
	}
	for range 3 {
		regiontest.Run(d, mcdb.ChunkPos{}, func(r *world.Region) {
			if _, ok := r.Block(cube.Pos{7*16 + 3, 64, 5}, 0); ok {
				t.Error("the chunk past the ring is loaded before anything reached it")
			}
		})
	}
	// Two more ticks: a chunk the reads had reached would be loading by now.
	regiontest.Run(d, mcdb.ChunkPos{}, func(*world.Region) {})
	regiontest.Run(d, mcdb.ChunkPos{}, func(*world.Region) {})
	if in, _ := loaded(); in {
		t.Fatal("a plain read past the ring loaded the chunk")
	}
	regiontest.Run(d, mcdb.ChunkPos{}, func(r *world.Region) {
		if r.SetBlock(cube.Pos{7*16 + 3, 64, 5}, 0, reg.Blocks.Air()) {
			t.Error("a write past the ring found the chunk loaded")
		}
	})
	regiontest.Poll(t, "the reached chunk", func() bool {
		in, unticked := loaded()
		return in && unticked
	})
	regiontest.Poll(t, "the zone, its ring and the reached chunk alone", func() bool { return regiontest.LoadedChunks(d) == held+1 })
	v.Move(mcdb.ChunkPos{-2, 0}, radius)
	regiontest.Poll(t, "the reached chunk to unload", func() bool {
		in, _ := loaded()
		return !in
	})
}

// TestReachAhead checks an entity that ticks anywhere, flying out of the simulation zone at an
// arrow's speed, finds every chunk of the view on its way loaded and is never stopped.
func TestReachAhead(t *testing.T) {
	reg := regtest.Vanilla(t)
	d := regiontest.OpenFlat(t, reg, nil)
	v := d.AddViewer(func(packet.Packet) {}, func() {})
	defer v.Close()
	const radius = 8
	v.Move(mcdb.ChunkPos{}, radius)
	regiontest.Poll(t, "the zone and its ring", func() bool {
		return regiontest.LoadedChunks(d) == len(heldChunks(d.SimulationDistance(), radius))
	})
	var mu sync.Mutex
	stopped, end := 0, false
	d.AddEntity(world.EntityConfig{
		UniqueID: 9, RuntimeID: 9, Pos: mgl32.Vec3{40, 0, 14}, TickAnywhere: true,
		Input: func(e *world.Entity) {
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
			if !e.Apply(world.Movement{Pos: pos.Add(mgl32.Vec3{3, 0, 0})}) {
				stopped++
			}
		},
	})
	regiontest.Poll(t, "the entity to fly out", func() bool {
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
	regiontest.Poll(t, "the chunk beside where it landed", func() bool {
		done := make(chan bool, 1)
		if !d.RunIfLoaded(beside, func(r *world.Region) { done <- r.ChunkLoaded(beside) }) {
			return false
		}
		return <-done
	})
}

// TestBlastReachesRing checks the farthest block a TNT blast in the outermost chunk of the
// simulation zone can change (its rays reach about 7 blocks) is in a loaded chunk at once: TNT
// does not tick past the zone, so the ring is all a blast needs, with nothing to load ahead.
func TestBlastReachesRing(t *testing.T) {
	reg := regtest.Vanilla(t)
	d := regiontest.OpenFlat(t, reg, nil)
	v := d.AddViewer(func(packet.Packet) {}, func() {})
	defer v.Close()
	const radius = 8
	v.Move(mcdb.ChunkPos{}, radius)
	regiontest.Poll(t, "the zone and its ring", func() bool {
		return regiontest.LoadedChunks(d) == len(heldChunks(d.SimulationDistance(), radius))
	})
	sim := int(d.SimulationDistance())
	for _, pos := range []cube.Pos{{sim*16 + 15 + 7, 64, 3}, {3, 64, sim*16 + 15 + 7}, {-sim*16 - 7, 64, 3}} {
		regiontest.Run(d, mcdb.ChunkPos{}, func(r *world.Region) {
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
	reg := regtest.Vanilla(t)
	d := regiontest.OpenFlat(t, reg, nil)
	v := d.AddViewer(func(packet.Packet) {}, func() {})
	defer v.Close()
	v.Move(mcdb.ChunkPos{}, 12)
	near := d.NewAreaHold(world.HolderTickingArea)
	defer near.Release()
	near.MoveBox(160, 16, 175, 31)
	far := d.NewAreaHold(world.HolderTickingArea)
	defer far.Release()
	far.MoveBox(480, 16, 495, 31)
	loaded := func(at mcdb.ChunkPos, pos cube.Pos) bool {
		ok := false
		regiontest.Run(d, at, func(r *world.Region) { _, ok = r.Block(pos, 0) })
		return ok
	}
	regiontest.Poll(t, "the chunk beside the ticking area", func() bool {
		return loaded(mcdb.ChunkPos{10, 1}, cube.Pos{159, 64, 20})
	})
	regiontest.Run(d, mcdb.ChunkPos{10, 1}, func(r *world.Region) {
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
	reg := regtest.Vanilla(t)
	d := regiontest.OpenFlat(t, reg, nil)
	spawn := d.NewAreaHold(world.HolderSpawn)
	defer spawn.Release()
	spawn.MoveAround(160, 20, 112)
	near := d.NewAreaHold(world.HolderTickingArea)
	defer near.Release()
	near.MoveBox(160, 16, 175, 31)
	far := d.NewAreaHold(world.HolderTickingArea)
	defer far.Release()
	far.MoveBox(480, 16, 495, 31)
	loaded := func(at mcdb.ChunkPos, pos cube.Pos) bool {
		ok := false
		regiontest.Run(d, at, func(r *world.Region) { _, ok = r.Block(pos, 0) })
		return ok
	}
	regiontest.Poll(t, "the chunk beside the ticking area", func() bool {
		return loaded(mcdb.ChunkPos{10, 1}, cube.Pos{159, 64, 20})
	})
	regiontest.Run(d, mcdb.ChunkPos{10, 1}, func(r *world.Region) {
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
	world.Generator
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
	d := regiontest.OpenFlat(t, regtest.Vanilla(t), func(c *world.Config) {
		g.Generator = c.Generator
		c.Generator = g
		c.DiscardGenerated = true
	})
	v := d.AddViewer(func(packet.Packet) {}, func() {})
	defer v.Close()
	const radius = 6
	v.Move(mcdb.ChunkPos{}, radius)
	<-g.in
	v.Move(mcdb.ChunkPos{-9, 0}, radius)
	held := mcdb.ChunkPos{2, 2} // the one the generator holds back
	gone := func() bool { return d.RegionIDAt(held) == 0 }
	regiontest.Poll(t, "the section to be left", gone)
	g.out <- struct{}{}
	regiontest.Poll(t, "the load to end", func() bool { return !d.Inside(inside.Open()).Loading(held) })
	for range 4 {
		g.out <- struct{}{}
	}
	v.Move(mcdb.ChunkPos{}, radius)
	regiontest.Poll(t, "every chunk to load again", func() bool { return regiontest.LoadedChunks(d) == len(heldChunks(d.SimulationDistance(), radius)) })
}
