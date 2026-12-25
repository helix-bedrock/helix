package world

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// noteBoxes makes noteBox block entities.
type noteBoxes struct{}

// Load returns the saved box.
func (noteBoxes) Load(_ cube.Pos, saved map[string]any) (BlockEntity, bool) {
	s, ok := saved["note"].(string)
	return &noteBox{note: s}, ok
}

// New makes none.
func (noteBoxes) New(uint32) BlockEntity { return nil }

// noteBox is a block entity holding text it leaves on disk whenever it is asked to.
type noteBox struct {
	note string
	cold bool
}

// SaveData returns the text.
func (b *noteBox) SaveData(pos cube.Pos) map[string]any {
	return map[string]any{"id": "Note", "note": b.note, "x": int32(pos[0]), "y": int32(pos[1]), "z": int32(pos[2])}
}

// NetworkData returns the same.
func (b *noteBox) NetworkData(pos cube.Pos) map[string]any { return b.SaveData(pos) }

// Cold reports whether the text is on disk only.
func (b *noteBox) Cold() bool { return b.cold }

// Cool drops the text at once.
func (b *noteBox) Cool(*Region, cube.Pos) bool { b.note, b.cold = "", true; return true }

// Warm is not needed here.
func (b *noteBox) Warm(cube.Pos) {}

// TestFailedSaveKeepsBlockEntities refuses saves at each moment of a chunk's life: the
// newest contents must survive in memory and reach the disk once it takes them.
func TestFailedSaveKeepsBlockEntities(t *testing.T) {
	at := mcdb.ChunkPos{3, 3}
	pos := cube.Pos{50, 10, 50}
	reg, dir := vanillaRegistry(t), t.TempDir()
	var store *regtest.FailingStore
	open := func() (*Dimension, *mcdb.DB) {
		d, db := openDimWith(t, reg, dir, func(c *Config) {
			store = &regtest.FailingStore{DB: c.Store.(*mcdb.DB)}
			c.Store = store
			c.SaveDelayTicks = -1
		})
		d.SetBlockEntities(noteBoxes{})
		return d, db
	}
	write := func(r *Region, note string) { r.SetBlockEntity(pos, &noteBox{note: note}) }
	read := func(t *testing.T, d *Dimension, want string) {
		t.Helper()
		runAt(t, d, at, func(r *Region) {
			be, _ := r.BlockEntity(pos)
			if b, ok := be.(*noteBox); !ok || b.note != want {
				t.Errorf("block entity %+v, want note %q", be, want)
			}
		})
	}
	stored := func(d *Dimension) string {
		m, err := ChunkHandle{c: &Chunk{pos: at}, d: d}.Stored(pos)
		if err != nil {
			return ""
		}
		s, _ := m["note"].(string)
		return s
	}
	d, db := open()
	hold := d.KeepLoaded(Radius(at[0]*16+8, at[1]*16+8, 1), true)
	runAt(t, d, at, func(r *Region) { write(r, "first") })
	waitFor(t, "the first save", func() bool { return stored(d) == "first" })

	// Refused once while loaded, changed again while the save ran.
	during := func() { runAt(t, d, at, func(r *Region) { write(r, "third") }) }
	store.During.Store(&during)
	store.Fails.Store(1)
	runAt(t, d, at, func(r *Region) { write(r, "second") })
	waitFor(t, "the third save", func() bool { return stored(d) == "third" })

	// Refused and left alone: it must not cool, and is tried again.
	refused := store.Refused.Load()
	store.Fails.Store(-1)
	runAt(t, d, at, func(r *Region) { write(r, "fourth") })
	waitFor(t, "a refused save", func() bool { return store.Refused.Load() > refused })
	runAt(t, d, at, func(r *Region) {
		ticks := r.ticks
		for range coolEveryTicks {
			r.ticks++
			r.coolRound()
		}
		r.ticks = ticks
	})
	read(t, d, "fourth")
	refused = store.Refused.Load()
	for range 5 {
		runAt(t, d, at, func(*Region) {})
	}
	if n := store.Refused.Load() - refused; n > 1 {
		t.Errorf("a refused chunk was tried %d times within a few ticks", n)
	}

	// Unloaded while refused: it comes back from memory, with later changes.
	hold.Release()
	waitFor(t, "the kept chunk", func() bool { return len(d.unsavedChunks()) == 1 })
	read(t, d, "fourth")
	runAt(t, d, at, func(r *Region) { write(r, "fifth") })
	waitFor(t, "the kept chunk again", func() bool { return loadedChunks(d) == 0 && len(d.unsavedChunks()) == 1 })
	if stored(d) != "third" {
		t.Fatalf("the refused store holds %q", stored(d))
	}

	// The disk works again as the dimension closes.
	store.Fails.Store(0)
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	d, db = open()
	defer func() { _ = db.Close() }()
	read(t, d, "fifth")
	store.Fails.Store(-1)
	runAt(t, d, at, func(r *Region) { write(r, "sixth") })
	if d.Close() == nil {
		t.Error("closing with an unsaved chunk gave no error")
	}
}

