package player

import (
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/internal/testwait"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// bubbleEvents counts the bubble LevelEvents in l with BDS's data 8, and all of them.
func (l *packetLog) bubbleEvents() (withData8, all int) {
	for _, pk := range l.Packets() {
		if e, ok := pk.(*packet.LevelEvent); ok && e.EventType == packet.LevelEventParticlesBubble {
			all++
			if e.EventData == 8 {
				withData8++
			}
		}
	}
	return withData8, all
}

// TestDrowningMobBubbles keeps a cow under a water pool with a stone lid: its breathable
// component (no breathes_water) drops the breathing flag, runs the air down a tick at a time
// and sends BDS's bubble level event (2015, data 8) to those nearby. With the water gone the
// air fills up again and the flag comes back.
func TestDrowningMobBubbles(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, "minecraft:stone", nil)
	p.s.setUpMobs()
	water, ok := p.s.reg.Blocks.Block("minecraft:water")
	if !ok {
		t.Fatal("no water")
	}
	stone, _ := p.s.reg.Blocks.Block("minecraft:stone")
	log := &packetLog{}
	watcher := d.AddViewer(log.add, func() {})
	t.Cleanup(watcher.Close)
	watcher.Move(mcdb.ChunkPos{}, 2)
	select {
	case <-watcher.Ready():
	case <-time.After(testwait.Limit):
		t.Fatal("watcher never got its chunks")
	}
	var o *Mob
	onRegion(d, func(r *world.Region) {
		for x := 2; x <= 8; x++ {
			for z := 2; z <= 8; z++ {
				for dy := 1; dy <= 4; dy++ {
					r.SetBlock(cube.Pos{x, y + dy, z}, 0, water)
				}
				r.SetBlock(cube.Pos{x, y + 5, z}, 0, stone)
			}
		}
		o, ok = p.s.SpawnMobEvent(d, "minecraft:cow", mgl32.Vec3{5.5, float32(y + 1), 5.5}, 0, "minecraft:entity_spawned")
	})
	if !ok {
		t.Fatal("no cow")
	}
	// air reads the cow's air supply and breathing flag on its region.
	air := func() (int16, bool) {
		var a int16
		var breathing bool
		onRegion(d, func(*world.Region) { a, _ = o.m.Air(); breathing = o.m.Flag(mob.FlagBreathing) })
		return a, breathing
	}
	n := 0
	waitRegion(t, d, func(*world.Region) bool { n++; return n > 10 })
	a1, breathing := air()
	if breathing {
		t.Fatal("breathing flag on under water")
	}
	if a1 >= 300 {
		t.Fatalf("air %d did not fall under water", a1)
	}
	n = 0
	waitRegion(t, d, func(*world.Region) bool { n++; return n > 5 })
	if a2, _ := air(); a2 >= a1 {
		t.Fatalf("air %d then %d: not falling", a1, a2)
	}
	if ok8, all := log.bubbleEvents(); ok8 == 0 || ok8 != all {
		t.Fatalf("bubble events: %d with data 8 of %d", ok8, all)
	}
	// Drain the pool: the cow breathes again, refills at once (no inhale_time) and shows it.
	onRegion(d, func(r *world.Region) {
		for x := 2; x <= 8; x++ {
			for z := 2; z <= 8; z++ {
				for dy := 1; dy <= 4; dy++ {
					r.SetBlock(cube.Pos{x, y + dy, z}, 0, p.s.reg.Blocks.Air())
				}
			}
		}
	})
	waitRegion(t, d, func(*world.Region) bool {
		a, _ := o.m.Air()
		return a == 300 && o.m.Flag(mob.FlagBreathing)
	})
}
