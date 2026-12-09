package drip

import (
	"testing"
	"time"

	"github.com/helix-bedrock/helix/liquid"
	"github.com/helix-bedrock/helix/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// recordFalls notes what the icicle melting asks of the player side.
type recordFalls struct{ fell, broke []cube.Pos }

func (*recordFalls) Supports(uint32, cube.Face) bool { return true }
func (f *recordFalls) FallStalactite(_ *world.Region, pos cube.Pos, _ uint32, _ float32) bool {
	f.fell = append(f.fell, pos)
	return true
}
func (f *recordFalls) Break(_ *world.Region, pos cube.Pos, _ uint32) { f.broke = append(f.broke, pos) }

// TestMagmaMelts checks magma melting the block on it: a neighbour that may melt wakes the
// magma and water right above does not; ice melts into water, a snow layer loses a layer
// and its last layer goes, a hanging icicle tip falls and a root piece stays.
func TestMagmaMelts(t *testing.T) {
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
	rng, _ := mcdb.Overworld.Range()
	flat, err := world.ParseFlat("", reg.Blocks, reg.Biomes, rng)
	if err != nil {
		t.Fatal(err)
	}
	falls := &recordFalls{}
	tk := NewTicker(reg.Blocks, nil, falls, liquid.New(reg.Blocks))
	conf := world.DefaultConfig()
	conf.Store, conf.Blocks, conf.Biomes, conf.Generator, conf.Ticker = db, reg.Blocks, reg.Biomes, flat, tk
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
	b := reg.Blocks
	magma, _ := b.Block(nameMagma)
	ice, _ := b.Block(nameIce)
	water, _ := b.Block(nameWater)
	snow := func(h int32) uint32 {
		id, ok := b.StateID(nameSnowLayer, map[string]any{stateHeight: h, "covered_bit": uint8(0)})
		if !ok {
			t.Fatal("no snow layer state")
		}
		return id
	}
	icicle := func(hanging, attached uint8) uint32 {
		id, ok := b.StateID(nameIcicle, map[string]any{stateHanging: hanging, stateThickness: thicknessTip, stateAttached: attached})
		if !ok {
			t.Fatal("no icicle state")
		}
		return id
	}
	const y = -59
	var fail string
	done := make(chan struct{})
	d.RunAt(mcdb.ChunkPos{}, func(r *world.Region) {
		defer close(done)
		put := func(pos cube.Pos, block uint32) {
			r.SetBlock(pos, 0, block)
			r.UpdateNeighbours(pos)
		}
		at := func(pos cube.Pos) uint32 { got, _ := r.Block(pos, 0); return got }
		// melt ticks the magma at pos until the block above changes.
		melt := func(pos cube.Pos) uint32 {
			before := at(pos.Side(cube.FaceUp))
			for range 400 {
				tk.tickMagma(r, pos, magma)
				if now := at(pos.Side(cube.FaceUp)); now != before {
					return now
				}
			}
			return before
		}

		p := cube.Pos{2, y, 2}
		put(p, magma)
		put(p.Side(cube.FaceUp), water)
		if r.HasScheduledTick(p, magma) {
			fail = "water above woke the magma"
			return
		}
		put(p.Side(cube.FaceUp), ice)
		if !r.HasScheduledTick(p, magma) {
			fail = "ice above did not wake the magma"
			return
		}
		if got := melt(p); got != water {
			fail = "ice did not melt into water"
			return
		}

		p = cube.Pos{5, y, 5}
		put(p, magma)
		put(p.Side(cube.FaceUp), snow(2))
		if got := melt(p); got != snow(1) {
			fail = "snow did not lose a layer"
			return
		}
		put(p.Side(cube.FaceUp), snow(0))
		if got := melt(p); got != b.Air() {
			fail = "the last snow layer stayed"
			return
		}

		p = cube.Pos{8, y, 8}
		put(p, magma)
		put(p.Side(cube.FaceUp), icicle(0, 1))
		for range 400 {
			tk.tickMagma(r, p, magma)
		}
		if len(falls.fell)+len(falls.broke) != 0 {
			fail = "a root icicle melted"
			return
		}
		put(p.Side(cube.FaceUp), icicle(1, 0))
		for i := 0; i < 400 && len(falls.fell) == 0; i++ {
			tk.tickMagma(r, p, magma)
		}
		if len(falls.fell) == 0 || falls.fell[0] != p.Side(cube.FaceUp) {
			fail = "a hanging icicle tip did not fall"
		}
	})
	<-done
	if fail != "" {
		t.Fatal(fail)
	}
}
