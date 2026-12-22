package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
)

// TestMobFlagsChangedReuse checks FlagsChanged sends only the keys that changed and, when
// nothing changed, makes no maps: the whole data goes into the mob's reused map.
func TestMobFlagsChangedReuse(t *testing.T) {
	p, d, y := cartWorld(t, "minecraft:stone", nil)
	p.s.setUpMobs()
	var o *Mob
	onRegion(d, func(*world.Region) {
		o, _ = p.s.SpawnMobEvent(d, "minecraft:cow", mgl32.Vec3{5.5, float32(y + 1), 5.5}, 0, "")
	})
	if o == nil {
		t.Fatal("no cow")
	}
	waitTicks(t, d, 3)
	var allocs float64
	var sent, resent int
	onRegion(d, func(*world.Region) {
		o.FlagsChanged(o.m)
		sent = len(o.sentData)
		delete(o.sentData, protocol.EntityDataKeyScale)
		o.FlagsChanged(o.m)
		resent = len(o.sentData)
		allocs = testing.AllocsPerRun(100, func() { o.FlagsChanged(o.m) })
	})
	if sent == 0 || resent != sent {
		t.Fatalf("sent data %d keys, after one resend %d", sent, resent)
	}
	t.Logf("allocs per unchanged FlagsChanged: %v", allocs)
	if allocs > mobDataAllocs {
		t.Fatalf("allocs per unchanged FlagsChanged %v, want at most %v", allocs, mobDataAllocs)
	}
}

// mobDataAllocs is what boxing the data values into the map costs; no map is made.
const mobDataAllocs = 7

// BenchmarkMobSave is one mob's save with its chunk.
func BenchmarkMobSave(b *testing.B) {
	t := &testing.T{}
	p, d, y := cartWorld(t, "minecraft:stone", nil)
	p.s.setUpMobs()
	var o *Mob
	onRegion(d, func(*world.Region) {
		o, _ = p.s.SpawnMobEvent(d, "minecraft:cow", mgl32.Vec3{5.5, float32(y + 1), 5.5}, 0, "")
	})
	if o == nil {
		b.Fatal("no cow")
	}
	onRegion(d, func(*world.Region) {
		b.ReportAllocs()
		for b.Loop() {
			o.saveEntity(o.entity)
		}
	})
}

// TestFuseDataShared checks a TNT fuse update needs no new map and carries the fuse.
func TestFuseDataShared(t *testing.T) {
	for _, fuse := range []int32{0, 1, 79, 80, 255, 256, -1} {
		if v, _ := fuseData(fuse)[protocol.EntityDataKeyFuseTime].(int32); v != fuse || len(fuseData(fuse)) != 1 {
			t.Errorf("fuse %d: data %v", fuse, fuseData(fuse))
		}
	}
	if n := testing.AllocsPerRun(100, func() { _ = fuseData(79) }); n != 0 {
		t.Errorf("fuse data allocs %v, want 0", n)
	}
}
