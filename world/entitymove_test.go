package world

import (
	"sync"
	"sync/atomic"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/mcdb"
)

// strayWorld is a dimension with one loaded chunk that does not tick (still) beside one that
// does (ticks), for the entities something moves between them.
type strayWorld struct {
	t            *testing.T
	d            *Dimension
	still, ticks mcdb.ChunkPos
	stillTicket  *Ticket
	thinks       atomic.Int64
	mu           sync.Mutex
	sent         []mgl32.Vec3
}

// openStrayWorld opens a strayWorld whose dimension runs on sched, nil for its own.
func openStrayWorld(t *testing.T, dir string, sched *Scheduler) *strayWorld {
	t.Helper()
	d, db := openDimWith(t, vanillaRegistry(t), dir, func(c *Config) { c.Scheduler = sched })
	t.Cleanup(func() { _ = db.Close() })
	t.Cleanup(func() { _ = d.Close() })
	w := &strayWorld{t: t, d: d, still: mcdb.ChunkPos{5, 0}, ticks: mcdb.ChunkPos{4, 0}}
	w.stillTicket = d.KeepLoaded(Chunks(w.still), false)
	ticking := d.KeepLoaded(Chunks(w.ticks), true)
	t.Cleanup(ticking.Release)
	waitFor(t, "the ticking chunk", func() bool {
		ok := false
		w.run(func(r *Region) { ok, _ = r.ChunkTicked(w.ticks) })
		return ok
	})
	return w
}

// run runs fn in the region of both chunks.
func (w *strayWorld) run(fn func(r *Region)) { w.t.Helper(); runAt(w.t, w.d, w.still, fn) }

// pass waits for a few whole ticks.
func (w *strayWorld) pass() {
	w.t.Helper()
	for range 5 {
		w.run(func(*Region) {})
	}
}

// config is an entity at x that counts its ticks and notes the moves sent for it.
func (w *strayWorld) config(x float32) EntityConfig {
	return EntityConfig{
		UniqueID: 7, RuntimeID: 7, Pos: mgl32.Vec3{x, 0, 8.5}, Actor: true,
		Think: func(*Entity) { w.thinks.Add(1) },
		Move: func(e *Entity) packet.Packet {
			w.mu.Lock()
			w.sent = append(w.sent, e.Position())
			w.mu.Unlock()
			return nil
		},
		Save: func(*Entity) (chunk.Entity, bool) {
			return chunk.Entity{ID: 7, Data: map[string]any{"identifier": "minecraft:cow"}}, true
		},
	}
}

// add adds an entity at x to its chunk.
func (w *strayWorld) add(x float32) *Entity {
	w.t.Helper()
	var e *Entity
	w.run(func(r *Region) { e, _ = r.AddEntityNow(w.config(x)) })
	w.pass()
	return e
}

// push moves e to x, as a piston does.
func (w *strayWorld) push(e *Entity, x float32) {
	w.t.Helper()
	w.run(func(*Region) { e.Apply(Movement{Pos: mgl32.Vec3{x, 0, 8.5}}) })
}

// pulled is an entity pulled out of the still chunk into the ticking one, checked to be left
// behind in the still one.
func (w *strayWorld) pulled() *Entity {
	w.t.Helper()
	e := w.add(80.5)
	w.push(e, 79)
	w.pass()
	w.wantIn(e, w.still)
	if n := w.thinks.Load(); n != 0 {
		w.t.Fatalf("an entity pulled out of a chunk that does not tick ticked %d times", n)
	}
	return e
}

// wantIn checks e is kept in the chunk at pos and in no other list.
func (w *strayWorld) wantIn(e *Entity, pos mcdb.ChunkPos) {
	w.t.Helper()
	w.run(func(r *Region) {
		if e.Chunk() != pos {
			w.t.Errorf("kept in chunk %v, want %v", e.Chunk(), pos)
		}
		for _, c := range []mcdb.ChunkPos{w.still, w.ticks} {
			n := 0
			for _, o := range r.byChunk[c] {
				if o == e {
					n++
				}
			}
			if l := r.actorsByChunk[c]; l != nil {
				n += len(l.ents)
			}
			want := 0
			if c == pos {
				want = 2
			}
			if n != want {
				w.t.Errorf("chunk %v lists the entity %d times, want %d", c, n, want)
			}
		}
	})
}

