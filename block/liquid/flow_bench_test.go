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

// BenchmarkPush measures the current's push on an item-sized box in spreading water, the
// check every item and mob makes each tick.
func BenchmarkPush(b *testing.B) {
	s := registry.NewSetup(nil, "minecraft")
	if err := registry.Vanilla(s); err != nil {
		b.Fatal(err)
	}
	reg, err := s.Freeze()
	if err != nil {
		b.Fatal(err)
	}
	db, err := mcdb.Config{Blocks: reg.Blocks}.Open(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	rng, _ := mcdb.Overworld.Range()
	flat, err := world.ParseFlat("", reg.Blocks, reg.Biomes, rng)
	if err != nil {
		b.Fatal(err)
	}
	liq := liquid.New(reg.Blocks)
	conf := world.DefaultConfig()
	conf.Store, conf.Blocks, conf.Biomes, conf.Generator, conf.Ticker = db, reg.Blocks, reg.Biomes, flat, liq
	d, err := world.New(conf)
	if err != nil {
		b.Fatal(err)
	}
	defer func() { _ = d.Close() }()
	v := d.AddViewer(func(packet.Packet) {}, func() {})
	defer v.Close()
	v.Move(mcdb.ChunkPos{}, 2)
	select {
	case <-v.Ready():
	case <-time.After(time.Minute):
		b.Fatal("zone never loaded")
	}
	run := func(fn func(*world.Region)) {
		done := make(chan struct{})
		d.RunAt(mcdb.ChunkPos{}, func(r *world.Region) { fn(r); close(done) })
		<-done
	}
	// Each block of a 3x3 flowing pool has its own depth, so every flow reads its sides.
	run(func(r *world.Region) {
		for x := range 3 {
			for z := range 3 {
				w, _ := liq.Block(liquid.Water, x+z)
				r.SetBlock(cube.Pos{7 + x, -60, 7 + z}, 0, w)
			}
		}
	})
	box := liquid.Area{Min: cube.Pos{7, -60, 7}, Max: cube.Pos{8, -60, 8}}
	run(func(r *world.Region) {
		if liquid.Push(reg.Blocks, r, box, box) == ([3]float32{}) {
			b.Fatal("no push in flowing water")
		}
		b.ReportAllocs()
		b.ResetTimer()
		for range b.N {
			liquid.Push(reg.Blocks, r, box, box)
		}
	})
}
