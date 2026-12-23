package sim_test

import (
	"context"
	"testing"
	"time"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/helix/game/structure"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// TestStructureLoadWaits loads structures where nothing is loaded: they load no chunk
// themselves, wait over a restart and with only a part of their area ticking, and are placed
// once all of it ticks, the plain one whole and the animated one over time.
func TestStructureLoadWaits(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	const name = "mystructure:row"
	conf := sim.Config{Dir: t.TempDir()}
	size := [3]int32{40, 1, 1}
	plain, animated := cube.Pos{8000, -50, 8000}, cube.Pos{8000, -45, 8000}
	far := world.ChunkPos(8000, 8000)
	open := func() *sim.World {
		w, err := sim.Start(ctx, conf, 0)
		if err != nil {
			t.Fatal(err)
		}
		return w
	}
	shut := func(w *sim.World) {
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
	}
	do := func(w *sim.World, at mcdb.ChunkPos, fn func(r *world.Region)) {
		if err := w.Do(ctx, at, fn); err != nil {
			t.Fatal(err)
		}
	}
	saved := func(w *sim.World) (n int) {
		for _, prefix := range structure.RequestPrefixes(mcdb.Overworld) {
			if err := w.Host.Overworld().Store().ForEachLevel(prefix, func(string, []byte) bool { n++; return true }); err != nil {
				t.Fatal(err)
			}
		}
		return n
	}

	w := open()
	stone, _ := w.Host.Registry().Blocks.StateID(blockname.Stone, nil)
	do(w, mcdb.ChunkPos{}, func(r *world.Region) {
		from := cube.Pos{0, -40, 0}
		for x := range int(size[0]) {
			r.SetBlock(from.Add(cube.Pos{x, 0, 0}), 0, stone)
		}
		w.Host.SaveStructureFrom(r, name, from, size, player.StructureSave{IncludeBlocks: true, Disk: true}, func(err error) {
			if err != nil {
				t.Error(err)
			}
		})
	})
	eventually(t, "the structure saved", func() bool { _, err := w.Host.Structure(name); return err == nil })
	do(w, mcdb.ChunkPos{}, func(r *world.Region) {
		tpl, err := w.Host.Structure(name)
		if err != nil {
			t.Error(err)
			return
		}
		o := player.StructureLoad{Name: name, IncludeBlocks: true, Integrity: 100}
		if !w.Host.LoadStructureAt(r, tpl, plain, o) {
			t.Error("a load far away was not queued")
		}
		o.AnimationMode, o.AnimationTicks = protocol.AnimationModeBlocks, 10
		if !w.Host.LoadStructureAt(r, tpl, animated, o) {
			t.Error("an animated load far away was not queued")
		}
	})
	if w.Host.Overworld().RegionIDAt(far) != 0 {
		t.Error("the load loads its area itself")
	}
	if n := saved(w); n != 2 {
		t.Errorf("%d loads saved, want 2", n)
	}
	shut(w)

	w = open()
	defer shut(w)
	if n := saved(w); n != 2 {
		t.Fatalf("%d loads after the restart, want 2", n)
	}
	// Only the first of the three chunks: both wait on.
	const ticks = "testforblock 8000 -64 8000 air"
	console(w, "tickingarea add 8000 0 8000 8000 0 8000 part")
	eventually(t, "the first chunk to tick", func() bool { return console(w, ticks) != "-testforblock.outOfWorld" })
	start := w.Host.Overworld().CurrentTick()
	eventually(t, "some ticks", func() bool { return w.Host.Overworld().CurrentTick() > start+10 })
	do(w, far, func(r *world.Region) {
		if b, _ := r.Block(plain, 0); b == stone {
			t.Error("placed with a part of the area loaded")
		}
	})
	console(w, "tickingarea add 8000 0 8000 8040 0 8000 all")
	eventually(t, "both loads to finish", func() bool { return saved(w) == 0 })
	do(w, far, func(r *world.Region) {
		for _, at := range []cube.Pos{plain, animated} {
			for x := range int(size[0]) {
				if b, _ := r.Block(at.Add(cube.Pos{x, 0, 0}), 0); b != stone {
					t.Errorf("block %d of the row at %v missing", x, at)
				}
			}
		}
	})
}