// TestRefusedBlockEntitiesNotSkipped stores a chunk for its entities only after the store
// refused its block entities: they must go along.
func TestRefusedBlockEntitiesNotSkipped(t *testing.T) {
	d, db := openDim(t, vanillaRegistry(t), t.TempDir())
	defer func() { _ = db.Close() }()
	defer func() { _ = d.Close() }()
	store := &regtest.FailingStore{DB: db}
	store.Fails.Store(1)
	d.conf.Store = store
	c := &Chunk{d: d, pos: mcdb.ChunkPos{70, 70}, order: &storeOrder{}}
	save := func(col *chunk.Column) *chunkSave { return &chunkSave{c: c, col: *col, seq: saveSeq.Add(1)} }
	pos := cube.Pos{70 * 16, 5, 70 * 16}
	full := &chunk.Column{Chunk: chunk.New(d.conf.Blocks, d.r), BlockEntities: []chunk.BlockEntity{{Pos: pos, Data: (&noteBox{note: "kept"}).SaveData(pos)}}}
	refused := save(full)
	d.storeChunk(refused)
	if !c.saveFailed.Load() || c.unstored != refused {
		t.Fatal("the refused save was not noted")
	}
	d.storeChunk(save(&chunk.Column{Chunk: full.Chunk.Snapshot(), KeepBlockEntities: true}))
	if c.saveFailed.Load() || c.unstored != nil {
		t.Fatal("the stored chunk still counts as refused")
	}
	m, err := ChunkHandle{c: c, d: d}.Stored(pos)
	if err != nil || m["note"] != "kept" {
		t.Fatalf("stored block entity %v, %v", m, err)
	}
}

// lateStore refuses single columns, or holds one up on its way to the disk.
type lateStore struct {
	*mcdb.DB
	refuses atomic.Bool
	refused atomic.Int32
	late    atomic.Pointer[lateWrite]
}

// lateWrite is a column that is stored once goOn closes; began closes when it gets there.
type lateWrite struct{ began, goOn chan struct{} }

// StoreColumn stores, refuses or holds up the column.
func (s *lateStore) StoreColumn(pos mcdb.ChunkPos, dim mcdb.Dimension, col *chunk.Column) error {
	if l := s.late.Swap(nil); l != nil {
		close(l.began)
		<-l.goOn
	} else if s.refuses.Load() {
		s.refused.Add(1)
		return errors.New("disk full")
	}
	return s.DB.StoreColumn(pos, dim, col)
}

// boxWorld is a world with a box of boxGems diamonds in the chunk from and an empty one in the chunk to beside it.
type boxWorld struct {
	*tieWorld
	store        *lateStore
	from, to     mcdb.ChunkPos
	full, empty  cube.Pos
	hold, holdTo *Ticket
}

// boxGems is how many diamonds the box holds.
const boxGems = 5

func newBoxWorld(t *testing.T) *boxWorld {
	t.Helper()
	w := &boxWorld{store: &lateStore{}, from: mcdb.ChunkPos{3, 3}, to: mcdb.ChunkPos{4, 3}, full: cube.Pos{50, 10, 50}, empty: cube.Pos{66, 10, 50}}
	d, db := openDimWith(t, vanillaRegistry(t), t.TempDir(), func(c *Config) {
		w.store.DB = c.Store.(*mcdb.DB)
		c.Store, c.SaveDelayTicks = w.store, -1
	})
	t.Cleanup(func() { _ = db.Close() })
	t.Cleanup(func() { _ = d.Close() })
	w.tieWorld = &tieWorld{t: t, d: d}
	d.SetBlockEntities(tieMaker{w.tieWorld})
	w.holdTo = d.KeepLoaded(Radius(int32(w.empty[0]), int32(w.empty[2]), 1), true)
	w.hold = d.KeepLoaded(Radius(int32(w.full[0]), int32(w.full[2]), 1), true)
	runAt(t, d, w.to, func(r *Region) { r.SetBlockEntity(w.empty, &tieBox{w: w.tieWorld}) })
	w.fill()
	waitFor(t, "both boxes on disk", func() bool { return w.inBox(w.from) == boxGems && w.inBox(w.to) == 0 })
	return w
}

