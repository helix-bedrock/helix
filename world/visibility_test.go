package world

import (
	"testing"

	"github.com/helix-bedrock/protocol/packet"
)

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
