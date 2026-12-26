// Package poi_test checks the world's points of interest: how blocks and chunks change them, what
// is saved, and which one a search finds.
package poi_test

import (
	"bytes"
	"errors"
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/game/poi"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/dbkey"
	"github.com/helix-bedrock/world/mcdb"
)

// minY is the overworld's lowest Y.
const minY = -64

// levelKeys is a world's level keys in memory.
type levelKeys struct {
	// keys are the keys and values.
	keys map[string][]byte
	// full makes every write fail; writes counts those that did not.
	full   bool
	writes int
}

// LoadLevel reads a key.
func (l *levelKeys) LoadLevel(key string) ([]byte, error) {
	if v, ok := l.keys[key]; ok {
		return v, nil
	}
	return nil, mcdb.ErrNotFound
}

// StoreLevel writes a key, or fails while the disk is full.
func (l *levelKeys) StoreLevel(key string, value []byte) error {
	if l.full {
		return errors.New("disk full")
	}
	l.writes++
	l.keys[key] = bytes.Clone(value)
	return nil
}

// gameWorld is the game's types and blocks, and an empty overworld index.
type gameWorld struct {
	*poi.Index
	// types are the game's types, kinds the type of each block state.
	types *poi.Types
	kinds []poi.Kind
	// blocks are the game's blocks.
	blocks *registry.Blocks
}

// newWorld makes a world without points.
func newWorld(t testing.TB) *gameWorld {
	t.Helper()
	types, err := poi.Vanilla()
	if err != nil {
		t.Fatal(err)
	}
	setup := registry.NewSetup(nil, "minecraft")
	if err := registry.Vanilla(setup); err != nil {
		t.Fatal(err)
	}
	reg, err := setup.Freeze()
	if err != nil {
		t.Fatal(err)
	}
	w := &gameWorld{types: types, blocks: reg.Blocks, kinds: types.ByState(reg.Blocks)}
	w.Index = w.empty()
	return w
}

// empty is another index without points.
func (w *gameWorld) empty() *poi.Index { return poi.NewIndex(w.types, w.kinds, minY) }

// block is a block's default state.
func (w *gameWorld) block(t testing.TB, name string) uint32 {
	t.Helper()
	b, ok := w.blocks.Block(name)
	if !ok {
		t.Fatalf("no block %s", name)
	}
	return b
}

// all are every type there is.
func (w *gameWorld) all() (kinds []poi.Kind) {
	for k := range w.types.Len() {
		kinds = append(kinds, poi.Kind(k)) //nolint:gosec // a few types
	}
	return kinds
}

// TestChanged checks that points come and go with their blocks, that another block of the same
// type changes nothing and that one of another type takes the place.
func TestChanged(t *testing.T) {
	w := newWorld(t)
	air, loom, rod := w.blocks.Air(), w.block(t, blockname.Loom), w.block(t, blockname.LightningRod)
	at := cube.Pos{-1, 70, 512}
	for _, step := range []struct {
		// old and block are the change, name the type there after it.
		old, block uint32
		name       string
	}{
		{air, loom, "minecraft:shepherd"},
		{loom, rod, "minecraft:lightning_rod"},
		{rod, w.block(t, blockname.WaxedOxidizedLightningRod), "minecraft:lightning_rod"},
		{rod, w.block(t, blockname.Stone), ""},
	} {
		w.Changed(at, step.old, step.block)
		p, ok := w.Nearest(at, 0, w.all())
		row, _ := w.types.Row(p.Kind)
		if ok != (step.name != "") || ok && (row.Name != step.name || p.Pos != at || w.Len() != 1) {
			t.Fatalf("%s: found %v %v at %v, %d points", step.name, ok, row.Name, p.Pos, w.Len())
		}
	}
}

// TestSetChunk checks that a chunk's blocks replace what was known in it and nothing beside it,
// and that the same blocks again leave nothing to save.
func TestSetChunk(t *testing.T) {
	w := newWorld(t)
	air, loom := w.blocks.Air(), w.block(t, blockname.Loom)
	beside, gone, stays := cube.Pos{16, 0, 0}, cube.Pos{1, 0, 1}, cube.Pos{2, 0, 2}
	for _, p := range []cube.Pos{beside, gone, stays} {
		w.Changed(p, air, loom)
	}
	found := []poi.Found{{Pos: stays, Block: loom}, {Pos: cube.Pos{3, 40, 3}, Block: w.block(t, blockname.Bell)}}
	w.SetChunk(mcdb.ChunkPos{0, 0}, found)
	if w.Len() != 3 {
		t.Fatalf("%d points, want 3", w.Len())
	}
	if _, ok := w.Nearest(gone, 0, w.all()); ok {
		t.Error("a point without its block stayed")
	}
	st := &levelKeys{keys: map[string][]byte{}}
	for range 2 {
		if err := w.Save(st, mcdb.Overworld); err != nil {
			t.Fatal(err)
		}
		w.SetChunk(mcdb.ChunkPos{0, 0}, found)
	}
	if st.writes != 3 {
		t.Errorf("%d writes, want the types, the list and the region once", st.writes)
	}
}

