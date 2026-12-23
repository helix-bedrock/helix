package world

import (
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/protocol/packet"
)

// A player's exceptions hide an entity from that player alone and shows it again, for any entity
// with the ID; an entity hidden by default is seen only by the players whose exceptions show it.
func TestVisibility(t *testing.T) {
	reg := vanillaRegistry(t)
	d, db := openDim(t, reg, t.TempDir())
	defer func() { _ = db.Close() }()
	defer func() { _ = d.Close() }()
	spawn := func(e *Entity) []packet.Packet {
		return []packet.Packet{&packet.AddPlayer{EntityRuntimeID: e.RuntimeID()}}
	}
	player := func(id uint64, x float32) (*Entity, *recorder, *Viewer) {
		rec := &recorder{}
		v := d.AddViewer(rec.send, func() {})
		pos := mgl32.Vec3{x, 0, 8}
		v.Move(chunkOf(pos), 2)
		e := d.AddEntity(EntityConfig{UniqueID: int64(id), RuntimeID: id, Pos: pos, Viewer: v, Spawn: spawn}) //nolint:gosec // test IDs
		return e, rec, v
	}
	a, recA, va := player(1, 8)
	b, recB, vb := player(2, 24)
	defer va.Close()
	defer vb.Close()
	count := func(rec *recorder, fn func(packet.Packet) bool) int {
		rec.mu.Lock()
		defer rec.mu.Unlock()
		n := 0
		for _, pk := range rec.pks {
			if fn(pk) {
				n++
			}
		}
		return n
	}
	spawned := func(rec *recorder, id uint64) int {
		return count(rec, func(p packet.Packet) bool { pk, ok := p.(*packet.AddPlayer); return ok && pk.EntityRuntimeID == id })
	}
	removed := func(rec *recorder, id int64) int {
		return count(rec, func(p packet.Packet) bool { pk, ok := p.(*packet.RemoveActor); return ok && pk.EntityUniqueID == id })
	}
	mobAt := mgl32.Vec3{16, 0, 8}
	// The mob asks to stay seen, as a ridden or leashed one does: hiding it still removes it.
	addMob := func() *Entity {
		return d.AddEntity(EntityConfig{UniqueID: 10, RuntimeID: 10, Pos: mobAt, Spawn: spawn, StaySeen: func(*Entity) bool { return true }})
	}
	mob := addMob()
	waitFor(t, "both players to see the mob and each other", func() bool {
		return spawned(recA, 10) == 1 && spawned(recB, 10) == 1 && spawned(recA, 2) == 1 && spawned(recB, 1) == 1
	})
	onA := func(fn func()) { runAt(t, d, chunkOf(mobAt), func(*Region) { fn() }) }

	// a hides the mob: a is told it is gone, b keeps it.
	onA(func() {
		a.InvertVisibility(10, true)
		if a.MaySee(mob) || !a.VisibilityInverted(10) || !b.MaySee(mob) {
			t.Error("after a hid the mob: a may see it, or b may not")
		}
	})
	waitFor(t, "a to lose the mob", func() bool { return removed(recA, 10) == 1 })

	// A new entity with the hidden ID stays hidden from a.
	removedMob := make(chan struct{})
	mob.conf.Removed = func(*Entity) { close(removedMob) }
	mob.Remove()
	<-removedMob
	waitFor(t, "b to lose the removed mob", func() bool { return removed(recB, 10) == 1 })
	mob = addMob()
	waitFor(t, "b to see the new mob", func() bool { return spawned(recB, 10) == 2 })
	time.Sleep(3 * TickDuration)
	if spawned(recA, 10) != 1 {
		t.Error("a saw a new entity with the ID it hid")
	}

	// a shows it again.
	onA(func() { a.InvertVisibility(10, false) })
	waitFor(t, "a to see the mob again", func() bool { return spawned(recA, 10) == 2 })

	// Hidden by default: both lose it, then a alone sees it through its exception.
	mob.SetVisibleByDefault(false)
	if mob.VisibleByDefault() {
		t.Error("VisibleByDefault after hiding it by default")
	}
	waitFor(t, "both to lose the mob hidden by default", func() bool { return removed(recA, 10) == 2 && removed(recB, 10) == 2 })
	onA(func() { a.InvertVisibility(10, true) })
	waitFor(t, "a to see the mob through its exception", func() bool { return spawned(recA, 10) == 3 })
	time.Sleep(3 * TickDuration)
	if spawned(recB, 10) != 2 {
		t.Error("b saw an entity hidden by default")
	}

	// Players hide players the same way.
	onA(func() { b.InvertVisibility(1, true) })
	waitFor(t, "b to lose a", func() bool { return removed(recB, 1) == 1 })
	if removed(recA, 2) != 0 {
		t.Error("a lost b though only b hid a")
	}
}

