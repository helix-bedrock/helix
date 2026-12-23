package world

import (
	"slices"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/mcdb"
)

// restAt is the chunk restDim puts its entity in.
var restAt = mcdb.ChunkPos{50, 0}

// restDim opens a dimension whose store can be made to fail, with entity 7 in the released chunk
// restAt and a declared area over it.
func restDim(t *testing.T) (*Dimension, *failingStore) {
	t.Helper()
	var store *failingStore
	d, db := openDimWith(t, vanillaRegistry(t), t.TempDir(), func(c *Config) {
		store = &failingStore{DB: c.Store.(*mcdb.DB)}
		c.Store = store
		c.SaveDelayTicks = -1
	})
	t.Cleanup(func() {
		store.fails.Store(0)
		if err := d.Close(); err != nil {
			t.Error(err)
		}
		_ = db.Close()
	})
	conf := func(data map[string]any) EntityConfig {
		return EntityConfig{Pos: mgl32.Vec3{808, 0, 8}, UniqueID: 7, RuntimeID: 7, Save: func(*Entity) (chunk.Entity, bool) {
			return chunk.Entity{ID: 7, Data: data}, true
		}}
	}
	d.SetEntityLoader(func(r *Region, pos mcdb.ChunkPos, saved chunk.Entity) bool {
		r.AddLoadedEntity(pos, conf(saved.Data)).SetTags(LoadTags(saved.Data))
		return true
	})
	d.SetEntityLook(func(*Entity, *Seen, bool) {})
	area := d.NewAreaHold(HolderSpawn)
	t.Cleanup(area.Release)
	area.MoveBox(800, 0, 831, 15)
	runAt(t, d, restAt, func(r *Region) {
		r.AddLoadedEntity(restAt, conf(map[string]any{"identifier": "minecraft:cow"}))
	})
	waitFor(t, "the entity to be written down", func() bool { return d.RestingCount() == 1 })
	return d, store
}

// theResting is the one entity a search finds, once its chunk is released: while it is on its
// way the search has the live one.
func theResting(t *testing.T, d *Dimension) *Resting {
	t.Helper()
	var list []SeenEntity
	waitFor(t, "the released entity", func() bool {
		list = d.AppendSeen(nil, nil, true, SeenWithin{})
		return len(list) == 1 && list[0].Rest != nil
	})
	return list[0].Rest
}

// TestRestingSaveRefused changes an entity whose chunk the store refused: the kept copy has it,
// and the change is saved once the store takes it.
func TestRestingSaveRefused(t *testing.T) {
	d, store := restDim(t)
	store.fails.Store(-1)
	runAt(t, d, restAt, func(r *Region) { r.byChunk[restAt][0].AddTag("one") })
	waitFor(t, "the refused save", func() bool { return store.refused.Load() > 0 && d.RestingCount() == 1 })
	if !theResting(t, d).AddTag("two") {
		t.Error("no tag added")
	}
	var tags []string
	waitFor(t, "the tag", func() bool {
		runAt(t, d, restAt, func(r *Region) {
			if n := len(r.byChunk[restAt]); n != 1 {
				t.Errorf("%d entities", n)
			}
			tags = r.byChunk[restAt][0].Tags()
		})
		return len(tags) == 2
	})
	store.fails.Store(0)
	waitFor(t, "the save", func() bool { return len(d.unsavedChunks()) == 0 })
	runAt(t, d, restAt, func(r *Region) {
		if l := r.byChunk[restAt]; len(l) != 1 || len(l[0].Tags()) != 2 {
			t.Errorf("read back %v", l)
		}
	})
}

// TestRestingGoesStale asks for changes to an entity found before it moved to another chunk, was
// saved again or was removed: they reach it where it is, or nothing.
func TestRestingGoesStale(t *testing.T) {
	d, _ := restDim(t)
	old := theResting(t, d)
	// Moved to the next chunk, which is released as well.
	next := mcdb.ChunkPos{51, 0}
	moved := make(chan bool, 1)
	old.Do(func(r *Region, e *Entity) {
		saved, _ := e.Saved()
		e.Remove()
		d.RunAt(next, func(r *Region) { moved <- (*d.entityLoader.Load())(r, next, saved) })
	})
	old.Do(func(r *Region, e *Entity) { e.AddTag("late") })
	<-moved
	waitFor(t, "the tag on the moved one", func() bool {
		ok := false
		runAt(t, d, next, func(r *Region) { ok = len(r.byChunk[next]) == 1 && r.byChunk[next][0].HasTag("late") })
		return ok
	})
	waitFor(t, "the old place to be empty", func() bool {
		n := 1
		runAt(t, d, restAt, func(r *Region) { n = len(r.byChunk[restAt]) })
		return n == 0
	})
	old.Do(func(_ *Region, e *Entity) { e.Remove() })
	waitFor(t, "the end of it", func() bool { return len(d.AppendSeen(nil, nil, true, SeenWithin{})) == 0 })
	ran := make(chan struct{})
	old.Do(func(*Region, *Entity) { close(ran) })
	select {
	case <-ran:
		t.Error("a change ran on an entity that is gone")
	case <-time.After(time.Second):
	}
}

