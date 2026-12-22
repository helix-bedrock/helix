package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"
)

// TestStructureTurnCells checks cells and entities against the turns measured on BDS: mirror
// first, then rotation, cells in size-1, entities in whole sizes, BDS's yaw pairing.
func TestStructureTurnCells(t *testing.T) {
	size := [3]int32{4, 2, 3}
	for _, c := range []struct {
		turn   structureTurn
		x, z   int32
		wx, wz int32
	}{
		{structureTurn{}, 1, 2, 1, 2},
		{structureTurn{rotation: 1}, 1, 0, 2, 1},
		{structureTurn{rotation: 2}, 1, 0, 2, 2},
		{structureTurn{rotation: 3}, 1, 0, 0, 2},
		{structureTurn{mirror: protocol.StructureMirrorXAxis}, 1, 0, 1, 2},
		{structureTurn{mirror: protocol.StructureMirrorZAxis}, 1, 0, 2, 0},
		{structureTurn{rotation: 1, mirror: protocol.StructureMirrorXAxis}, 1, 0, 0, 1},
	} {
		x, y, z := c.turn.cell(size, c.x, 1, c.z)
		if x != c.wx || y != 1 || z != c.wz {
			t.Errorf("%+v cell (%d,%d): got (%d,%d,%d), want (%d,1,%d)", c.turn, c.x, c.z, x, y, z, c.wx, c.wz)
		}
	}
	box := [3]int32{16, 4, 16}
	for _, c := range []struct {
		turn structureTurn
		want mgl32.Vec3
		yaw  float32
	}{
		{structureTurn{}, mgl32.Vec3{3.5, 1, 9.25}, 30},
		{structureTurn{rotation: 1}, mgl32.Vec3{6.75, 1, 3.5}, 120},
		{structureTurn{rotation: 2}, mgl32.Vec3{12.5, 1, 6.75}, -150},
		{structureTurn{mirror: protocol.StructureMirrorZAxis}, mgl32.Vec3{12.5, 1, 9.25}, 150},
	} {
		got, yaw := c.turn.entity(box, mgl32.Vec3{3.5, 1, 9.25}, 30)
		if got != c.want || yaw != c.yaw {
			t.Errorf("%+v entity: got %v yaw %v, want %v yaw %v", c.turn, got, yaw, c.want, c.yaw)
		}
	}
	for _, c := range []struct {
		turn   structureTurn
		pitch  float32
		motion mgl32.Vec3
	}{
		{structureTurn{}, 20, mgl32.Vec3{1, 2, 3}},
		{structureTurn{rotation: 1}, 20, mgl32.Vec3{-3, 2, 1}},
		{structureTurn{rotation: 3}, 20, mgl32.Vec3{3, 2, -1}},
		{structureTurn{mirror: protocol.StructureMirrorXAxis}, -20, mgl32.Vec3{1, 2, -3}},
		{structureTurn{rotation: 1, mirror: protocol.StructureMirrorZAxis}, -20, mgl32.Vec3{-3, 2, -1}},
		{structureTurn{mirror: protocol.StructureMirrorBothAxes}, 20, mgl32.Vec3{-1, 2, -3}},
	} {
		pitch, motion := c.turn.pitch(20), c.turn.motion(mgl32.Vec3{1, 2, 3})
		if pitch != c.pitch || motion != c.motion {
			t.Errorf("%+v: got pitch %v motion %v, want %v %v", c.turn, pitch, motion, c.pitch, c.motion)
		}
	}
	if got := (structureTurn{rotation: 1}).placedSize(size); got != [3]int32{3, 2, 4} {
		t.Errorf("placed size %v", got)
	}
}

