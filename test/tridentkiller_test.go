package test

import (
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// TestTridentKiller loads a player-built trident killer, exported from BDS 1.26.70 (a
// compressed .mcstructure): an observer clock drives four pistons around a 2x2 chamber with
// a trident lying on its floor. As on BDS, the arms push the trident about the floor, and
// each piston that starts to retract knocks it loose for a tick, so it hits a creeper in
// the chamber for 8 at a time. On BDS the creeper died after three hits within about 90
// ticks; the clock's phase decides the exact ticks.
func TestTridentKiller(t *testing.T) {
	raw, err := os.ReadFile("testdata/trident_killer.mcstructure")
	if err != nil {
		t.Fatal(err)
	}
	tpl, err := mcdb.DecodeStructureTemplate(raw)
	if err != nil {
		t.Fatal(err)
	}
	s, _ := runServer(t, testConfig(t))
	d := s.Host().Overworld()
	ticket := d.KeepLoaded(world.Radius(48, 8, 48), true)
	defer ticket.Release()
	// Away from chunk edges, so every scheduled tick of the clock has its neighbours loaded.
	const oy, ox = 100, 24
	run := func(fn func(r *world.Region)) {
		regiontest.Run(d, mcdb.ChunkPos{}, fn)
	}
	waitFor(t, "chunks", func() bool {
		ok := false
		run(func(r *world.Region) { ok = squareLoaded(r, 3) })
		return ok
	})
	var tick int64
	var tr *world.Entity
	run(func(r *world.Region) {
		s.Host().LoadStructureAt(r, tpl, cube.Pos{ox, oy, ox}, player.StructureLoad{IncludeEntities: true, IncludeBlocks: true, Integrity: 100})
		tick = r.CurrentTick()
	})
	var cr *player.Mob
	start := mgl32.Vec3{ox + 2.125, oy + 1, ox + 1.875}
	moved, hits := false, 0
	// still is how many looks found the clock's chunk not ticking: a clock that stands still
	// for that is another fault than one that stopped.
	still := 0
	// The first hit can land before the first look at the creeper.
	last := float32(20)
	waitFor(t, "the creeper to die", func() bool {
		var now int64
		dead := false
		run(func(r *world.Region) {
			now = r.CurrentTick()
			if ticked, _ := r.ChunkTicked(world.ChunkPos(ox, ox)); !ticked {
				still++
			}
			if cr == nil && now >= tick+20 {
				cr, _ = s.Host().SpawnMob(d, "minecraft:creeper", mgl32.Vec3{ox + 2, oy + 1, ox + 2}, 0)
				// BDS builds a mob's components as it is made: its health is its own at once.
				if h := cr.Health(); h != 20 {
					t.Errorf("new creeper's health %v, want 20", h)
				}
			}
			if tr == nil {
				for _, e := range r.AppendEntities(nil) {
					if _, ok := e.Owner().(*player.Projectile); ok {
						tr = e
					}
				}
			}
			if tr != nil && tr.Position().Sub(start).Len() > 0.1 {
				moved = true
			}
			if cr != nil && now > tick+22 {
				if h := cr.Health(); h < last {
					hits++
				}
				last = cr.Health()
				dead = cr.Health() <= 0
			}
		})
		if now > tick+400 {
			t.Fatalf("creeper alive after 400 ticks: health %v, %d hits, trident moved %v, chunk not ticking in %d looks", last, hits, moved, still)
		}
		return dead
	})
	if !moved {
		t.Fatal("the pistons never moved the trident")
	}
	if hits != 3 {
		t.Fatalf("creeper died after %d hits, want three of 8", hits)
	}
}
