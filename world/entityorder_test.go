package world

import (
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/mcdb"
)

// orderWorld counts, for entities in one ticking chunk, the order their Input and Flight ran in.
type orderWorld struct {
	t *testing.T
	d *Dimension
	// ticks is the chunk; the next one east is loaded and does not tick.
	ticks           mcdb.ChunkPos
	inputs, flights []uint64
}

// openOrderWorld opens an orderWorld whose lists of entities and projectiles are longer than
// any tick's count of entities, as after many came and went: the projectiles then fly in the
// order of the entities' ticks (Region.flightOrder).
func openOrderWorld(t *testing.T) *orderWorld {
	t.Helper()
	d, db := openDim(t, vanillaRegistry(t), t.TempDir())
	t.Cleanup(func() { _ = db.Close() })
	t.Cleanup(func() { _ = d.Close() })
	w := &orderWorld{t: t, d: d, ticks: mcdb.ChunkPos{4, 0}}
	d.KeepLoaded(Chunks(mcdb.ChunkPos{5, 0}), false)
	d.KeepLoaded(Chunks(w.ticks), true)
	waitFor(t, "the ticking chunk", func() bool {
		ok := false
		w.run(func(r *Region) { ok, _ = r.ChunkTicked(w.ticks) })
		return ok
	})
	for _, l := range []*slotList{&w.d.sched.owners, &w.d.sched.flyers} {
		l.mu.Lock()
		l.size += 100
		l.mu.Unlock()
	}
	return w
}

// run runs fn in the region of the chunk.
func (w *orderWorld) run(fn func(r *Region)) { w.t.Helper(); runAt(w.t, w.d, w.ticks, fn) }

// pass waits for a few whole ticks.
func (w *orderWorld) pass() {
	w.t.Helper()
	for range 5 {
		w.run(func(*Region) {})
	}
}

// add adds an entity of the runtime ID at x to the world.
func (w *orderWorld) add(id uint64, x float32) *Entity {
	return w.d.AddEntity(EntityConfig{
		UniqueID: int64(id), RuntimeID: id, Pos: mgl32.Vec3{x, 0, 8.5},
		Input:  func(e *Entity) { w.inputs = append(w.inputs, e.RuntimeID()) },
		Flight: func(e *Entity) { w.flights = append(w.flights, e.RuntimeID()) },
	})
}

// check waits for one whole tick and compares its order with want, the order of coming into the
// chunk: Flight runs in it, and Input from the newest to the oldest entity.
func (w *orderWorld) check(what string, want ...uint64) {
	w.t.Helper()
	var inputs, flights []uint64
	w.run(func(*Region) { w.inputs, w.flights = nil, nil })
	w.run(func(*Region) { inputs, flights = slices.Clone(w.inputs), slices.Clone(w.flights) })
	n := len(want)
	if len(inputs) < n || len(flights) < n {
		w.t.Fatalf("%s: ran inputs %v and flights %v", what, inputs, flights)
	}
	if !slices.Equal(flights[:n], want) {
		w.t.Errorf("%s: flights ran in order %v, want %v", what, flights, want)
	}
	slices.Sort(want)
	slices.Reverse(want)
	if !slices.Equal(inputs[:n], want) {
		w.t.Errorf("%s: inputs ran in order %v, want %v", what, inputs, want)
	}
}

// TestEntityOrder checks the order entities of a chunk tick in: that of their coming into the
// chunk, kept while they move about in it and when the region is rebuilt, and last again for one
// that left and came back.
func TestEntityOrder(t *testing.T) {
	w := openOrderWorld(t)
	first := w.add(3, 65)
	w.run(func(*Region) {})
	w.add(1, 66)
	w.run(func(*Region) {})
	w.add(2, 67)
	w.pass()
	w.check("as added", 3, 1, 2)
	w.run(func(*Region) { first.Apply(Movement{Pos: mgl32.Vec3{70, 0, 8.5}}) })
	w.check("after a move in the chunk", 3, 1, 2)
	w.run(func(r *Region) {
		// What a merge or split of regions does with each entity, in runtime ID order.
		for _, e := range slices.Clone(r.entities) {
			r.unindex(e)
			r.indexChunk(e)
		}
	})
	w.check("after a region change", 3, 1, 2)
	w.run(func(*Region) { first.Apply(Movement{Pos: mgl32.Vec3{81, 0, 8.5}, Teleport: true}) })
	w.pass()
	w.check("with one in the next chunk", 1, 2)
	w.run(func(*Region) { first.Apply(Movement{Pos: mgl32.Vec3{70, 0, 8.5}, Teleport: true}) })
	w.pass()
	w.check("after it came back", 1, 2, 3)
}

// TestLoadedOrder checks that entities loaded with a chunk fly the last saved first, and are
// saved in the order they were loaded in.
func TestLoadedOrder(t *testing.T) {
	w := openOrderWorld(t)
	w.add(1, 66)
	w.pass()
	w.d.SetEntityLoader(func(r *Region, pos mcdb.ChunkPos, saved chunk.Entity) bool {
		id := uint64(saved.ID) //nolint:gosec // a small test ID
		r.AddLoadedEntity(pos, EntityConfig{
			UniqueID: saved.ID, RuntimeID: id, Pos: mgl32.Vec3{68, 0, 8.5}, Actor: true,
			Save:   func(*Entity) (chunk.Entity, bool) { return saved, true },
			Input:  func(e *Entity) { w.inputs = append(w.inputs, e.RuntimeID()) },
			Flight: func(e *Entity) { w.flights = append(w.flights, e.RuntimeID()) },
		})
		return true
	})
	var saved []chunk.Entity
	w.run(func(r *Region) {
		c := r.chunks[w.ticks]
		c.col.Entities = []chunk.Entity{{ID: 2, Data: map[string]any{}}, {ID: 3, Data: map[string]any{}}, {ID: 4, Data: map[string]any{}}}
		r.loadEntities(c)
		saved, _ = r.entitiesToSave(c)
	})
	if len(saved) != 3 || saved[0].ID != 2 || saved[2].ID != 4 {
		t.Errorf("saved %+v, want 2, 3, 4", saved)
	}
	w.check("loaded", 1, 4, 3, 2)
}

// TestSavedEntitiesNotShared saves a chunk whose entities still wait for it to tick, then wakes them, and
// checks that the save keeps them as they were and that what the store writes in them stays there.
func TestSavedEntitiesNotShared(t *testing.T) {
	w := openOrderWorld(t)
	w.add(1, 66)
	w.pass()
	const taken, left, lost = 2, 3, "lost"
	w.d.SetEntityLoader(func(_ *Region, _ mcdb.ChunkPos, saved chunk.Entity) bool { return saved.ID == taken })
	w.run(func(r *Region) {
		c := &Chunk{d: w.d, r: r, pos: mcdb.ChunkPos{w.ticks[0] + 1, w.ticks[1]}, col: &chunk.Column{}}
		c.col.Entities = []chunk.Entity{{ID: taken, Data: map[string]any{}}, {ID: left, Data: map[string]any{}}}
		saved, _ := r.entitiesToSave(c)
		saved[1].Data[lost] = true
		r.loadEntities(c)
		if len(saved) != 2 || saved[0].ID != taken || saved[1].ID != left {
			t.Errorf("the save has %+v once the chunk woke, want %d and %d", saved, taken, left)
		}
		if len(c.col.Entities) != 1 || c.col.Entities[0].Data[lost] != nil {
			t.Errorf("the chunk has %+v, want %d as it was", c.col.Entities, left)
		}
	})
}
