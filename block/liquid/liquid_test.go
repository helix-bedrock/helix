package liquid_test

import (
	"testing"
	"time"

	"github.com/helix-bedrock/helix/block/liquid"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// TestWaterSpreads pours a water source on a flat world and checks it
// spreads seven blocks out, one depth per block, and stays a source.
func TestWaterSpreads(t *testing.T) {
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
	defer func() { _ = db.Close() }()
	r, _ := mcdb.Overworld.Range()
	flat, err := world.ParseFlat("", reg.Blocks, reg.Biomes, r)
	if err != nil {
		t.Fatal(err)
	}
	liq := liquid.New(reg.Blocks)
	conf := world.DefaultConfig()
	conf.Store, conf.Blocks, conf.Biomes, conf.Generator, conf.Ticker = db, reg.Blocks, reg.Biomes, flat, liq
	d, err := world.New(conf)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = d.Close() }()
	v := d.AddViewer(func(packet.Packet) {}, func() {})
	defer v.Close()
	v.Move(mcdb.ChunkPos{}, 2)
	select {
	case <-v.Ready():
	case <-time.After(time.Minute):
		t.Fatal("zone never loaded")
	}
	source, _ := liq.Block(liquid.Water, 0)
	at := cube.Pos{8, -60, 8}
	run := func(fn func(*world.Region)) {
		done := make(chan struct{})
		d.RunAt(mcdb.ChunkPos{}, func(r *world.Region) { fn(r); close(done) })
		<-done
	}
	run(func(r *world.Region) {
		r.SetBlock(at, 0, source)
		r.UpdateNeighbours(at)
		r.ScheduleTick(at, source, liquid.TickDelay(liquid.Water, false), 0)
	})
	depth := func(r *world.Region, p cube.Pos) int {
		b, _ := r.Block(p, 0)
		if k, d, ok := liq.Liquid(b); ok && k == liquid.Water {
			return d
		}
		return -1
	}
	deadline := time.Now().Add(time.Minute)
	for {
		var got [9]int
		run(func(r *world.Region) {
			for i := range got {
				got[i] = depth(r, at.Add(cube.Pos{i, 0, 0}))
			}
		})
		if got == [9]int{0, 1, 2, 3, 4, 5, 6, 7, -1} {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("depths east of the source %v", got)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// TestWaterBesideBlueIce puts water beside blue ice, which turns it into brittle ice, and
// water under blue ice, which stays water.
func TestWaterBesideBlueIce(t *testing.T) {
	s := registry.NewSetup(nil, "minecraft")
	if err := registry.Vanilla(s); err != nil {
		t.Fatal(err)
	}
	reg, err := s.Freeze()
	if err != nil {
		t.Fatal(err)
	}
	blue, ok1 := reg.Blocks.Block("minecraft:blue_ice")
	brittle, ok2 := reg.Blocks.Block("minecraft:brittle_ice")
	if !ok1 || !ok2 {
		t.Skip("no blue or brittle ice")
	}
	db, err := mcdb.Config{Blocks: reg.Blocks}.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	r, _ := mcdb.Overworld.Range()
	flat, err := world.ParseFlat("", reg.Blocks, reg.Biomes, r)
	if err != nil {
		t.Fatal(err)
	}
	liq := liquid.New(reg.Blocks)
	conf := world.DefaultConfig()
	conf.Store, conf.Blocks, conf.Biomes, conf.Generator, conf.Ticker = db, reg.Blocks, reg.Biomes, flat, liq
	d, err := world.New(conf)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = d.Close() }()
	v := d.AddViewer(func(packet.Packet) {}, func() {})
	defer v.Close()
	v.Move(mcdb.ChunkPos{}, 2)
	select {
	case <-v.Ready():
	case <-time.After(time.Minute):
		t.Fatal("zone never loaded")
	}
	water, _ := liq.Block(liquid.Water, 3)
	beside, under := cube.Pos{8, -60, 8}, cube.Pos{4, -60, 4}
	var fail string
	done := make(chan struct{})
	d.RunAt(mcdb.ChunkPos{}, func(r *world.Region) {
		defer close(done)
		r.SetBlock(beside.Side(cube.FaceEast), 0, blue)
		r.SetBlock(under.Side(cube.FaceUp), 0, blue)
		for _, p := range []cube.Pos{beside, under} {
			r.SetBlock(p, 0, water)
			liq.Placed(r, p, water, 0)
		}
		if b, _ := r.Block(beside, 0); b != brittle {
			fail = "water beside blue ice did not turn into brittle ice"
		} else if b, _ := r.Block(under, 0); b != water {
			fail = "water under blue ice changed"
		}
	})
	<-done
	if fail != "" {
		t.Fatal(fail)
	}
}