// TestStructureTurnStates checks block states against BDS's measured tables.
func TestStructureTurnStates(t *testing.T) {
	r90 := structureTurn{rotation: 1}
	mx := structureTurn{mirror: protocol.StructureMirrorXAxis}
	for _, c := range []struct {
		turn structureTurn
		name string
		in   map[string]any
		key  string
		want any
	}{
		{r90, "minecraft:dispenser", map[string]any{"facing_direction": int32(2)}, "facing_direction", int32(5)},
		{mx, "minecraft:dispenser", map[string]any{"facing_direction": int32(2)}, "facing_direction", int32(3)},
		{r90, "minecraft:chest", map[string]any{"minecraft:cardinal_direction": "west"}, "minecraft:cardinal_direction", "north"},
		{r90, "minecraft:oak_trapdoor", map[string]any{"direction": int32(0)}, "direction", int32(2)},
		{r90, "minecraft:tripwire_hook", map[string]any{"direction": int32(0)}, "direction", int32(1)},
		{mx, "minecraft:oak_door", map[string]any{"minecraft:cardinal_direction": "east", "door_hinge_bit": uint8(0)}, "minecraft:cardinal_direction", "west"},
		{mx, "minecraft:oak_door", map[string]any{"minecraft:cardinal_direction": "east", "door_hinge_bit": uint8(0)}, "door_hinge_bit", uint8(1)},
		{r90, "minecraft:rail", map[string]any{"rail_direction": int32(6)}, "rail_direction", int32(7)},
		{mx, "minecraft:standing_sign", map[string]any{"ground_sign_direction": int32(1)}, "ground_sign_direction", int32(7)},
		{r90, "minecraft:vine", map[string]any{"vine_direction_bits": int32(1 | 8)}, "vine_direction_bits", int32(2 | 1)},
		{r90, "minecraft:oak_log", map[string]any{"pillar_axis": "x"}, "pillar_axis", "z"},
		{r90, "minecraft:lever", map[string]any{"lever_direction": "up_east_west"}, "lever_direction", "up_north_south"},
	} {
		c.turn.turnStates(c.name, c.in)
		if c.in[c.key] != c.want {
			t.Errorf("%s %s %+v: got %v, want %v", c.name, c.key, c.turn, c.in[c.key], c.want)
		}
	}
}

// TestStructureIntegrity checks the Mersenne Twister draw and the seed parsing.
func TestStructureIntegrity(t *testing.T) {
	if got := mtFirst(5489); got != 3499211612 {
		t.Errorf("mt19937(5489) first output %d", got)
	}
	if !structureKeeps(100, 7, 3) || structureKeeps(0, 7, 3) {
		t.Error("integrity 100 keeps all, 0 none")
	}
	kept := 0
	for i := range int32(10000) {
		if structureKeeps(50, 123, i) {
			kept++
		}
	}
	if kept < 4700 || kept > 5300 {
		t.Errorf("integrity 50 kept %d of 10000", kept)
	}
	for in, want := range map[string]uint32{"abc": 96354, "-5": 0xfffffffb, "42": 42} {
		if got := StructureSeed(in); got != want {
			t.Errorf("seed %q: %d, want %d", in, got, want)
		}
	}
}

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
		turn: structureTurn{rotation: 1},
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
	structureTurn{rotation: 1}.structureBlock(sb)
	// The box took x 1 to 5 and z 2 to 8; a quarter turn puts it at x -7 to -1, z 1 to 5.
	if sb.Offset != [3]int32{-7, 0, 1} || sb.Size != [3]int32{6, 5, 4} || sb.Rotation != 1 || sb.Mirror != protocol.StructureMirrorXAxis {
		t.Errorf("saving block: offset %v size %v rotation %d mirror %d", sb.Offset, sb.Size, sb.Rotation, sb.Mirror)
	}
	sb = &StructureBlock{Mode: StructureModeLoad, Offset: [3]int32{1, 0, 0}, Size: [3]int32{4, 5, 6}, Rotation: 3, Mirror: protocol.StructureMirrorZAxis}
	structureTurn{rotation: 2, mirror: protocol.StructureMirrorZAxis}.structureBlock(sb)
	if sb.Offset != [3]int32{1, 0, -3} || sb.Size != [3]int32{4, 5, 6} || sb.Rotation != 1 || sb.Mirror != protocol.StructureMirrorNone {
		t.Errorf("loading block: offset %v size %v rotation %d mirror %d", sb.Offset, sb.Size, sb.Rotation, sb.Mirror)
	}
}
