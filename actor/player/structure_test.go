package player

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/game/structure"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"
)

// TestStructureSaveLoad saves a box from a real region (a void cell, a chest with an item
// and stone), sends it through BDS's stored form, and loads it turned a quarter: blocks and
// the chest land turned, the void cell leaves the world as it was.
func TestStructureSaveLoad(t *testing.T) {
	t.Parallel()
	p := testPlayer(t)
	p.s.structures = newStructureStore(nil)
	reg := p.s.reg
	table, err := newChestTable(reg.Blocks)
	if err != nil {
		t.Fatal(err)
	}
	p.s.chests = table
	db, err := mcdb.Config{Blocks: reg.Blocks, Upgrader: regtest.Upgrader(t)}.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	rng, _ := mcdb.Overworld.Range()
	flat, err := world.ParseFlat("", reg.Blocks, reg.Biomes, rng)
	if err != nil {
		t.Fatal(err)
	}
	conf := world.DefaultConfig()
	conf.Store, conf.Blocks, conf.Biomes, conf.Generator = db, reg.Blocks, reg.Biomes, flat
	d, err := world.New(conf)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = d.Close() }()
	teachTrials(t, p.s)
	d.SetBlockEntities(chestEntities{s: p.s})
	stone, _ := reg.Blocks.Block("minecraft:stone")
	glass, _ := reg.Blocks.Block("minecraft:glass")
	void, _ := reg.Blocks.Block(blockname.StructureVoid)
	chest, ok := reg.Blocks.StateID("minecraft:chest", map[string]any{cardinalState: "west"})
	if !ok {
		t.Fatal("no west chest")
	}
	ticket := d.KeepLoaded(world.Chunks(mcdb.ChunkPos{}), true)
	defer ticket.Release()
	freeze(d)
	at := cube.Pos{1, 10, 1}
	runIn(t, d, func(r *world.Region) {
		r.SetBlock(at, 0, stone)
		r.SetBlock(at.Add(cube.Pos{1, 0, 0}), 0, void)
		r.SetBlock(at.Add(cube.Pos{0, 0, 1}), 0, chest)
		var saved *mcdb.StructureTemplate
		s := p.s
		s.captureStructure(r, at, [3]int32{2, 1, 2}, captureOptions{blocks: true, entities: true}, func(t *mcdb.StructureTemplate) { saved = t })
		if saved == nil {
			t.Fatal("capture did not finish at once")
		}
		if saved.Layers[0][saved.Index(1, 0, 0)] != mcdb.StructureVoid {
			t.Error("structure void saved as a block")
		}
		if _, ok := saved.PositionData[saved.Index(0, 0, 1)]["block_entity_data"]; !ok {
			t.Error("chest block entity not saved")
		}
		raw, err := saved.Encode()
		if err != nil {
			t.Fatal(err)
		}
		back, err := mcdb.DecodeStructureTemplate(raw)
		if err != nil {
			t.Fatal(err)
		}
		to := cube.Pos{8, 12, 8}
		// The void cell lands on (9,12,9) after a quarter turn; what is there stays.
		r.SetBlock(to.Add(cube.Pos{1, 0, 1}), 0, glass)
		if queued := s.LoadStructureAt(r, back, to, StructureLoad{Rotation: 1, IncludeBlocks: true, IncludeEntities: true, Integrity: 100}); queued {
			t.Fatal("load queued with every chunk here")
		}
		// Quarter turn of a 2x2: (0,0)->(1,0), (1,0)->(1,1), (0,1)->(0,0), (1,1)->(0,1).
		if b, _ := r.Block(to.Add(cube.Pos{1, 0, 0}), 0); b != stone {
			t.Errorf("stone not turned: %s", reg.Blocks.Name(b))
		}
		if b, _ := r.Block(to.Add(cube.Pos{1, 0, 1}), 0); b != glass {
			t.Errorf("void cell changed the world: %s", reg.Blocks.Name(b))
		}
		b, _ := r.Block(to, 0)
		if reg.Blocks.Name(b) != "minecraft:chest" || reg.Blocks.States(b)[cardinalState] != "north" {
			t.Errorf("chest not turned: %s %v", reg.Blocks.Name(b), reg.Blocks.States(b))
		}
		if _, ok := r.BlockEntity(to); !ok {
			t.Error("chest block entity not placed")
		}
	})
}

// TestStructureTurnPair checks that a double chest's halves still point at each other when
// it is placed elsewhere and turned.
func TestStructureTurnPair(t *testing.T) {
	pl := &structurePlacement{
		t:    &mcdb.StructureTemplate{Size: [3]int32{2, 1, 3}, Origin: [3]int32{100, 60, -20}},
		at:   cube.Pos{8, 12, 8},
		turn: structure.Turn{Rotation: 1},
	}
	saved := map[string]any{nbtkey.PairX: int32(101), nbtkey.PairZ: int32(-20)}
	pl.turnPair(saved)
	if x, z := saved[nbtkey.PairX], saved[nbtkey.PairZ]; x != int32(10) || z != int32(9) {
		t.Errorf("partner at %v, %v, want 10, 9", x, z)
	}
}

// TestStructureTurnStructureBlock checks a structure block placed by another structure: its
// box turns around it.
func TestStructureTurnStructureBlock(t *testing.T) {
	sb := &StructureBlock{Mode: StructureModeSave, Offset: [3]int32{1, 0, 2}, Size: [3]int32{4, 5, 6}, Mirror: protocol.StructureMirrorXAxis}
	turnStructureBlock(structure.Turn{Rotation: 1}, sb)
	// The box took x 1 to 5 and z 2 to 8; a quarter turn puts it at x -7 to -1, z 1 to 5.
	if sb.Offset != [3]int32{-7, 0, 1} || sb.Size != [3]int32{6, 5, 4} || sb.Rotation != 1 || sb.Mirror != protocol.StructureMirrorXAxis {
		t.Errorf("saving block: offset %v size %v rotation %d mirror %d", sb.Offset, sb.Size, sb.Rotation, sb.Mirror)
	}
	sb = &StructureBlock{Mode: StructureModeLoad, Offset: [3]int32{1, 0, 0}, Size: [3]int32{4, 5, 6}, Rotation: 3, Mirror: protocol.StructureMirrorZAxis}
	turnStructureBlock(structure.Turn{Rotation: 2, Mirror: protocol.StructureMirrorZAxis}, sb)
	if sb.Offset != [3]int32{1, 0, -3} || sb.Size != [3]int32{4, 5, 6} || sb.Rotation != 1 || sb.Mirror != protocol.StructureMirrorNone {
		t.Errorf("loading block: offset %v size %v rotation %d mirror %d", sb.Offset, sb.Size, sb.Rotation, sb.Mirror)
	}
}
