package world

import (
	"errors"
	"sync/atomic"
	"testing"

	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// failingStore is a store whose disk can be made to refuse chunks.
type failingStore struct {
	*mcdb.DB
	// fails is how many chunk stores are still refused, below 0 for all of them.
	fails atomic.Int32
	// refused counts those refused.
	refused atomic.Int32
	// during, when set, runs once inside the next refused store.
	during atomic.Pointer[func()]
}

// StoreColumn refuses the column or passes it on.
func (s *failingStore) StoreColumn(pos mcdb.ChunkPos, dim mcdb.Dimension, col *chunk.Column) error {
	if n := s.fails.Load(); n != 0 {
		if n > 0 {
			s.fails.Add(-1)
		}
		if fn := s.during.Swap(nil); fn != nil {
			(*fn)()
		}
		s.refused.Add(1)
		return errors.New("disk full")
	}
	return s.DB.StoreColumn(pos, dim, col)
}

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
	var store *failingStore
	open := func() (*Dimension, *mcdb.DB) {
		d, db := openDimWith(t, reg, dir, func(c *Config) {
			store = &failingStore{DB: c.Store.(*mcdb.DB)}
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
	store.during.Store(&during)
	store.fails.Store(1)
	runAt(t, d, at, func(r *Region) { write(r, "second") })
	waitFor(t, "the third save", func() bool { return stored(d) == "third" })

	// Refused and left alone: it must not cool, and is tried again.
	refused := store.refused.Load()
	store.fails.Store(-1)
	runAt(t, d, at, func(r *Region) { write(r, "fourth") })
	waitFor(t, "a refused save", func() bool { return store.refused.Load() > refused })
	runAt(t, d, at, func(r *Region) {
		ticks := r.ticks
		for range coolEveryTicks {
			r.ticks++
			r.coolRound()
		}
		r.ticks = ticks
	})
	read(t, d, "fourth")
	refused = store.refused.Load()
	for range 5 {
		runAt(t, d, at, func(*Region) {})
	}
	if n := store.refused.Load() - refused; n > 1 {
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
	store.fails.Store(0)
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	d, db = open()
	defer func() { _ = db.Close() }()
	read(t, d, "fifth")
	store.fails.Store(-1)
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
	store := &failingStore{DB: db}
	store.fails.Store(1)
	d.conf.Store = store
	c := &Chunk{d: d, pos: mcdb.ChunkPos{70, 70}}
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
