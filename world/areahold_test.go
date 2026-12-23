package world

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/world/mcdb"
)

// steadyAllocs is testing.AllocsPerRun of fn at the best of a few goes: it counts what the
// dimension's ticks and workers allocate at the same time too, now and then enough to show, while
// what fn allocates itself shows in every go.
func steadyAllocs(fn func()) float64 {
	least := testing.AllocsPerRun(100, fn)
	for range 9 {
		if least == 0 {
			break
		}
		least = min(least, testing.AllocsPerRun(100, fn))
	}
	return least
}

// TestAreaHoldLoaded checks that a loaded hold loads its box, that moving it to the same chunks
// keeps them and allocates nothing, that a move lets the old chunks go and keeps the shared
// ones, and that Release unloads the rest and stops later moves.
func TestAreaHoldLoaded(t *testing.T) {
	reg := vanillaRegistry(t)
	d, db := openDimWith(t, reg, t.TempDir(), nil)
	defer func() { _ = db.Close() }()
	defer func() { _ = d.Close() }()

	h := d.NewAreaHold(HolderCommand)
	if h.Holder() != HolderCommand || h.Ticking() || h.Declared() || h.Holder().String() != "command" {
		t.Fatalf("hold is %v, ticking %v, declared %v", h.Holder(), h.Ticking(), h.Declared())
	}
	if _, ok := h.Box(); ok {
		t.Fatal("an empty hold holds a box")
	}
	h.MoveAround(8, 8, 16) // chunks -1..1: 3 by 3
	waitFor(t, "the hold's chunks", func() bool { return loadedChunks(d) == 9 })
	if allocs := steadyAllocs(func() { h.MoveAround(8, 8, 16) }); allocs != 0 {
		t.Errorf("a move to the same chunks allocates %v times", allocs)
	}
	h.MoveAround(24, 8, 16) // chunks 0..2 by -1..1: 6 shared, 3 new, 3 let go
	waitFor(t, "the moved hold's chunks", func() bool {
		b, _ := h.Box()
		return loadedChunks(d) == 9 && b == [4]int32{0, -1, 2, 1}
	})
	h.Release()
	h.Release()
	h.MoveAround(500, 500, 16)
	waitFor(t, "every chunk to unload", func() bool { return loadedChunks(d) == 0 })
	if _, ok := h.Box(); ok {
		t.Error("a released hold holds a box")
	}
	if d.NewAreaHold(HolderTickingArea).Ticking() != true {
		t.Error("a ticking area's hold does not tick")
	}
}

// TestAreaHoldDeclared checks that a spawn or map hold loads nothing, that the dimension sees
// its chunks as declared, that two holds of one box share it until both let go, and that a
// move to the same box allocates nothing.
func TestAreaHoldDeclared(t *testing.T) {
	reg := vanillaRegistry(t)
	d, db := openDimWith(t, reg, t.TempDir(), nil)
	defer func() { _ = db.Close() }()
	defer func() { _ = d.Close() }()

	a, b := d.NewAreaHold(HolderSpawn), d.NewAreaHold(HolderSpawn)
	if !a.Declared() || a.Ticking() || !d.NewAreaHold(HolderMap).Declared() {
		t.Fatal("spawn and map holds are not declared")
	}
	a.MoveAround(1000, 1000, 112)
	b.MoveAround(1000, 1000, 112)
	in, out := mcdb.ChunkPos{55, 69}, mcdb.ChunkPos{54, 69}
	if !d.Declared(in) || d.Declared(out) || d.areas.count() != 1 {
		t.Fatalf("declared %v at %v, %v at %v, %d areas", d.Declared(in), in, d.Declared(out), out, d.areas.count())
	}
	if allocs := steadyAllocs(func() {
		a.MoveAround(1000, 1000, 112)
		_ = d.Declared(in)
	}); allocs != 0 {
		t.Errorf("a move to the same box and a lookup allocate %v times", allocs)
	}
	if n := loadedChunks(d); n != 0 {
		t.Errorf("a declared area loaded %d chunks", n)
	}
	a.Release()
	if !d.Declared(in) {
		t.Error("a box still declared by one hold was dropped")
	}
	b.MoveAround(0, 0, 112)
	if d.Declared(in) || !d.Declared(mcdb.ChunkPos{-7, 7}) || d.areas.count() != 1 {
		t.Error("the moved hold's box is not the one declared")
	}
	b.Release()
	if d.Declared(mcdb.ChunkPos{0, 0}) || d.areas.count() != 0 {
		t.Error("a released box is still declared")
	}
}

// TestAreaHoldReached checks that a chunk of a declared area that something reaches for loads,
// unticked, that a reach outside every area loads nothing, and that the chunk goes when its area
// does.
func TestAreaHoldReached(t *testing.T) {
	reg := vanillaRegistry(t)
	d, db := openDimWith(t, reg, t.TempDir(), nil)
	defer func() { _ = db.Close() }()
	defer func() { _ = d.Close() }()

	base := d.KeepLoaded(Chunks(mcdb.ChunkPos{}), false)
	defer base.Release()
	waitFor(t, "the base chunk", func() bool { return loadedChunks(d) == 1 })
	h := d.NewAreaHold(HolderMap)
	h.MoveAround(400, 400, 128)
	in, out := mcdb.ChunkPos{25, 25}, mcdb.ChunkPos{-40, -40}
	runAt(t, d, mcdb.ChunkPos{}, func(r *Region) {
		r.Reach(in)
		r.Reach(out)
	})
	waitFor(t, "the reached chunk", func() bool { return loadedChunks(d) == 2 && d.areas.loadedCount() == 1 })
	h.MoveAround(400, 400, 128)
	if n := d.areas.loadedCount(); n != 1 {
		t.Errorf("a move to the same box changed the reached chunks: %d", n)
	}
	h.Release()
	waitFor(t, "the reached chunk to unload", func() bool { return loadedChunks(d) == 1 && d.areas.loadedCount() == 0 })
}

// TestAreaHoldKeepsGlobal checks that a chunk in a declared area that holds an entity ticking
// anywhere (a player's thrown pearl), and the chunks next to it, stay loaded when what loaded
// them lets go, as BDS loads a map's area; others unload, and the kept ones go with the area.
func TestAreaHoldKeepsGlobal(t *testing.T) {
	reg := vanillaRegistry(t)
	d, db := openDimWith(t, reg, t.TempDir(), nil)
	defer func() { _ = db.Close() }()
	defer func() { _ = d.Close() }()

	pearl, next, far := mcdb.ChunkPos{25, 25}, mcdb.ChunkPos{26, 25}, mcdb.ChunkPos{30, 30}
	view := d.KeepLoaded(Chunks(pearl, next, far), false)
	waitFor(t, "the chunks", func() bool { return loadedChunks(d) == 3 })
	h := d.NewAreaHold(HolderMap)
	defer h.Release()
	h.MoveAround(400, 400, 128)
	d.AddEntity(EntityConfig{UniqueID: 7, RuntimeID: 7, Pos: mgl32.Vec3{415.9, 70, 405}, TickAnywhere: true})
	runAt(t, d, pearl, func(r *Region) {
		if len(r.byChunk[pearl]) != 1 {
			t.Fatal("the entity was not added")
		}
	})
	view.Release()
	waitFor(t, "the far chunk to unload", func() bool { return loadedChunks(d) == 2 && d.areas.loadedCount() == 2 })
	h.MoveAround(5000, 5000, 128)
	waitFor(t, "the kept chunks to unload", func() bool { return loadedChunks(d) == 0 && d.areas.loadedCount() == 0 })
}
