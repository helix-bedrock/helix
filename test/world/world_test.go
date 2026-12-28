package world_test

import (
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/internal/inside"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/internal/testwait"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

func TestViewerAndSave(t *testing.T) {
	reg := regtest.Vanilla(t)
	dir := t.TempDir()
	d, db := regiontest.OpenFlatIn(t, reg, dir, nil)

	var mu sync.Mutex
	sent := map[protocol.ChunkPos]*packet.LevelChunk{}
	answers := make(chan *packet.SubChunk, 1)
	v := d.AddViewer(func(p packet.Packet) {
		if pk, ok := p.(*packet.SubChunk); ok {
			answers <- pk
		}
		if pk, ok := p.(*packet.LevelChunk); ok {
			mu.Lock()
			sent[pk.Position] = pk
			mu.Unlock()
		}
	}, func() {})
	const radius = 6
	v.Move(mcdb.ChunkPos{0, 0}, radius)
	select {
	case <-v.Ready():
	case <-time.After(testwait.Limit):
		t.Fatal("simulation zone never sent")
	}
	// The whole view arrives within a few ticks.
	deadline := time.Now().Add(testwait.Limit)
	want := len(world.InsideView(inside.Open(), mcdb.ChunkPos{}, radius))
	for {
		mu.Lock()
		n := len(sent)
		mu.Unlock()
		if n == want {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("sent %d chunks, want %d", n, want)
		}
		time.Sleep(10 * time.Millisecond)
	}

	// As BDS: no sub chunks in LevelChunk, the count to request as limit.
	mu.Lock()
	pk := sent[protocol.ChunkPos{0, 0}]
	mu.Unlock()
	if limit, ok := pk.SubChunkLimit.Value(); pk.SubChunkCount != 0 || !ok || limit != 1 {
		t.Errorf("LevelChunk count %d, limit %v, want 0 and 1", pk.SubChunkCount, pk.SubChunkLimit)
	}

	// Only the simulation zone and the ring beside it stay loaded.
	simChunks := len(heldChunks(d.SimulationDistance(), radius))
	regiontest.Poll(t, "the simulation zone and its ring loaded", func() bool { return regiontest.LoadedChunks(d) == simChunks })

	// Flat world: grass at -61 is in the lowest sub chunk, air above.
	v.SubChunks(&packet.SubChunkRequest{
		Position: protocol.SubChunkPos{0, -4, 0},
		Offsets:  []protocol.SubChunkOffset{{0, 0, 0}, {0, 1, 0}, {0, 30, 0}, {40, 0, 0}},
	})
	resp := <-answers
	results := []byte{protocol.SubChunkResultSuccess, protocol.SubChunkResultSuccess,
		protocol.SubChunkResultIndexOutOfBounds, protocol.SubChunkResultChunkNotFound}
	for i, e := range resp.SubChunkEntries {
		if e.Result != results[i] {
			t.Errorf("entry %d: result %d, want %d", i, e.Result, results[i])
		}
	}
	if e := resp.SubChunkEntries[0]; e.HeightMapType != protocol.HeightMapDataHasData {
		t.Errorf("height map type %d, want HasData", e.HeightMapType)
	}
	if e := resp.SubChunkEntries[1]; e.HeightMapType != protocol.HeightMapDataTooLow {
		t.Errorf("height map type above the ground %d, want TooLow", e.HeightMapType)
	}

	stone, _ := reg.Blocks.Block(blockname.Stone)
	regiontest.Run(d, mcdb.ChunkPos{0, 0}, func(r *world.Region) {
		if !r.SetBlock(cube.Pos{1, 100, 1}, 0, stone) {
			t.Error("chunk at the centre not loaded")
		}
		if r.SetBlock(cube.Pos{16 * 6, 100, 0}, 0, stone) {
			t.Error("chunk past the simulation zone's ring is loaded")
		}
	})
	v.Close()
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	db, err := mcdb.Config{Blocks: reg.Blocks}.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	col, err := db.LoadColumn(mcdb.ChunkPos{0, 0}, mcdb.Overworld)
	if err != nil {
		t.Fatal(err)
	}
	if got := col.Chunk.Block(1, 100, 1, 0); got != stone {
		t.Fatalf("saved block %s, want stone", reg.Blocks.Name(got))
	}
	grass, _ := reg.Blocks.Block(blockname.GrassBlock)
	if got := col.Chunk.Block(0, -61, 0, 0); got != grass {
		t.Fatalf("block at -61 is %s, want grass", reg.Blocks.Name(got))
	}
	// A chunk in the simulation zone ticked, which populates it (BDS's finalisation), so it
	// is saved as done; one only in view is saved as generated, still to be populated.
	ticked, err := db.LoadColumn(mcdb.ChunkPos{1, 0}, mcdb.Overworld)
	if err != nil {
		t.Fatalf("ticked chunk not saved: %v", err)
	}
	if ticked.Finalisation != chunk.FinalisationDone {
		t.Fatalf("ticked chunk saved with finalisation %d, want done", ticked.Finalisation)
	}
	seen, err := db.LoadColumn(mcdb.ChunkPos{5, 0}, mcdb.Overworld)
	if err != nil {
		t.Fatalf("chunk only in view not saved: %v", err)
	}
	if seen.Finalisation != chunk.FinalisationNeedsPopulation {
		t.Fatalf("chunk only in view saved with finalisation %d, want needs population", seen.Finalisation)
	}
	if got := seen.Chunk.Block(0, -61, 0, 0); got != grass {
		t.Fatalf("chunk only in view: block at -61 is %s, want grass", reg.Blocks.Name(got))
	}
}

// TestRegions checks that regions merge when players come close and split
// when they part, and that RunAt loads a chunk nobody holds.
func TestRegions(t *testing.T) {
	reg := regtest.Vanilla(t)
	d := regiontest.OpenFlat(t, reg, nil)
	nop := func(packet.Packet) {}
	a := d.AddViewer(nop, func() {})
	b := d.AddViewer(nop, func() {})
	defer a.Close()
	defer b.Close()
	count := func(n int) func() bool { return func() bool { return len(d.Regions()) == n } }

	a.Move(mcdb.ChunkPos{0, 0}, 2)
	b.Move(mcdb.ChunkPos{1000, 0}, 2)
	regiontest.Poll(t, "two regions", count(2))
	b.Move(mcdb.ChunkPos{3, 0}, 2)
	regiontest.Poll(t, "a merge", count(1))
	regiontest.Poll(t, "both zones loaded", func() bool {
		r := d.Regions()
		return len(r) == 1 && r[0].Viewers == 2 && r[0].Chunks > 0
	})
	b.Move(mcdb.ChunkPos{1000, 0}, 2)
	regiontest.Poll(t, "a split", count(2))

	stone, _ := reg.Blocks.Block(blockname.Stone)
	regiontest.Run(d, mcdb.ChunkPos{-500, 0}, func(r *world.Region) {
		if !r.SetBlock(cube.Pos{-500 * 16, 0, 0}, 0, stone) {
			t.Error("RunAt ran before its chunk was loaded")
		}
	})
	regiontest.Poll(t, "the RunAt region to go", count(2))
}

// TestEntities checks that players see each other within BDS's 57-chunk
// disc, or one set while running, get each other's movement, and are told
// when one leaves.
func TestEntities(t *testing.T) {
	reg := regtest.Vanilla(t)
	d := regiontest.OpenFlat(t, reg, nil)
	removed := make(chan *world.Region, 2) // where each player was as its removal ran
	add := func(id uint64, pos mgl32.Vec3) (*world.Entity, *regiontest.PacketLog, *world.Viewer) {
		rec := &regiontest.PacketLog{}
		v := d.AddViewer(rec.Add, func() {})
		v.Move(regiontest.ChunkOf(pos), 2)
		e := d.AddEntity(world.EntityConfig{
			UniqueID: int64(id), RuntimeID: id, Pos: pos, Viewer: v, //nolint:gosec // test IDs
			Spawn: func(e *world.Entity) []packet.Packet {
				return []packet.Packet{&packet.AddPlayer{EntityRuntimeID: e.RuntimeID()}}
			},
			Move: func(e *world.Entity) packet.Packet {
				return &packet.MovePlayer{EntityRuntimeID: e.RuntimeID(), Position: e.Position()}
			},
			Removed: func(e *world.Entity) { removed <- e.Region() },
		})
		return e, rec, v
	}
	a, recA, va := add(1, mgl32.Vec3{0, 0, 0})
	b, recB, vb := add(2, mgl32.Vec3{3 * 16, 0, 0})
	defer va.Close()
	defer vb.Close()
	sees := func(rec *regiontest.PacketLog, id uint64) func() bool {
		return func() bool {
			return rec.Has(func(p packet.Packet) bool { pk, ok := p.(*packet.AddPlayer); return ok && pk.EntityRuntimeID == id })
		}
	}
	regiontest.Poll(t, "a to see b", sees(recA, 2))
	regiontest.Poll(t, "b to see a", sees(recB, 1))

	move := func(pos mgl32.Vec3) {
		regiontest.Run(d, mcdb.ChunkPos{3, 0}, func(*world.Region) { b.Apply(world.Movement{Pos: pos}) })
	}
	move(mgl32.Vec3{3*16 + 1, 0, 0})
	regiontest.Poll(t, "a to get b's movement", func() bool {
		return recA.Has(func(p packet.Packet) bool { pk, ok := p.(*packet.MovePlayer); return ok && pk.Position[0] == 3*16+1 })
	})
	if recB.Has(func(p packet.Packet) bool { _, ok := p.(*packet.MovePlayer); return ok }) {
		t.Fatal("b was sent its own movement")
	}

	// Out of the disc: b at 5 chunks is removed for a.
	move(mgl32.Vec3{5 * 16, 0, 0})
	regiontest.Poll(t, "a to lose b", func() bool {
		return recA.Has(func(p packet.Packet) bool { pk, ok := p.(*packet.RemoveActor); return ok && pk.EntityUniqueID == 2 })
	})

	// A wider disc set while running shows b again; one wider than the
	// gap between regions is refused.
	recA.Reset()
	if err := d.SetEntityViewRadius2(65); err == nil {
		t.Fatal("a disc wider than the gap between regions was accepted")
	}
	if err := d.SetEntityViewRadius2(36); err != nil {
		t.Fatal(err)
	}
	regiontest.Poll(t, "a to see b in a wider disc", sees(recA, 2))

	b.Remove()
	select {
	case r := <-removed:
		if r == nil {
			t.Error("b had no region while its removal ran")
		}
	case <-time.After(testwait.Limit):
		t.Fatal("b never removed")
	}
	// Once removed, b is in no region: nothing that still holds it finds it where it was.
	regiontest.Poll(t, "b in no region", func() bool { return b.Region() == nil })
	_ = a
}

// TestEntityHandOff checks that an entity cannot move into an unloaded
// chunk, goes to the region of the chunk it moved to, and unloads with its
// chunk.
func TestEntityHandOff(t *testing.T) {
	reg := regtest.Vanilla(t)
	d := regiontest.OpenFlat(t, reg, nil)
	spawn := func(e *world.Entity) []packet.Packet {
		return []packet.Packet{&packet.AddPlayer{EntityRuntimeID: e.RuntimeID()}}
	}
	player := func(id uint64, chunkX int32) (*regiontest.PacketLog, *world.Viewer) {
		rec := &regiontest.PacketLog{}
		v := d.AddViewer(rec.Add, func() {})
		v.Move(mcdb.ChunkPos{chunkX, 0}, 2)
		d.AddEntity(world.EntityConfig{UniqueID: int64(id), RuntimeID: id, Pos: mgl32.Vec3{float32(chunkX*16 + 8), 0, 8}, Viewer: v, Spawn: spawn}) //nolint:gosec // test IDs
		return rec, v
	}
	recA, va := player(1, 0)
	recB, vb := player(2, 100)
	defer va.Close()
	// Until a's zone has loaded nothing may hold the mob's chunk yet, and the mob would go with
	// it as it unloads.
	for _, v := range []*world.Viewer{va, vb} {
		select {
		case <-v.Ready():
		case <-time.After(testwait.Limit):
			t.Fatal("zone never loaded")
		}
	}
	regiontest.Poll(t, "two regions", func() bool { return len(d.Regions()) == 2 })
	sees := func(rec *regiontest.PacketLog, id uint64) func() bool {
		return func() bool {
			return rec.Has(func(p packet.Packet) bool { pk, ok := p.(*packet.AddPlayer); return ok && pk.EntityRuntimeID == id })
		}
	}
	unloaded := make(chan struct{})
	mob := d.AddEntity(world.EntityConfig{
		UniqueID: 10, RuntimeID: 10, Pos: mgl32.Vec3{24, 0, 8}, Spawn: spawn,
		Unloaded: func(*world.Entity) { close(unloaded) },
	})
	regiontest.Poll(t, "a to see the mob", sees(recA, 10))

	var intoUnloaded, intoB bool
	regiontest.Run(d, mcdb.ChunkPos{1, 0}, func(*world.Region) {
		intoUnloaded = mob.Apply(world.Movement{Pos: mgl32.Vec3{50 * 16, 0, 8}})
		intoB = mob.Apply(world.Movement{Pos: mgl32.Vec3{101*16 + 8, 0, 8}})
	})
	if intoUnloaded || !intoB {
		t.Fatalf("moved into an unloaded chunk: %v, into b's region: %v", intoUnloaded, intoB)
	}
	regiontest.Poll(t, "b to see the mob", sees(recB, 10))
	regiontest.Poll(t, "a to lose the mob", func() bool {
		return recA.Has(func(p packet.Packet) bool { pk, ok := p.(*packet.RemoveActor); return ok && pk.EntityUniqueID == 10 })
	})

	// b leaves: the mob's chunk unloads and the mob with it.
	vb.Close()
	select {
	case <-unloaded:
	case <-time.After(testwait.Limit):
		t.Fatal("the mob never unloaded with its chunk")
	}
}

// TestTeleport checks that a player moving far away goes straight to the
// region there: the regions keep their IDs (no merge and split), the
// players it left lose it, and it sees the players it joined.
func TestTeleport(t *testing.T) {
	reg := regtest.Vanilla(t)
	d := regiontest.OpenFlat(t, reg, nil)
	add := func(id uint64, pos mgl32.Vec3) (*world.Entity, *regiontest.PacketLog, *world.Viewer) {
		rec := &regiontest.PacketLog{}
		v := d.AddViewer(rec.Add, func() {})
		v.Move(regiontest.ChunkOf(pos), 2)
		e := d.AddEntity(world.EntityConfig{
			UniqueID: int64(id), RuntimeID: id, Pos: pos, Viewer: v, //nolint:gosec // test IDs
			Spawn: func(e *world.Entity) []packet.Packet {
				return []packet.Packet{&packet.AddPlayer{EntityRuntimeID: e.RuntimeID()}}
			},
		})
		return e, rec, v
	}
	a, recA, va := add(1, mgl32.Vec3{0, 0, 0})
	_, recC, vc := add(3, mgl32.Vec3{16, 0, 0})
	_, _, vb := add(2, mgl32.Vec3{100 * 16, 0, 0})
	defer va.Close()
	defer vb.Close()
	defer vc.Close()
	sees := func(rec *regiontest.PacketLog, id uint64) func() bool {
		return func() bool {
			return rec.Has(func(p packet.Packet) bool { pk, ok := p.(*packet.AddPlayer); return ok && pk.EntityRuntimeID == id })
		}
	}
	lost := func(rec *regiontest.PacketLog, id int64) func() bool {
		return func() bool {
			return rec.Has(func(p packet.Packet) bool { pk, ok := p.(*packet.RemoveActor); return ok && pk.EntityUniqueID == id })
		}
	}
	regiontest.Poll(t, "a and c to see each other", func() bool { return sees(recA, 3)() && sees(recC, 1)() })
	ids := func() []uint64 {
		regions := d.Regions()
		out := make([]uint64, 0, len(regions))
		for _, r := range regions {
			out = append(out, r.ID)
		}
		return out
	}
	regiontest.Poll(t, "two regions", func() bool { return len(ids()) == 2 })
	before := ids()

	far := mgl32.Vec3{100 * 16, 0, 16}
	regiontest.Run(d, mcdb.ChunkPos{}, func(*world.Region) { a.Apply(world.Movement{Pos: far}) })
	va.Move(regiontest.ChunkOf(far), 2)
	regiontest.Poll(t, "a to see b", sees(recA, 2))
	regiontest.Poll(t, "c to lose a", lost(recC, 1))
	regiontest.Poll(t, "a to lose c", lost(recA, 3))
	if got := ids(); !slices.Equal(got, before) {
		t.Errorf("regions %v after the teleport, want %v kept", got, before)
	}
	for _, r := range d.Regions() {
		if r.Viewers != 1 && r.Viewers != 2 {
			t.Errorf("region %d has %d viewers", r.ID, r.Viewers)
		}
	}
}
