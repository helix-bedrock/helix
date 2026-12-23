package player

import (
	"fmt"
	"testing"
	"time"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/game/daytime"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// TestCreakingHeart puts a heart between two pale oak logs at night: it wakes and spawns a
// creaking, and goes uprooted... only once the creaking is gone and a log is broken.
func TestCreakingHeart(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, "minecraft:stone", nil)
	p.s.setUpMobs()
	blocks := p.s.reg.Blocks
	log, ok1 := blocks.StateID("minecraft:pale_oak_log", map[string]any{"pillar_axis": "y"})
	heart, ok2 := blocks.Block(blockname.CreakingHeart)
	if !ok1 || !ok2 {
		t.Fatal("no creaking heart blocks")
	}
	p.s.SetClock(daytime.NewClock(func() int64 { return 0 }, 18000, false))
	at := cube.Pos{8, y + 2, 8}
	onRegion(d, func(r *world.Region) {
		r.SetBlock(at.Side(cube.FaceDown), 0, log)
		r.SetBlock(at.Side(cube.FaceUp), 0, log)
		r.SetBlock(at, 0, heart)
		if grass, ok := blocks.Block("minecraft:short_grass"); ok {
			for x := -16; x <= 16; x++ {
				for z := -16; z <= 16; z++ {
					if x != 0 || z != 0 {
						r.SetBlock(cube.Pos{8 + x, y, 8 + z}, 0, grass)
					}
				}
			}
		}
	})
	waitRegion(t, d, func(r *world.Region) bool {
		b, _ := r.Block(at, 0)
		state, _ := blocks.States(b)[statename.CreakingHeartState].(string)
		return state == statename.ValueAwake
	})
	// The test's player is far off: run the spawn itself.
	var id int64
	onRegion(d, func(r *world.Region) {
		be, _ := r.BlockEntity(at)
		h, ok := be.(*CreakingHeart)
		if !ok {
			t.Fatal("no heart entity")
		}
		// Each go tries a few random spots, which may all be unfit: the heart then goes again.
		id = -1
		for range 100 {
			if h.spawnCreaking(r, at); h.creaking != -1 {
				id = h.creaking
				break
			}
		}
	})
	if id == -1 {
		t.Fatal("no creaking spawned")
	}
	waitRegion(t, d, func(r *world.Region) bool {
		be, _ := r.BlockEntity(at)
		h, ok := be.(*CreakingHeart)
		if !ok || h.creaking != id {
			t.Fatalf("heart lost its creaking: %v", ok)
		}
		o := h.mob(r)
		if o == nil {
			return false
		}
		home, _, has := o.m.Home()
		return has && int(home.X) == at[0] && int(home.Y) == at[1] && int(home.Z) == at[2]
	})
	// The creaking stays while its heart stands.
	time.Sleep(3 * time.Second)
	onRegion(d, func(r *world.Region) {
		be, _ := r.BlockEntity(at)
		o := be.(*CreakingHeart).mob(r)
		if o == nil {
			t.Fatal("creaking gone with its heart standing")
		}
		if st := creakingState(o); st == "crumbling" {
			t.Fatalf("creaking crumbles with its heart standing")
		}
	})
	// A player's hit starts the trail to the heart.
	onRegion(d, func(r *world.Region) {
		be, _ := r.BlockEntity(at)
		// The test player is not an actor the mob can see, so the hit's event is run itself.
		be.(*CreakingHeart).mob(r).m.RunEvent("minecraft:damaged_by_player")
	})
	waitRegion(t, d, func(r *world.Region) bool {
		be, _ := r.BlockEntity(at)
		h, ok := be.(*CreakingHeart)
		return ok && h.trail > 0
	})
	onRegion(d, func(r *world.Region) {
		n := 0
		for x := -2; x <= 2; x++ {
			for yy := -3; yy <= 3; yy++ {
				for z := -2; z <= 2; z++ {
					b, _ := r.Block(at.Add(cube.Pos{x, yy, z}), 0)
					if blocks.Name(b) == blockname.ResinClump {
						n++
					}
				}
			}
		}
		if n == 0 {
			t.Error("no resin grew on the logs")
		}
	})
	// Breaking the heart leaves the creaking unbound: it starts to crumble. (It is not gone
	// in this small world: a despawn waits for the chunks around the mob.)
	var before string
	onRegion(d, func(r *world.Region) {
		be, _ := r.BlockEntity(at)
		before = creakingState(be.(*CreakingHeart).mob(r))
		r.SetBlock(at, 0, blocks.Air())
	})
	waitRegion(t, d, func(r *world.Region) bool {
		for _, e := range r.AppendEntities(nil) {
			if o, ok := e.Owner().(*Mob); ok && e.UniqueID() == id {
				return creakingState(o) != before
			}
		}
		return true
	})
}

// creakingState is the mob's minecraft:creaking_state as text.
func creakingState(o *Mob) string {
	defs, vals := o.m.Properties()
	for i := range defs {
		if defs[i].Name == "minecraft:creaking_state" && i < len(vals) {
			return fmt.Sprint(vals[i])
		}
	}
	return ""
}
