package world_test

import (
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
)

// A player's exceptions hide an entity from that player alone and shows it again, for any entity
// with the ID; an entity hidden by default is seen only by the players whose exceptions show it.
func TestVisibility(t *testing.T) {
	reg := regtest.Vanilla(t)
	d := regiontest.OpenFlat(t, reg, nil)
	spawn := func(e *world.Entity) []packet.Packet {
		return []packet.Packet{&packet.AddPlayer{EntityRuntimeID: e.RuntimeID()}}
	}
	player := func(id uint64, x float32) (*world.Entity, *regiontest.PacketLog, *world.Viewer) {
		rec := &regiontest.PacketLog{}
		v := d.AddViewer(rec.Add, func() {})
		pos := mgl32.Vec3{x, 0, 8}
		v.Move(regiontest.ChunkOf(pos), 2)
		e := d.AddEntity(world.EntityConfig{UniqueID: int64(id), RuntimeID: id, Pos: pos, Viewer: v, Spawn: spawn}) //nolint:gosec // test IDs
		return e, rec, v
	}
	a, recA, va := player(1, 8)
	b, recB, vb := player(2, 24)
	defer va.Close()
	defer vb.Close()
	count := func(rec *regiontest.PacketLog, fn func(packet.Packet) bool) int {
		n := 0
		for _, pk := range rec.Packets() {
			if fn(pk) {
				n++
			}
		}
		return n
	}
	spawned := func(rec *regiontest.PacketLog, id uint64) int {
		return count(rec, func(p packet.Packet) bool { pk, ok := p.(*packet.AddPlayer); return ok && pk.EntityRuntimeID == id })
	}
	removed := func(rec *regiontest.PacketLog, id int64) int {
		return count(rec, func(p packet.Packet) bool { pk, ok := p.(*packet.RemoveActor); return ok && pk.EntityUniqueID == id })
	}
	mobAt := mgl32.Vec3{16, 0, 8}
	// The mob asks to stay seen, as a ridden or leashed one does: hiding it still removes it.
	removedMob := make(chan struct{}, 1)
	addMob := func() *world.Entity {
		return d.AddEntity(world.EntityConfig{UniqueID: 10, RuntimeID: 10, Pos: mobAt, Spawn: spawn, StaySeen: func(*world.Entity) bool { return true },
			Removed: func(*world.Entity) { removedMob <- struct{}{} }})
	}
	mob := addMob()
	regiontest.Poll(t, "both players to see the mob and each other", func() bool {
		return spawned(recA, 10) == 1 && spawned(recB, 10) == 1 && spawned(recA, 2) == 1 && spawned(recB, 1) == 1
	})
	onA := func(fn func()) { regiontest.Run(d, regiontest.ChunkOf(mobAt), func(*world.Region) { fn() }) }

	// a hides the mob: a is told it is gone, b keeps it.
	onA(func() {
		a.InvertVisibility(10, true)
		if a.MaySee(mob) || !a.VisibilityInverted(10) || !b.MaySee(mob) {
			t.Error("after a hid the mob: a may see it, or b may not")
		}
	})
	regiontest.Poll(t, "a to lose the mob", func() bool { return removed(recA, 10) == 1 })

	// A new entity with the hidden ID stays hidden from a.
	mob.Remove()
	<-removedMob
	regiontest.Poll(t, "b to lose the removed mob", func() bool { return removed(recB, 10) == 1 })
	mob = addMob()
	regiontest.Poll(t, "b to see the new mob", func() bool { return spawned(recB, 10) == 2 })
	time.Sleep(3 * world.TickDuration)
	if spawned(recA, 10) != 1 {
		t.Error("a saw a new entity with the ID it hid")
	}

	// a shows it again.
	onA(func() { a.InvertVisibility(10, false) })
	regiontest.Poll(t, "a to see the mob again", func() bool { return spawned(recA, 10) == 2 })

	// Hidden by default: both lose it, then a alone sees it through its exception.
	mob.SetVisibleByDefault(false)
	if mob.VisibleByDefault() {
		t.Error("VisibleByDefault after hiding it by default")
	}
	regiontest.Poll(t, "both to lose the mob hidden by default", func() bool { return removed(recA, 10) == 2 && removed(recB, 10) == 2 })
	onA(func() { a.InvertVisibility(10, true) })
	regiontest.Poll(t, "a to see the mob through its exception", func() bool { return spawned(recA, 10) == 3 })
	time.Sleep(3 * world.TickDuration)
	if spawned(recB, 10) != 2 {
		t.Error("b saw an entity hidden by default")
	}

	// Players hide players the same way.
	onA(func() { b.InvertVisibility(1, true) })
	regiontest.Poll(t, "b to lose a", func() bool { return removed(recB, 1) == 1 })
	if removed(recA, 2) != 0 {
		t.Error("a lost b though only b hid a")
	}
}

// TestRespawnThenChange checks that a player who comes to see an entity in the tick it was shown
// again to the others is shown it as it is at the end of that tick: what changed after Respawn was
// told only to those who saw it then.
func TestRespawnThenChange(t *testing.T) {
	const mobID = 10
	d := regiontest.OpenFlat(t, regtest.Vanilla(t), nil)
	name := "first"
	spawn := func(e *world.Entity) []packet.Packet {
		return []packet.Packet{&packet.AddPlayer{EntityRuntimeID: e.RuntimeID(), Username: name}}
	}
	at := mgl32.Vec3{8, 0, 8}
	player := func(id uint64) (*world.Entity, *regiontest.PacketLog) {
		rec := &regiontest.PacketLog{}
		v := d.AddViewer(rec.Add, func() {})
		v.Move(regiontest.ChunkOf(at), 2)
		t.Cleanup(v.Close)
		return d.AddEntity(world.EntityConfig{UniqueID: int64(id), RuntimeID: id, Pos: at, Viewer: v}), rec //nolint:gosec // test IDs
	}
	a, recA := player(1)
	b, recB := player(2)
	shown := func(rec *regiontest.PacketLog) (names []string) {
		for _, p := range rec.Packets() {
			if pk, ok := p.(*packet.AddPlayer); ok && pk.EntityRuntimeID == mobID {
				names = append(names, pk.Username)
			}
		}
		return names
	}
	regiontest.Run(d, regiontest.ChunkOf(at), func(*world.Region) { b.InvertVisibility(mobID, true) })
	mob := d.AddEntity(world.EntityConfig{UniqueID: mobID, RuntimeID: mobID, Pos: at, Spawn: spawn})
	regiontest.Poll(t, "a to see the mob", func() bool { return len(shown(recA)) == 1 })
	regiontest.Run(d, regiontest.ChunkOf(at), func(*world.Region) {
		if !a.Sees(mob) || b.Sees(mob) {
			t.Error("want the mob seen by a alone")
		}
		name = "respawned"
		mob.Respawn()
		name = "changed"
		b.InvertVisibility(mobID, false)
	})
	regiontest.Poll(t, "b to see the mob", func() bool { return len(shown(recB)) == 1 })
	if got := shown(recB)[0]; got != "changed" {
		t.Errorf("b was shown the mob as it was %q", got)
	}
	if got := shown(recA); len(got) != 2 || got[1] != "respawned" {
		t.Errorf("a was shown %q", got)
	}
}
