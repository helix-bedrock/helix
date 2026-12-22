package world

import (
	"sync"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/mcdb"
)

// TestUntickedMoveHeld checks an entity moved in a loaded chunk that does not tick sends
// nothing to players until its chunk ticks, then sends its latest position once, while one
// in a ticking chunk sends its move at once.
func TestUntickedMoveHeld(t *testing.T) {
	reg := vanillaRegistry(t)
	d, db := openDim(t, reg, t.TempDir())
	defer func() { _ = db.Close() }()
	defer func() { _ = d.Close() }()
	v := d.AddViewer(func(packet.Packet) {}, func() {})
	defer v.Close()
	const radius = 8
	edge, inside := mcdb.ChunkPos{5, 0}, mcdb.ChunkPos{1, 0}
	v.Move(mcdb.ChunkPos{0, 0}, radius)
	ticking := func(pos mcdb.ChunkPos) (loaded, ticks bool) {
		done := make(chan struct{})
		if !d.RunIfLoaded(pos, func(r *Region) { ticks, loaded = r.ChunkTicked(pos); close(done) }) {
			return false, false
		}
		<-done
		return loaded, ticks
	}
	waitFor(t, "the edge chunk loaded, not ticking", func() bool { l, tk := ticking(edge); return l && !tk })
	waitFor(t, "the inside chunk ticking", func() bool { _, tk := ticking(inside); return tk })

	var mu sync.Mutex
	sent := map[uint64][]mgl32.Vec3{}
	conf := func(id uint64, pos mgl32.Vec3) EntityConfig {
		return EntityConfig{Pos: pos, UniqueID: int64(id), RuntimeID: id, Move: func(e *Entity) packet.Packet { //nolint:gosec // small test ids
			mu.Lock()
			sent[id] = append(sent[id], e.Position())
			mu.Unlock()
			return &packet.MoveActorAbsolute{EntityRuntimeID: id, Position: e.Position()}
		}}
	}
	moves := func(id uint64) []mgl32.Vec3 {
		mu.Lock()
		defer mu.Unlock()
		return append([]mgl32.Vec3(nil), sent[id]...)
	}
	var held, free *Entity
	runAt(t, d, edge, func(r *Region) { held = r.AddLoadedEntity(edge, conf(1, mgl32.Vec3{88.5, 0, 8.5})) })
	runAt(t, d, inside, func(r *Region) { free = r.AddLoadedEntity(inside, conf(2, mgl32.Vec3{24.5, 0, 8.5})) })
	first, last := mgl32.Vec3{88.75, 0, 8.5}, mgl32.Vec3{89.25, 0, 8.5}
	for _, p := range []mgl32.Vec3{first, last} {
		runAt(t, d, edge, func(*Region) { held.Apply(Movement{Pos: p, Rot: held.Rotation(), Tick: held.Tick()}) })
	}
	runAt(t, d, inside, func(*Region) {
		free.Apply(Movement{Pos: mgl32.Vec3{24.75, 0, 8.5}, Rot: free.Rotation(), Tick: free.Tick()})
	})
	// Once the ticking entity's move went out, the held one's would have gone in the same pass.
	waitFor(t, "the ticking entity's move", func() bool { return len(moves(2)) == 1 })
	var start int64
	runAt(t, d, edge, func(r *Region) { start = r.CurrentTick() })
	waitFor(t, "a few more ticks", func() bool {
		var now int64
		runAt(t, d, edge, func(r *Region) { now = r.CurrentTick() })
		return now >= start+5
	})
	if got := moves(1); len(got) != 0 {
		t.Fatalf("entity in a chunk that does not tick sent %v", got)
	}
	// The chunk starts ticking: the latest position goes out, once.
	v.Move(mcdb.ChunkPos{1, 0}, radius)
	waitFor(t, "the held move", func() bool { return len(moves(1)) > 0 })
	if got := moves(1); len(got) != 1 || got[0] != last {
		t.Fatalf("held entity sent %v, want only %v", got, last)
	}
}