// wantReleased waits for e to tick in the ticking chunk.
func (w *strayWorld) wantReleased(e *Entity) {
	w.t.Helper()
	waitFor(w.t, "the pulled entity to tick", func() bool { return w.thinks.Load() > 0 })
	w.wantIn(e, w.ticks)
	w.run(func(r *Region) {
		if len(r.strays) != 0 || e.stray {
			w.t.Error("the entity still waits")
		}
	})
}

// far is an entity far from both chunks, for one created anywhere.
func far() EntityConfig { return EntityConfig{UniqueID: 9, RuntimeID: 9, Pos: mgl32.Vec3{8, 0, -600}} }

func TestPulledEntityWaitsForCreation(t *testing.T) {
	w := openStrayWorld(t, t.TempDir(), nil)
	e := w.pulled()
	hold := w.d.KeepLoaded(Chunks(chunkOf(far().Pos)), false)
	defer hold.Release()
	w.d.AddEntity(far())
	w.wantReleased(e)
}

func TestPulledEntityReleasedFromOtherDimension(t *testing.T) {
	s := NewScheduler(1)
	defer s.Close()
	w := openStrayWorld(t, t.TempDir(), s)
	other, db := openDimWith(t, vanillaRegistry(t), t.TempDir(), func(c *Config) { c.Scheduler = s })
	defer func() { _ = db.Close() }()
	defer func() { _ = other.Close() }()
	e := w.pulled()
	other.AddEntity(far())
	w.wantReleased(e)
}

// TestPulledEntityReleasedByCheck checks a world-wide chunk check with no new entity (a /tp,
// a ridden vehicle, a cart on a rail) releases it too.
func TestPulledEntityReleasedByCheck(t *testing.T) {
	w := openStrayWorld(t, t.TempDir(), nil)
	e := w.pulled()
	w.d.CheckEntityChunks()
	w.wantReleased(e)
}

// TestPulledEntityWaitsAfterRemoval checks taking another entity out of the world does not
// release it, as on BDS.
func TestPulledEntityWaitsAfterRemoval(t *testing.T) {
	w := openStrayWorld(t, t.TempDir(), nil)
	var other *Entity
	w.run(func(r *Region) {
		other, _ = r.AddEntityNow(EntityConfig{UniqueID: 8, RuntimeID: 8, Pos: mgl32.Vec3{74.5, 0, 8.5}})
	})
	e := w.pulled()
	other.Remove()
	w.pass()
	w.run(func(r *Region) {
		if !e.stray || len(r.strays) != 1 {
			t.Error("removing another entity released it")
		}
	})
}

func TestPulledEntityReleasedByItsChunkTicking(t *testing.T) {
	w := openStrayWorld(t, t.TempDir(), nil)
	e := w.pulled()
	ticking := w.d.KeepLoaded(Chunks(w.still), true)
	defer ticking.Release()
	w.wantReleased(e)
}

// TestPulledEntityPushedBack checks one pushed back before anything released it waits no more.
func TestPulledEntityPushedBack(t *testing.T) {
	w := openStrayWorld(t, t.TempDir(), nil)
	e := w.pulled()
	w.push(e, 80.5)
	w.wantIn(e, w.still)
	w.run(func(r *Region) {
		if len(r.strays) != 0 || e.stray {
			t.Error("an entity back in its chunk still waits")
		}
	})
}

// TestPulledEntityRemoved checks one removed while it waits is gone from every list.
func TestPulledEntityRemoved(t *testing.T) {
	w := openStrayWorld(t, t.TempDir(), nil)
	e := w.pulled()
	e.Remove()
	w.pass()
	w.run(func(r *Region) {
		if len(r.strays) != 0 || len(r.byChunk) != 0 || len(r.entities) != 0 {
			t.Errorf("%d strays, %d chunks, %d entities left", len(r.strays), len(r.byChunk), len(r.entities))
		}
	})
}

