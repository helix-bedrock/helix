package liquid_test

import (
	"testing"
	"time"

	"github.com/helix-bedrock/helix/block/liquid"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/testwait"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// TestSpread pours a source on a flat world and checks how far it spreads and how much its
// depth grows per block: lava in the Nether runs as far as water, elsewhere half as far.
func TestSpread(t *testing.T) {
	for _, c := range []struct {
		name string
		kind liquid.Kind
		dim  mcdb.Dimension
		want [9]int
	}{
		{"water", liquid.Water, mcdb.Overworld, [9]int{0, 1, 2, 3, 4, 5, 6, 7, -1}},
		{"lava", liquid.Lava, mcdb.Overworld, [9]int{0, 2, 4, 6, -1, -1, -1, -1, -1}},
		{"lava in the Nether", liquid.Lava, mcdb.Nether, [9]int{0, 1, 2, 3, 4, 5, 6, 7, -1}},
	} {
		t.Run(c.name, func(t *testing.T) { spread(t, c.kind, c.dim, c.want) })
	}
}

// spread pours a source of kind on a flat world of dim and waits for want, the depths from the
// source eastwards, -1 for none.
func spread(t *testing.T, kind liquid.Kind, dim mcdb.Dimension, want [9]int) {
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
	r, _ := dim.Range()
	flat, err := world.ParseFlat("", reg.Blocks, reg.Biomes, r)
	if err != nil {
		t.Fatal(err)
	}
	liq := liquid.New(reg.Blocks)
	conf := world.DefaultConfig()
	conf.Dim = dim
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
	case <-time.After(testwait.Limit):
		t.Fatal("zone never loaded")
	}
	source, _ := liq.Block(kind, 0)
	at := cube.Pos{8, r[0] + 4, 8}
	run := func(fn func(*world.Region)) {
		regiontest.Run(d, mcdb.ChunkPos{}, fn)
	}
	run(func(r *world.Region) {
		r.SetBlock(at, 0, source)
		r.UpdateNeighbours(at)
		r.ScheduleTick(at, source, liquid.TickDelay(kind, dim), 0)
	})
	depth := func(r *world.Region, p cube.Pos) int {
		b, _ := r.Block(p, 0)
		if k, d, ok := liq.Liquid(b); ok && k == kind {
			return d
		}
		return -1
	}
	deadline := time.Now().Add(testwait.Limit)
	for {
		var got [9]int
		run(func(r *world.Region) {
			for i := range got {
				got[i] = depth(r, at.Add(cube.Pos{i, 0, 0}))
			}
		})
		if got == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("depths east of the source %v, want %v", got, want)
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
	case <-time.After(testwait.Limit):
		t.Fatal("zone never loaded")
	}
	water, _ := liq.Block(liquid.Water, 3)
	beside, under := cube.Pos{8, -60, 8}, cube.Pos{4, -60, 4}
	var fail string
	regiontest.Run(d, mcdb.ChunkPos{}, func(r *world.Region) {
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
	if fail != "" {
		t.Fatal(fail)
	}
}

// TestWaterloggedStairKeepsItsBack waterlogs an oak stair whose back faces
// east and checks, matching BDS, that its water spreads out of the open
// front and sides but not out of the back: the block east of the stair is
// only reached around the sides, so it ends up shallower than depth 1.
func TestWaterloggedStairKeepsItsBack(t *testing.T) {
	s := registry.NewSetup(nil, "minecraft")
	if err := registry.Vanilla(s); err != nil {
		t.Fatal(err)
	}
	reg, err := s.Freeze()
	if err != nil {
		t.Fatal(err)
	}
	// The default oak stair: weirdo_direction 0 (back east), upright.
	stair, ok := reg.Blocks.Block("minecraft:oak_stairs")
	if !ok {
		t.Fatal("no oak stairs")
	}
	if c := reg.Blocks.Properties(stair).LiquidClosed; c != 1<<cube.FaceEast|1<<cube.FaceDown {
		t.Fatalf("stair closes faces %b", c)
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
	case <-time.After(testwait.Limit):
		t.Fatal("zone never loaded")
	}
	source, _ := liq.Block(liquid.Water, 0)
	at := cube.Pos{8, -60, 8}
	run := func(fn func(*world.Region)) {
		regiontest.Run(d, mcdb.ChunkPos{}, fn)
	}
	run(func(r *world.Region) {
		r.SetBlock(at, 0, stair)
		r.SetBlock(at, 1, source)
		r.UpdateNeighbours(at)
		r.ScheduleTick(at, source, liquid.TickDelay(liquid.Water, mcdb.Overworld), 0)
	})
	depth := func(r *world.Region, p cube.Pos) int {
		b, _ := r.Block(p, 0)
		if k, d, ok := liq.Liquid(b); ok && k == liquid.Water {
			return d
		}
		return -1
	}
	// West (front), north, south (sides), east (back).
	want := [4]int{1, 1, 1, 3}
	sides := [4]cube.Face{cube.FaceWest, cube.FaceNorth, cube.FaceSouth, cube.FaceEast}
	deadline := time.Now().Add(testwait.Limit)
	for {
		var got [4]int
		run(func(r *world.Region) {
			for i, f := range sides {
				got[i] = depth(r, at.Side(f))
			}
		})
		if got == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("depths west, north, south, east of the stair %v, want %v", got, want)
		}
		time.Sleep(100 * time.Millisecond)
	}
}