// fill puts the full box in its chunk.
func (w *boxWorld) fill() {
	runAt(w.t, w.d, w.from, func(r *Region) {
		r.SetBlockEntity(w.full, &tieBox{gemBox: gemBox{n: boxGems}, w: w.tieWorld})
	})
}

// inBox is how many diamonds the disk has in the box of the chunk at pos, -1 without a box.
func (w *boxWorld) inBox(pos mcdb.ChunkPos) int {
	col, err := w.store.LoadColumn(pos, mcdb.Overworld)
	if err != nil || len(col.BlockEntities) == 0 {
		return -1
	}
	return gemsIn(col.BlockEntities[0].Data)
}

// unload has the full box's chunk unload while the disk refuses it.
func (w *boxWorld) unload() {
	w.store.refuses.Store(true)
	w.fill()
	w.hold.Release()
	waitFor(w.t, "the kept chunk", func() bool { return len(w.d.unsavedChunks()) == 1 })
}

// TestUnsavedCopyNotStoredLate has the kept copy of an unloaded chunk on its way to the disk while the chunk
// loads from that copy and its diamonds go to a box in the next chunk: the copy must not
// be stored over the newer chunk.
func TestUnsavedCopyNotStoredLate(t *testing.T) {
	w := newBoxWorld(t)
	w.unload()
	l := &lateWrite{began: make(chan struct{}), goOn: make(chan struct{})}
	stored := make(chan struct{})
	runAt(t, w.d, w.to, func(r *Region) {
		// The chunk's load has read the copy and waits for this tick to end when its worker tries the copy again.
		tries := w.store.refused.Load()
		r.hold(w.from)
		waitFor(t, "the load", func() bool {
			w.d.pool.mu.Lock()
			defer w.d.pool.mu.Unlock()
			return w.store.refused.Load() > tries && w.d.pool.chains[w.from] == nil
		})
		w.store.late.Store(l)
		w.d.pool.do(w.from, prioSave, func() {
			defer close(stored)
			w.d.unsavedAt(w.from)
		})
		<-l.began
	})
	w.store.refuses.Store(false)
	runAt(t, w.d, w.from, func(r *Region) {
		from, _ := r.BlockEntity(w.full)
		to, _ := r.BlockEntity(w.empty)
		r.source = tieSource{c: r.chunks[w.from]}
		defer func() { r.source = tieSource{} }()
		from.(*tieBox).n, to.(*tieBox).n = 0, boxGems
		r.SaveBlockEntity(w.full)
		r.SaveBlockEntity(w.empty)
		r.save(r.chunks[w.to], true, true)
	})
	// This store takes the two chunks one after the other: only once both are there does the disk say who has the diamonds.
	both := func() bool { return !w.d.saves.tied(tiedPos{mcdb.Overworld, w.from}) }
	// Long enough for a commit that does not wait for the copy.
	for end := time.Now().Add(300 * time.Millisecond); time.Now().Before(end) && !both(); {
		time.Sleep(5 * time.Millisecond)
	}
	close(l.goOn)
	<-stored
	waitFor(t, "the save of both boxes", both)
	if n := w.inBox(w.to); n != boxGems {
		t.Errorf("the box they went to has %d diamonds on disk", n)
	}
	if n := w.inBox(w.from); n != 0 {
		t.Errorf("the box they left has %d diamonds on disk", n)
	}
}

// TestUnsavedCopyKeepsWhole has items move within a chunk whose save the disk refuses before it unloads: once it
// loads from the copy, its next save is still one commit.
func TestUnsavedCopyKeepsWhole(t *testing.T) {
	w := newBoxWorld(t)
	w.store.refuses.Store(true)
	// Unloading saves it.
	runAt(t, w.d, w.from, func(r *Region) { r.ItemsMovedAt(w.full); r.chunks[w.from].dirty = true })
	w.unload()
	runAt(t, w.d, w.from, func(r *Region) {
		if s := r.snapshot(r.chunks[w.from], false); !s.whole {
			t.Error("the save may be stored in parts")
		}
		r.chunks[w.from].dirty = true
	})
}