// TestPulledEntitySavedOnce checks one that waits when its old chunk unloads is saved there
// once, and comes back once, ticking in the chunk it stands in.
func TestPulledEntitySavedOnce(t *testing.T) {
	dir := t.TempDir()
	w := openStrayWorld(t, dir, nil)
	w.pulled()
	loads := 0
	w.d.SetEntityLoader(func(r *Region, at mcdb.ChunkPos, saved chunk.Entity) bool {
		if saved.ID == 7 {
			loads++
			if at != w.still {
				t.Errorf("saved in chunk %v", at)
			}
			r.AddLoadedEntity(at, w.config(79))
		}
		return saved.ID == 7
	})
	w.stillTicket.Release()
	waitFor(t, "the old chunk to unload", func() bool {
		loaded := false
		runAt(t, w.d, w.ticks, func(r *Region) { _, loaded = r.chunks[w.still] })
		return !loaded
	})
	ticking := w.d.KeepLoaded(Chunks(w.still), true)
	defer ticking.Release()
	waitFor(t, "the entity to tick again", func() bool { return w.thinks.Load() > 0 })
	w.run(func(r *Region) {
		if loads != 1 || len(r.entities) != 1 {
			t.Errorf("loaded %d times, %d entities", loads, len(r.entities))
		}
	})
	w.pass()
	w.run(func(r *Region) {
		if len(r.byChunk[w.ticks]) != 1 || len(r.byChunk[w.still]) != 0 {
			t.Errorf("%d in its chunk, %d in the old one", len(r.byChunk[w.ticks]), len(r.byChunk[w.still]))
		}
	})
}

// TestPushedInEntityChangesChunkAtOnce checks an arm's push into the still chunk needs no
// release: the entity ticked where it was.
func TestPushedInEntityChangesChunkAtOnce(t *testing.T) {
	w := openStrayWorld(t, t.TempDir(), nil)
	e := w.add(79.5)
	w.push(e, 80.25)
	w.wantIn(e, w.still)
	w.pass()
	n := w.thinks.Load()
	w.pass()
	if got := w.thinks.Load(); got != n {
		t.Errorf("ticked %d times in a chunk that does not tick", got-n)
	}
}

// TestCarriedEntityMovesSentAtOnce checks each step of an entity moving blocks carry within
// or out of the still chunk is sent as it happens, though the entity does not tick.
func TestCarriedEntityMovesSentAtOnce(t *testing.T) {
	w := openStrayWorld(t, t.TempDir(), nil)
	e := w.add(80.5)
	steps := []float32{80.25, 79.75, 79}
	for _, x := range steps {
		w.push(e, x)
		w.pass()
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.sent) != len(steps) {
		t.Fatalf("sent %v, want the steps %v", w.sent, steps)
	}
	for i, x := range steps {
		if w.sent[i][0] != x {
			t.Errorf("sent %v, want the steps %v", w.sent, steps)
		}
	}
}

// TestPulledEntitySurvivesRegionChange checks an entity goes on waiting, and is released,
// after its region merged with another and split from it again.
func TestPulledEntitySurvivesRegionChange(t *testing.T) {
	w := openStrayWorld(t, t.TempDir(), nil)
	e := w.pulled()
	beyond := w.d.KeepLoaded(Chunks(mcdb.ChunkPos{21, 0}), false)
	defer beyond.Release()
	bridge := w.d.KeepLoaded(Chunks(mcdb.ChunkPos{12, 0}), false)
	waitFor(t, "one region", func() bool { return len(w.d.Regions()) == 1 })
	w.pass()
	w.wantIn(e, w.still)
	bridge.Release()
	waitFor(t, "two regions", func() bool { return len(w.d.Regions()) == 2 })
	w.pass()
	w.wantIn(e, w.still)
	if n := w.thinks.Load(); n != 0 {
		t.Fatalf("ticked %d times", n)
	}
	w.d.AddEntity(EntityConfig{UniqueID: 9, RuntimeID: 9, Pos: mgl32.Vec3{21 * 16, 0, 0}})
	w.wantReleased(e)
}

// TestTeleportedEntityChangesChunkAtOnce checks a teleport out of the still chunk needs no
// release.
func TestTeleportedEntityChangesChunkAtOnce(t *testing.T) {
	w := openStrayWorld(t, t.TempDir(), nil)
	e := w.add(80.5)
	w.run(func(*Region) { e.Apply(Movement{Pos: mgl32.Vec3{74.5, 0, 8.5}, Teleport: true}) })
	w.wantReleased(e)
}