// MaySee runs for every entity each player could see, every tick: it allocates nothing.
func TestMaySeeAllocs(t *testing.T) {
	p, o := &Entity{conf: EntityConfig{UniqueID: 1}}, &Entity{conf: EntityConfig{UniqueID: 2}}
	p.InvertVisibility(3, true)
	if n := testing.AllocsPerRun(100, func() { _ = p.MaySee(o) }); n != 0 {
		t.Errorf("MaySee allocates %v times", n)
	}
}

// An entity's spawn packets are built once per tick of the region showing it: again the next
// tick, again for another region at the same tick count (one it moved on to), and again after
// Respawn.
func TestSpawnPacketsCache(t *testing.T) {
	built := uint64(0)
	o := &Entity{conf: EntityConfig{Spawn: func(*Entity) []packet.Packet {
		built++
		return []packet.Packet{&packet.AddPlayer{EntityRuntimeID: built}}
	}}}
	shown := func(r *Region) uint64 { return r.spawnPackets(o)[0].(*packet.AddPlayer).EntityRuntimeID }
	r1, r2 := &Region{ticks: 3}, &Region{ticks: 3}
	if first, again := shown(r1), shown(r1); first != 1 || again != 1 {
		t.Error("built again within one tick")
	}
	if shown(r2) != 2 {
		t.Error("another region at the same tick count showed the first's packets")
	}
	r2.ticks++
	if first, again := shown(r2), shown(r2); first != 3 || again != 3 {
		t.Error("not built again on the next tick, or built twice in it")
	}
	o.spawn = nil // as Respawn leaves it
	if shown(r2) != 4 {
		t.Error("not built again after a respawn")
	}
	if (&Region{}).spawnPackets(&Entity{}) != nil {
		t.Error("packets for an entity with no Spawn")
	}
}

// TestRespawnThenChange checks that a player who comes to see an entity in the tick it was shown
// again to the others is shown it as it is at the end of that tick: what changed after Respawn was
// told only to those who saw it then.
func TestRespawnThenChange(t *testing.T) {
	const mobID = 10
	d, db := openDim(t, vanillaRegistry(t), t.TempDir())
	defer func() { _ = db.Close() }()
	defer func() { _ = d.Close() }()
	name := "first"
	spawn := func(e *Entity) []packet.Packet {
		return []packet.Packet{&packet.AddPlayer{EntityRuntimeID: e.RuntimeID(), Username: name}}
	}
	at := mgl32.Vec3{8, 0, 8}
	player := func(id uint64) (*Entity, *recorder) {
		rec := &recorder{}
		v := d.AddViewer(rec.send, func() {})
		v.Move(chunkOf(at), 2)
		t.Cleanup(v.Close)
		return d.AddEntity(EntityConfig{UniqueID: int64(id), RuntimeID: id, Pos: at, Viewer: v}), rec //nolint:gosec // test IDs
	}
	a, recA := player(1)
	b, recB := player(2)
	shown := func(rec *recorder) (names []string) {
		rec.mu.Lock()
		defer rec.mu.Unlock()
		for _, p := range rec.pks {
			if pk, ok := p.(*packet.AddPlayer); ok && pk.EntityRuntimeID == mobID {
				names = append(names, pk.Username)
			}
		}
		return names
	}
	runAt(t, d, chunkOf(at), func(*Region) { b.InvertVisibility(mobID, true) })
	mob := d.AddEntity(EntityConfig{UniqueID: mobID, RuntimeID: mobID, Pos: at, Spawn: spawn})
	waitFor(t, "a to see the mob", func() bool { return len(shown(recA)) == 1 })
	runAt(t, d, chunkOf(at), func(*Region) {
		if !a.Sees(mob) || b.Sees(mob) {
			t.Error("want the mob seen by a alone")
		}
		name = "respawned"
		mob.Respawn()
		name = "changed"
		b.InvertVisibility(mobID, false)
	})
	waitFor(t, "b to see the mob", func() bool { return len(shown(recB)) == 1 })
	if got := shown(recB)[0]; got != "changed" {
		t.Errorf("b was shown the mob as it was %q", got)
	}
	if got := shown(recA); len(got) != 2 || got[1] != "respawned" {
		t.Errorf("a was shown %q", got)
	}
}
