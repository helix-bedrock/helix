package bubble_test

import (
	"testing"
	"time"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/block/bubble"
	"github.com/helix-bedrock/helix/block/liquid"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/testwait"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// testWorld opens a flat overworld whose ticker is a bubble Ticker over liquids and loads
// the chunks around chunk 0.
func testWorld(t *testing.T) (*registry.Blocks, *bubble.Ticker, *world.Dimension) {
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
	tk := bubble.NewTicker(reg.Blocks, liquid.New(reg.Blocks))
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
	case <-time.After(testwait.Limit):
		t.Fatal("zone never loaded")
	}
	return reg.Blocks, tk, d
}

// run runs f in the region holding chunk 0 and waits for it.
func run(d *world.Dimension, f func(r *world.Region)) {
	regiontest.Run(d, mcdb.ChunkPos{}, func(r *world.Region) {
		f(r)
	})
}

// columnState is the bubble column that lifts (drag 0) or pulls down (drag 1).
func columnState(t *testing.T, b *registry.Blocks, drag uint8) uint32 {
	t.Helper()
	id, ok := b.StateID(blockname.BubbleColumn, map[string]any{statename.DragDown: drag})
	if !ok {
		t.Fatal("no bubble column state")
	}
	return id
}

func TestColumnLifecycle(t *testing.T) {
	b, tk, d := testWorld(t)
	soul, _ := b.Block(blockname.SoulSand)
	magma, _ := b.Block(blockname.Magma)
	stone, _ := b.Block(blockname.Stone)
	water, _ := b.Block(blockname.Water)
	up, down := columnState(t, b, 0), columnState(t, b, 1)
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
		if len(r.AppendTickDelays(nil, p)) != 0 {
			fail = "soul sand asked for a tick on the ordinary queue"
			return
		}
		beside := p.Add(cube.Pos{2, 0, 0})
		r.SetBlock(beside, 0, magma)
		r.SetBlock(beside.Side(cube.FaceUp), 0, water)
		r.UpdateNeighbours(beside.Side(cube.FaceUp))
		if len(r.AppendTickDelays(nil, beside)) != 1 {
			fail = "magma asked for no tick on the ordinary queue"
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

// TestPowderSnowLeavesWaterlessColumn builds a column, puts powder snow in its second layer
// (where a bucket pours it), washes the snow away with flowing water and takes the water's
// source away: as in BDS, the column stays with nothing in its second layer and keeps
// surviving its base checks.
func TestPowderSnowLeavesWaterlessColumn(t *testing.T) {
	b, tk, d := testWorld(t)
	soul, _ := b.Block(blockname.SoulSand)
	water, _ := b.Block(blockname.Water)
	snow, _ := b.Block(blockname.PowderSnow)
	stone, _ := b.Block(blockname.Stone)
	up := columnState(t, b, 0)
	p := cube.Pos{2, -59, 2}
	cell := p.Add(cube.Pos{0, 1, 0})
	source := cell.Add(cube.Pos{1, 0, 0})
	var fail string
	run(d, func(r *world.Region) {
		r.SetBlock(p, 0, soul)
		r.SetBlock(cell, 0, water)
		tk.QueuedTick(r, p, soul)
		if c, _ := r.Block(cell, 0); c != up {
			fail = "soul sand made no column"
			return
		}
		r.SetBlock(cell, 1, snow)
		r.UpdateNeighbours(cell)
		tk.QueuedTick(r, cell, up)
		if c, _ := r.Block(cell, 0); c != up {
			fail = "powder snow in the second layer took the column away"
			return
		}
		// The source is walled in, so its only way out is into the column.
		for _, f := range []cube.Face{cube.FaceDown, cube.FaceNorth, cube.FaceSouth, cube.FaceEast} {
			r.SetBlock(source.Side(f), 0, stone)
		}
		flowing, _ := tk.BlockTicker.(*liquid.Liquids).Block(liquid.Water, 0)
		r.SetBlock(source, 0, flowing)
		r.UpdateNeighbours(source)
		r.ScheduleTick(source, flowing, liquid.TickDelay(liquid.Water, mcdb.Overworld), 0)
	})
	if fail != "" {
		t.Fatal(fail)
	}
	wait := func(what string, cond func(r *world.Region) bool) {
		deadline := time.Now().Add(testwait.Limit)
		for {
			var ok bool
			run(d, func(r *world.Region) { ok = cond(r) })
			if ok {
				return
			}
			if time.Now().After(deadline) {
				t.Fatal(what)
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	wait("flowing water never washed the powder snow away", func(r *world.Region) bool {
		x, _ := r.Block(cell, 1)
		return b.Properties(x).Material == registry.MaterialWater
	})
	run(d, func(r *world.Region) {
		r.SetBlock(source, 0, b.Air())
		r.UpdateNeighbours(source)
	})
	wait("the flowing water never dried up", func(r *world.Region) bool {
		x, _ := r.Block(cell, 1)
		return x == b.Air()
	})
	run(d, func(r *world.Region) {
		tk.QueuedTick(r, cell, up)
		if c, _ := r.Block(cell, 0); c != up {
			fail = "the waterless column did not survive"
		}
	})
	if fail != "" {
		t.Fatal(fail)
	}
}
