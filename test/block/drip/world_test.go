package drip_test

import (
	"testing"
	"time"

	"github.com/helix-bedrock/helix/block/drip"
	"github.com/helix-bedrock/helix/block/liquid"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/testwait"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// testTicker is a Ticker in a loaded flat overworld.
type testTicker struct {
	*drip.Ticker
	d *world.Dimension
}

// run runs f in the region holding chunk 0 and waits for it.
func (tk testTicker) run(f func(r *world.Region)) {
	regiontest.Run(tk.d, mcdb.ChunkPos{}, func(r *world.Region) {
		f(r)
	})
}

// testWorld opens a flat overworld whose ticker is a drip Ticker over liquids, with the
// falls recorded, and loads the chunks around chunk 0.
func testWorld(t *testing.T) (*registry.Blocks, testTicker, *recordFalls) {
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
	falls := &recordFalls{}
	tk := drip.NewTicker(reg.Blocks, nil, falls, liquid.New(reg.Blocks))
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
	return reg.Blocks, testTicker{Ticker: tk, d: d}, falls
}

// putAt sets a block and tells its neighbours.
func putAt(r *world.Region) func(pos cube.Pos, block uint32) {
	return func(pos cube.Pos, block uint32) {
		r.SetBlock(pos, 0, block)
		r.UpdateNeighbours(pos)
	}
}

// blockAt reads a block.
func blockAt(r *world.Region) func(pos cube.Pos) uint32 {
	return func(pos cube.Pos) uint32 { got, _ := r.Block(pos, 0); return got }
}
