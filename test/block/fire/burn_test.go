package fire_test

import (
	"math/rand/v2"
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

// TestBurnTellsBeforeTheRoll checks fire tells of a block it tries to burn even when the
// block does not catch, as BDS's fire lets a beehive's bees out on every try.
func TestBurnTellsBeforeTheRoll(t *testing.T) {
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
	ft := fire.NewTicker(reg, support, fire.Rules{DoFireTick: true}, nil, nil)
	told := 0
	ft.SetBurn(func(*world.Region, cube.Pos, uint32) { told++ })
	conf := world.DefaultConfig()
	conf.Store, conf.Blocks, conf.Biomes, conf.Generator = db, reg.Blocks, reg.Biomes, flat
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
	hive, ok := reg.Blocks.Block(blockname.Beehive)
	if !ok {
		t.Fatal("no beehive")
	}
	regiontest.Run(d, mcdb.ChunkPos{}, func(r *world.Region) {
		at := cube.Pos{8, -60, 8}
		r.SetBlock(at, 0, hive)
		// Odds so long the hive never catches.
		ft.Burn(r, at.Side(cube.FaceEast), at, 1<<30, 0, rand.New(rand.NewPCG(1, 2))) //nolint:gosec // test
	})
	if told != 1 {
		t.Fatalf("told %d times, want 1", told)
	}
}