// TestNearest checks the reach along each axis and which of two as near is found.
func TestNearest(t *testing.T) {
	w := newWorld(t)
	air, loom := w.blocks.Air(), w.block(t, blockname.Loom)
	const reach = 256
	at := cube.Pos{0, 0, 0}
	w.Changed(at, air, loom)
	for axis := range 3 {
		for _, off := range []int{reach, reach + 1, -reach, -reach - 1} {
			from := at
			from[axis] += off
			if _, ok := w.Nearest(from, reach, w.all()); ok != (max(off, -off) == reach) {
				t.Errorf("from %v: found %v", from, ok)
			}
		}
	}
	if _, ok := w.Nearest(cube.Pos{200, 160, 200}, reach, w.all()); ok {
		t.Error("found one too far away in a straight line")
	}
	w.Changed(cube.Pos{-10, 0, 0}, air, loom)
	if p, _ := w.Nearest(cube.Pos{-5, 0, 0}, reach, w.all()); p.Pos != (cube.Pos{-10, 0, 0}) {
		t.Errorf("found %v, want the one in the lower chunk", p.Pos)
	}
}

// TestSaveLoad checks that a dimension's points come back, from a world whose types have other
// IDs too, that a type not known is left out and that a full disk loses nothing.
func TestSaveLoad(t *testing.T) {
	w := newWorld(t)
	air := w.blocks.Air()
	loom, far := cube.Pos{-3, -64, 5}, cube.Pos{700, 319, -600}
	w.Changed(loom, air, w.block(t, blockname.Loom))
	w.Changed(far, air, w.block(t, blockname.Bell))
	st := &levelKeys{keys: map[string][]byte{}, full: true}
	if w.Save(st, mcdb.Nether) == nil {
		t.Fatal("a full disk was not reported")
	}
	st.full = false
	if err := w.Save(st, mcdb.Nether); err != nil {
		t.Fatal(err)
	}
	again := w.empty()
	if err := again.Load(st, mcdb.Nether); err != nil || again.Len() != 2 {
		t.Fatalf("loaded %d points, %v", again.Len(), err)
	}
	if p, ok := again.Nearest(far, 0, w.all()); !ok || p.Pos != far {
		t.Fatalf("found %v %v, want %v", p, ok, far)
	}
	if other := w.empty(); other.Load(st, mcdb.Overworld) != nil || other.Len() != 0 {
		t.Error("another dimension got the points")
	}

	st.keys[dbkey.POITypes] = mcdb.AppendPOITypes(nil, []mcdb.POIType{{ID: 2, Name: "minecraft:meeting"}, {ID: 5, Name: "minecraft:gone"}})
	moved := w.empty()
	if err := moved.Load(st, mcdb.Nether); err != nil {
		t.Fatal(err)
	}
	meeting, _ := w.types.ByName("minecraft:meeting")
	shepherd, _ := w.types.ByName("minecraft:shepherd")
	if p, ok := moved.Nearest(loom, 0, w.all()); shepherd == 2 && (!ok || p.Kind != meeting) {
		t.Errorf("found %v %v, want the type the world's table names", p, ok)
	}
	if moved.Len() != 1 {
		t.Errorf("%d points, want the one of a known type", moved.Len())
	}
}

// BenchmarkChanged is a block change that no point has a part in, and one that puts a point and
// takes it again: neither allocates.
func BenchmarkChanged(b *testing.B) {
	w := newWorld(b)
	air, stone, loom := w.blocks.Air(), w.block(b, blockname.Stone), w.block(b, blockname.Loom)
	at := cube.Pos{1, 2, 3}
	w.Changed(at, air, loom)
	b.Run("none", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			w.Changed(at, air, stone)
		}
	})
	b.Run("point", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			w.Changed(at, air, loom)
			w.Changed(at, loom, air)
		}
	})
	b.Run("chunk without points", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			w.SetChunk(mcdb.ChunkPos{40, 40}, nil)
		}
	})
}
