package fire_test

import (
	"testing"
	"time"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/block/attach"
	"github.com/helix-bedrock/helix/block/fire"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/testwait"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// nopTicker is the block ticker after fire in these tests: it does nothing.
type nopTicker struct{}

// RandomTicks reports no random ticks.
func (nopTicker) RandomTicks(uint32, uint8) bool { return false }

// RandomTick does nothing.
func (nopTicker) RandomTick(*world.Region, cube.Pos, uint32, uint8) {}

// QueuedTick does nothing.
func (nopTicker) QueuedTick(*world.Region, cube.Pos, uint32) {}

// Placed does nothing.
func (nopTicker) Placed(*world.Region, cube.Pos, uint32, uint8) {}

// NeighbourChanged does nothing.
func (nopTicker) NeighbourChanged(*world.Region, cube.Pos, cube.Pos, uint32, uint8) {}

// TestCampfireRelitUnderWaterStaysLit checks a campfire with water above it can be relit and
// stays lit until a neighbour changes, as in BDS: its onPlace runs only when the block type
// changes, not when it is lit.
func TestCampfireRelitUnderWaterStaysLit(t *testing.T) {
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
	yr, _ := mcdb.Overworld.Range()
	flat, err := world.ParseFlat("", reg.Blocks, reg.Biomes, yr)
	if err != nil {
		t.Fatal(err)
	}
	support, err := attach.New(reg.Blocks)
	if err != nil {
		t.Fatal(err)
	}
	ft := fire.NewTicker(reg, support, fire.Rules{DoFireTick: true}, nil, nopTicker{})
	conf := world.DefaultConfig()
	conf.Store, conf.Blocks, conf.Biomes, conf.Generator, conf.Ticker = db, reg.Blocks, reg.Biomes, flat, ft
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
	campfire, ok := reg.Blocks.Block(blockname.Campfire)
	if !ok {
		t.Fatal("no campfire")
	}
	water, ok := reg.Blocks.Block(blockname.Water)
	if !ok {
		t.Fatal("no water")
	}
	var placedLit, relit, litAfterRelight, litAfterNeighbour bool
	regiontest.Run(d, mcdb.ChunkPos{}, func(r *world.Region) {
		at := cube.Pos{8, -60, 8}
		r.SetBlock(at.Side(cube.FaceUp), 0, water)
		r.SetBlock(at, 0, campfire)
		b, _ := r.Block(at, 0)
		placedLit = ft.CampfireLit(b)
		relit = ft.LightCampfire(r, at)
		b, _ = r.Block(at, 0)
		litAfterRelight = ft.CampfireLit(b)
		r.UpdateNeighbours(at.Side(cube.FaceEast))
		b, _ = r.Block(at, 0)
		litAfterNeighbour = ft.CampfireLit(b)
	})
	if placedLit {
		t.Error("campfire placed under water is lit, want out")
	}
	if !relit || !litAfterRelight {
		t.Errorf("relit %v, lit after relight %v; want both true", relit, litAfterRelight)
	}
	if litAfterNeighbour {
		t.Error("campfire still lit after a neighbour changed, want out")
	}
}
