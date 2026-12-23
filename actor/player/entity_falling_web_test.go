package player

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// TestFallingBlockInCobweb drops sand into a cobweb: the web holds it up for a long time
// instead of letting it straight through.
func TestFallingBlockInCobweb(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, blockname.Stone, nil)
	blocks := p.s.reg.Blocks
	web, ok1 := blocks.Block(blockname.Web)
	sand, ok2 := blocks.Block(blockname.Sand)
	if !ok1 || !ok2 {
		t.Fatal("no blocks")
	}
	at := cube.Pos{8, y + 4, 8}
	onRegion(d, func(r *world.Region) { r.SetBlock(at, 0, web) })
	f := p.s.SpawnFallingBlock(d, mgl32.Vec3{8.5, float32(y) + 6.5, 8.5}, sand)
	if f == nil {
		t.Fatal("no falling block")
	}
	n := 0
	var height float32
	var gone bool
	waitRegion(t, d, func(*world.Region) bool {
		n++
		gone = f.gone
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
		p, d, y := cartWorld(t, blockname.Stone, nil)
		freeze(d)
		id, ok := p.s.reg.Blocks.Block(c.block)
		if !ok {
			t.Fatalf("no block %s", c.block)
		}
		at := mgl32.Vec3{8.5, float32(y) + 6.9, 8.5}
		item := p.s.SpawnItem(d, ItemStack{Name: itemname.Stick, Count: 1}, at, mgl32.Vec3{})
		tnt := p.s.SpawnTNT(d, at, 80, nil)
		if item == nil || tnt == nil {
			t.Fatal("nothing spawned")
		}
		onRegion(d, func(r *world.Region) {
			for h := 3; h <= 6; h++ {
				r.SetBlock(cube.Pos{8, y + h, 8}, 0, id)
			}
			p.s.spawnOrbOrMerge(r, at, 1)
		})
		onRegion(d, func(r *world.Region) {
			var orb *XPOrb
			for _, e := range r.AppendEntitiesIn(nil, 8, 8, 9, 9) {
				if o, ok := e.Owner().(*XPOrb); ok {
					orb = o
				}
			}
			if orb == nil {
				t.Error("no orb")
				return
			}
			item.vel, tnt.vel, orb.body.vel = mgl32.Vec3{}, mgl32.Vec3{}, mgl32.Vec3{}
			for name, fall := range map[string]struct {
				e    *world.Entity
				tick func()
			}{
				"item": {item.entity, func() { item.tick(item.entity) }},
				"tnt":  {tnt.entity, func() { tnt.think(tnt.entity); tnt.move(r, tnt.entity) }},
				"orb":  {orb.entity, func() { orb.tick(orb.entity) }},
			} {
				var last, before float64
				for range 5 {
					before = float64(fall.e.Position()[1])
					fall.tick()
					last = before - float64(fall.e.Position()[1])
				}
				if c.sinks > 0 && math.Abs(last-c.sinks) > 1e-3 || c.sinks == 0 && last < 0.15 {
					t.Errorf("%s in %s falls %.4f in its fifth tick, want %v", name, c.block, last, c.sinks)
				}
			}
		})
	}
}
