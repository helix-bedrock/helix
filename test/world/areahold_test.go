package world_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix/internal/alloctest"
	"github.com/helix-bedrock/helix/internal/inside"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/mcdb"
)

// TestAreaHoldLoaded checks that a loaded hold loads its box, that moving it to the same chunks
// keeps them and allocates nothing, that a move lets the old chunks go and keeps the shared
// ones, and that Release unloads the rest and stops later moves.
func TestAreaHoldLoaded(t *testing.T) {
	reg := regtest.Vanilla(t)
	d := regiontest.OpenFlat(t, reg, nil)

	h := d.NewAreaHold(world.HolderCommand)
	if h.Holder() != world.HolderCommand || h.Ticking() || h.Declared() || h.Holder().String() != "command" {
		t.Fatalf("hold is %v, ticking %v, declared %v", h.Holder(), h.Ticking(), h.Declared())
	}
	if _, ok := h.Box(); ok {
		t.Fatal("an empty hold holds a box")
	}
	h.MoveAround(8, 8, 16) // chunks -1..1: 3 by 3
	regiontest.Poll(t, "the hold's chunks", func() bool { return regiontest.LoadedChunks(d) == 9 })
	if allocs := alloctest.PerCall(func() { h.MoveAround(8, 8, 16) }); allocs != 0 {
		t.Errorf("a move to the same chunks allocates %v times", allocs)
	}
	h.MoveAround(24, 8, 16) // chunks 0..2 by -1..1: 6 shared, 3 new, 3 let go
	regiontest.Poll(t, "the moved hold's chunks", func() bool {
		b, _ := h.Box()
		return regiontest.LoadedChunks(d) == 9 && b == [4]int32{0, -1, 2, 1}
	})
	h.Release()
	h.Release()
	h.MoveAround(500, 500, 16)
	regiontest.Poll(t, "every chunk to unload", func() bool { return regiontest.LoadedChunks(d) == 0 })
	if _, ok := h.Box(); ok {
		t.Error("a released hold holds a box")
	}
	if d.NewAreaHold(world.HolderTickingArea).Ticking() != true {
		t.Error("a ticking area's hold does not tick")
	}
}

// TestAreaHoldDeclared checks that a spawn or map hold loads nothing, that the dimension sees
// its chunks as declared, that two holds of one box share it until both let go, and that a
// move to the same box allocates nothing.
func TestAreaHoldDeclared(t *testing.T) {
	reg := regtest.Vanilla(t)
	d := regiontest.OpenFlat(t, reg, nil)

	a, b := d.NewAreaHold(world.HolderSpawn), d.NewAreaHold(world.HolderSpawn)
	if !a.Declared() || a.Ticking() || !d.NewAreaHold(world.HolderMap).Declared() {
		t.Fatal("spawn and map holds are not declared")
	}
	a.MoveAround(1000, 1000, 112)
	b.MoveAround(1000, 1000, 112)
	in, out := mcdb.ChunkPos{55, 69}, mcdb.ChunkPos{54, 69}
	if !d.Declared(in) || d.Declared(out) || d.Inside(inside.Open()).Areas() != 1 {
		t.Fatalf("declared %v at %v, %v at %v, %d areas", d.Declared(in), in, d.Declared(out), out, d.Inside(inside.Open()).Areas())
	}
	if allocs := alloctest.PerCall(func() {
		a.MoveAround(1000, 1000, 112)
		_ = d.Declared(in)
	}); allocs != 0 {
		t.Errorf("a move to the same box and a lookup allocate %v times", allocs)
	}
	if n := regiontest.LoadedChunks(d); n != 0 {
		t.Errorf("a declared area loaded %d chunks", n)
	}
	a.Release()
	if !d.Declared(in) {
		t.Error("a box still declared by one hold was dropped")
	}
	b.MoveAround(0, 0, 112)
	if d.Declared(in) || !d.Declared(mcdb.ChunkPos{-7, 7}) || d.Inside(inside.Open()).Areas() != 1 {
		t.Error("the moved hold's box is not the one declared")
	}
	b.Release()
	if d.Declared(mcdb.ChunkPos{0, 0}) || d.Inside(inside.Open()).Areas() != 0 {
		t.Error("a released box is still declared")
	}
}

// TestAreaHoldReached checks that a chunk of a declared area that something reaches for loads,
// unticked, that a reach outside every area loads nothing, and that the chunk goes when its area
// does.
func TestAreaHoldReached(t *testing.T) {
	reg := regtest.Vanilla(t)
	d := regiontest.OpenFlat(t, reg, nil)

	base := d.KeepLoaded(world.Chunks(mcdb.ChunkPos{}), false)
	defer base.Release()
	regiontest.Poll(t, "the base chunk", func() bool { return regiontest.LoadedChunks(d) == 1 })
	h := d.NewAreaHold(world.HolderMap)
	h.MoveAround(400, 400, 128)
	in, out := mcdb.ChunkPos{25, 25}, mcdb.ChunkPos{-40, -40}
	regiontest.Run(d, mcdb.ChunkPos{}, func(r *world.Region) {
		r.Reach(in)
		r.Reach(out)
	})
	regiontest.Poll(t, "the reached chunk", func() bool { return regiontest.LoadedChunks(d) == 2 && d.Inside(inside.Open()).AreasLoaded() == 1 })
	h.MoveAround(400, 400, 128)
	if n := d.Inside(inside.Open()).AreasLoaded(); n != 1 {
		t.Errorf("a move to the same box changed the reached chunks: %d", n)
	}
	h.Release()
	regiontest.Poll(t, "the reached chunk to unload", func() bool { return regiontest.LoadedChunks(d) == 1 && d.Inside(inside.Open()).AreasLoaded() == 0 })
}

// TestAreaHoldKeepsGlobal checks that a chunk in a declared area that holds an entity ticking
// anywhere (a player's thrown pearl), and the chunks next to it, stay loaded when what loaded
// them lets go, as BDS loads a map's area; others unload, and the kept ones go with the area.
func TestAreaHoldKeepsGlobal(t *testing.T) {
	reg := regtest.Vanilla(t)
	d := regiontest.OpenFlat(t, reg, nil)

	pearl, next, far := mcdb.ChunkPos{25, 25}, mcdb.ChunkPos{26, 25}, mcdb.ChunkPos{30, 30}
	view := d.KeepLoaded(world.Chunks(pearl, next, far), false)
	regiontest.Poll(t, "the chunks", func() bool { return regiontest.LoadedChunks(d) == 3 })
	h := d.NewAreaHold(world.HolderMap)
	defer h.Release()
	h.MoveAround(400, 400, 128)
	d.AddEntity(world.EntityConfig{UniqueID: 7, RuntimeID: 7, Pos: mgl32.Vec3{415.9, 70, 405}, TickAnywhere: true})
	regiontest.Run(d, pearl, func(r *world.Region) {
		if len(regiontest.EntitiesIn(r, pearl)) != 1 {
			t.Fatal("the entity was not added")
		}
	})
	view.Release()
	regiontest.Poll(t, "the far chunk to unload", func() bool { return regiontest.LoadedChunks(d) == 2 && d.Inside(inside.Open()).AreasLoaded() == 2 })
	h.MoveAround(5000, 5000, 128)
	regiontest.Poll(t, "the kept chunks to unload", func() bool { return regiontest.LoadedChunks(d) == 0 && d.Inside(inside.Open()).AreasLoaded() == 0 })
}
