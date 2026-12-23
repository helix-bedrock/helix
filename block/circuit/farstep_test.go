package circuit

import (
	"testing"
	"time"

	"github.com/helix-bedrock/helix/block/attach"
	"github.com/helix-bedrock/helix/block/liquid"
	"github.com/helix-bedrock/helix/internal/alloctest"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// TestFarStepAllocs has the look at what the views hold allocate nothing while no view moves.
func TestFarStepAllocs(t *testing.T) {
	ticker, d := farWorld(t)
	var tick int64
	regiontest.Run(d, mcdb.ChunkPos{}, func(r *world.Region) {
		tick = r.CurrentTick()
		step := func() {
			tick += 20
			ticker.farOf(r.Dimension()).step(r.Dimension(), tick)
		}
		step()
		step()
		if n := alloctest.PerCall(step); n != 0 {
			t.Errorf("%v allocations a look, want 0", n)
		}
	})
}

// farWorld opens a flat dimension ticked by a new Ticker, with one viewer holding the chunks
// around 0,0.
func farWorld(t *testing.T) (*Ticker, *world.Dimension) {
	t.Helper()
	reg := regtest.Vanilla(t)
	db, err := mcdb.Config{Blocks: reg.Blocks}.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	r, _ := mcdb.Overworld.Range()
	flat, err := world.ParseFlat("", reg.Blocks, reg.Biomes, r)
	if err != nil {
		t.Fatal(err)
	}
	attached, err := attach.New(reg.Blocks)
	if err != nil {
		t.Fatal(err)
	}
	ticker, err := NewTicker(reg, attached, func(*world.Region, cube.Pos, uint32) {}, liquid.New(reg.Blocks))
	if err != nil {
		t.Fatal(err)
	}
	conf := world.DefaultConfig()
	conf.Store, conf.Blocks, conf.Biomes, conf.Generator = db, reg.Blocks, reg.Biomes, flat
	conf.Ticker = ticker
	d, err := world.New(conf)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	d.SetBlockEntities(ticker.Entities(nil))
	v := d.AddViewer(func(packet.Packet) {}, func() {})
	t.Cleanup(v.Close)
	v.Move(mcdb.ChunkPos{}, 4)
	select {
	case <-v.Ready():
	case <-time.After(time.Minute):
		t.Fatal("zone never loaded")
	}
	return ticker, d
}