// TestRestingFoundOnce searches from no region while the chunk loads and unloads: the entity is
// found exactly once each time, live or written down.
func TestRestingFoundOnce(t *testing.T) {
	d, _ := restDim(t)
	home := d.KeepLoaded(Chunks(mcdb.ChunkPos{}), false)
	defer home.Release()
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 40 {
			d.KeepLoaded(Chunks(restAt), false).Release()
			time.Sleep(20 * time.Millisecond)
			ticket := d.KeepLoaded(Chunks(restAt), false)
			time.Sleep(60 * time.Millisecond)
			ticket.Release()
			time.Sleep(60 * time.Millisecond)
		}
	}()
	live, rest := 0, 0
	for {
		list := d.AppendSeen(nil, nil, true, SeenWithin{})
		if len(list) != 1 {
			t.Fatalf("found %d times", len(list))
		}
		if list[0].Rest == nil {
			live++
		} else {
			rest++
		}
		select {
		case <-done:
			if live == 0 || rest == 0 {
				t.Errorf("found %d times live, %d written down", live, rest)
			}
			return
		default:
		}
	}
}

// TestEndHidesAtOnce ends an entity through what a search gave before its chunk loaded, and one
// whose chunk is released before the command ran: no search finds it from then on.
func TestEndHidesAtOnce(t *testing.T) {
	d, _ := restDim(t)
	found := func() int { return len(d.AppendSeen(nil, nil, true, SeenWithin{})) }
	old := theResting(t, d)
	ticket := d.KeepLoaded(Chunks(restAt), false)
	waitFor(t, "the live entity", func() bool {
		list := d.AppendSeen(nil, nil, true, SeenWithin{})
		return len(list) == 1 && list[0].Entity != nil
	})
	// This one leaves it alive, so it is found again afterwards.
	ran := make(chan struct{})
	old.End(func(*Region, *Entity) { close(ran) })
	if n := found(); n != 0 {
		t.Errorf("found %d times right after its end was asked for", n)
	}
	<-ran
	waitFor(t, "the one left alive", func() bool { return found() == 1 })
	runAt(t, d, restAt, func(r *Region) {
		r.byChunk[restAt][0].End(func(_ *Region, e *Entity) { e.Remove() })
	})
	ticket.Release()
	for end := time.Now().Add(time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
		if n := found(); n != 0 {
			t.Fatalf("found %d times after its end was asked for", n)
		}
	}
	runAt(t, d, restAt, func(r *Region) {
		if n := len(r.byChunk[restAt]); n != 0 {
			t.Errorf("%d entities are left", n)
		}
	})
}

// TestEndOutlivesRelease writes down an entity whose end is asked for and did not run yet.
func TestEndOutlivesRelease(t *testing.T) {
	d, _ := restDim(t)
	theResting(t, d)
	defer d.KeepLoaded(Chunks(restAt), false).Release()
	runAt(t, d, restAt, func(r *Region) {
		r.byChunk[restAt][0].End(func(_ *Region, e *Entity) { e.Remove() })
		if !r.restEntities(restAt) {
			t.Error("nothing is written down")
		}
		r.restDone(restAt)
		if n := len(d.AppendSeen(nil, r, true, SeenWithin{})); n != 0 {
			t.Errorf("found %d times once written down", n)
		}
		d.roll.mu.Lock()
		d.rest.drop(restAt)
		d.roll.mu.Unlock()
	})
}

// TestChangesKeepTheirOrder asks a change of an entity as it was when its chunk was released and the next of
// the live one, in the tick its chunk came back: they run in the order asked, also when more is asked of
// either meanwhile.
func TestChangesKeepTheirOrder(t *testing.T) {
	d, _ := restDim(t)
	s := theResting(t, d)
	defer d.KeepLoaded(Chunks(restAt), false).Release()
	var got []int
	done := make(chan struct{})
	note := func(n int) func(*Region, *Entity) { return func(*Region, *Entity) { got = append(got, n) } }
	runAt(t, d, restAt, func(r *Region) {
		e := r.byChunk[restAt][0]
		s.Do(note(1))
		e.Do(note(2))
		s.Do(note(3))
		e.Do(note(4))
		s.Do(func(*Region, *Entity) { close(done) })
	})
	<-done
	runAt(t, d, restAt, func(*Region) {
		if want := []int{1, 2, 3, 4}; !slices.Equal(got, want) {
			t.Errorf("ran in the order %v, want %v", got, want)
		}
	})
}
