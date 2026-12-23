package player_test

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// TestFallingBlockInCobweb drops sand into a cobweb: the web holds it up for a long time
// instead of letting it straight through.
func TestFallingBlockInCobweb(t *testing.T) {
	t.Parallel()
	w, y := playertest.OpenLine(t, blockname.Stone, nil)
	web, ok1 := w.Blocks.Block(blockname.Web)
	sand, ok2 := w.Blocks.Block(blockname.Sand)
	if !ok1 || !ok2 {
		t.Fatal("no blocks")
	}
	at := cube.Pos{8, y + 4, 8}
	w.Run(func(r *world.Region) { r.SetBlock(at, 0, web) })
	f := w.Host.SpawnFallingBlock(w.Dim, mgl32.Vec3{8.5, float32(y) + 6.5, 8.5}, sand)
	if f == nil {
		t.Fatal("no falling block")
	}
	n := 0
	var height float32
	var gone bool
	w.Wait(t, func(*world.Region) bool {
		n++
		gone = playertest.Loose(f).Gone()
		if e := f.Entity(); e != nil && !gone {
			height = e.Position()[1]
		}
		return n > 100
	})
	if gone || height < float32(at[1]) {
		t.Fatalf("after 100 ticks the sand is at %v (gone %v), the web is at %d", height, gone, at[1])
	}
}

// TestLooseThingsInWebAndSnow drops an item, primed TNT and an experience orb through a cobweb,
// powder snow and a berry bush. Measured on BDS 1.26.70: each tick they start inside one keeps
// that share of its fall (0.04 blocks of gravity) and then stands still, so they sink 0.002 blocks a tick
// in a cobweb and 0.06 in powder snow; a berry bush does nothing to them.
func TestLooseThingsInWebAndSnow(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		block string
		// sinks is how far it sinks a tick, 0 where it falls faster and faster.
		sinks float64
	}{{blockname.Web, 0.002}, {blockname.PowderSnow, 0.06}, {blockname.SweetBerryBush, 0}} {
		w, y := playertest.OpenLine(t, blockname.Stone, nil)
		w.Freeze()
		id, ok := w.Blocks.Block(c.block)
		if !ok {
			t.Fatalf("no block %s", c.block)
		}
		at := mgl32.Vec3{8.5, float32(y) + 6.9, 8.5}
		item := w.Host.SpawnItem(w.Dim, player.ItemStack{Name: itemname.Stick, Count: 1}, at, mgl32.Vec3{})
		tnt := w.Host.SpawnTNT(w.Dim, at, 80, nil)
		if item == nil || tnt == nil {
			t.Fatal("nothing spawned")
		}
		w.Run(func(r *world.Region) {
			for h := 3; h <= 6; h++ {
				r.SetBlock(cube.Pos{8, y + h, 8}, 0, id)
			}
			w.Host.SpawnExperience(r, at, 1)
		})
		w.Run(func(r *world.Region) {
			var orb *player.XPOrb
			for _, e := range r.AppendEntitiesIn(nil, 8, 8, 9, 9) {
				if o, ok := e.Owner().(*player.XPOrb); ok {
					orb = o
				}
			}
			if orb == nil {
				t.Error("no orb")
				return
			}
			for name, thing := range map[string]interface{ Entity() *world.Entity }{"item": item, "tnt": tnt, "orb": orb} {
				in := playertest.Loose(thing)
				*in.Velocity = mgl32.Vec3{}
				var last, before float64
				for range 5 {
					before = float64(thing.Entity().Position()[1])
					in.Step(r)
					last = before - float64(thing.Entity().Position()[1])
				}
				if c.sinks > 0 && math.Abs(last-c.sinks) > 1e-3 || c.sinks == 0 && last < 0.15 {
					t.Errorf("%s in %s falls %.4f in its fifth tick, want %v", name, c.block, last, c.sinks)
				}
			}
		})
	}
}
