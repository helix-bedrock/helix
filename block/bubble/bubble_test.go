package bubble

import (
	"testing"
	"time"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/block/liquid"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// testWorld opens a flat overworld whose ticker is a bubble Ticker over liquids and loads
// the chunks around chunk 0.
func testWorld(t *testing.T) (*registry.Blocks, *Ticker, *world.Dimension) {
	t.Helper()
	s := registry.NewSetup(nil, "minecraft")
	if err := registry.Vanilla(s); err != nil {
		t.Fatal(err)
	}
	reg, err := s.Freeze()
	if err != nil {
		t.Fatal(err)
	}
	db, err := mcdb.Config{Blocks: reg.Blocks}.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	rng, _ := mcdb.Overworld.Range()
	flat, err := world.ParseFlat("", reg.Blocks, reg.Biomes, rng)
	if err != nil {
		t.Fatal(err)
	}
	tk := NewTicker(reg.Blocks, liquid.New(reg.Blocks))
	conf := world.DefaultConfig()
	conf.Store, conf.Blocks, conf.Biomes, conf.Generator, conf.Ticker = db, reg.Blocks, reg.Biomes, flat, tk
	d, err := world.New(conf)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	v := d.AddViewer(func(packet.Packet) {}, func() {})
	t.Cleanup(v.Close)
	v.Move(mcdb.ChunkPos{}, 2)
	select {
	case <-v.Ready():
	case <-time.After(time.Minute):
		t.Fatal("zone never loaded")
	}
	return reg.Blocks, tk, d
}

// run runs f in the region holding chunk 0 and waits for it.
func run(d *world.Dimension, f func(r *world.Region)) {
	done := make(chan struct{})
	d.RunAt(mcdb.ChunkPos{}, func(r *world.Region) {
		defer close(done)
		f(r)
	})
	<-done
}

func TestColumnLifecycle(t *testing.T) {
	b, tk, d := testWorld(t)
	soul, _ := b.Block(blockname.SoulSand)
	magma, _ := b.Block(blockname.Magma)
	stone, _ := b.Block(blockname.Stone)
	water, _ := b.Block(blockname.Water)
	up, down := tk.columns[0], tk.columns[1]
	p := cube.Pos{2, -59, 2}
	at := func(r *world.Region, dy int, layer uint8) uint32 {
		v, _ := r.Block(p.Add(cube.Pos{0, dy, 0}), layer)
		return v
	}
	put := func(r *world.Region, dy int, block uint32) {
		q := p.Add(cube.Pos{0, dy, 0})
		r.SetBlock(q, 0, block)
		r.UpdateNeighbours(q)
	}
	// tickUp runs the queued ticks of the base and the column cells from the bottom up.
	tickUp := func(r *world.Region) {
		for dy := 0; dy <= 3; dy++ {
			q := p.Add(cube.Pos{0, dy, 0})
			bl, _ := r.Block(q, 0)
			tk.QueuedTick(r, q, bl)
		}
	}
	var fail string
	run(d, func(r *world.Region) {
		put(r, 0, soul)
		for dy := 1; dy <= 3; dy++ {
			put(r, dy, water)
		}
		if !r.HasScheduledTick(p, soul) {
			fail = "water above soul sand queued no tick"
			return
		}
		tickUp(r)
		for dy := 1; dy <= 3; dy++ {
			if at(r, dy, 0) != up || at(r, dy, 1) != water {
				fail = "soul sand did not make an upward column holding water"
				return
			}
		}
		if at(r, 4, 0) != b.Air() {
			fail = "the column climbed out of the water"
			return
		}
		put(r, 0, magma)
		tickUp(r)
		for dy := 1; dy <= 3; dy++ {
			if at(r, dy, 0) != down {
				fail = "magma did not turn the column down"
				return
			}
		}
		put(r, 0, stone)
		tickUp(r)
		for dy := 1; dy <= 3; dy++ {
			if at(r, dy, 0) != water || at(r, dy, 1) != b.Air() {
				fail = "a column without a base did not turn back into water"
				return
			}
		}
		// A column with no water goes at once.
		r.SetBlock(p.Add(cube.Pos{0, 5, 0}), 0, up)
		if at(r, 5, 0) != b.Air() {
			fail = "a dry column stayed"
		}
	})
	if fail != "" {
		t.Fatal(fail)
	}
}
