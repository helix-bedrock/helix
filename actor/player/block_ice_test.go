package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// TestBrittleIceCracks stands on brittle ice: each crack waits for the queued tick, the
// fourth breaks it into air and cracks the brittle ice beside it one stage; an immune
// entity and one riding leave it alone.
func TestBrittleIceCracks(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, "minecraft:stone", nil)
	blocks := p.s.reg.Blocks
	ice, ok := blocks.Block(blockname.BrittleIce)
	if !ok {
		t.Fatal("no brittle ice block")
	}
	p.s.ruleSet.Load().MobGriefing = true
	at, side := cube.Pos{8, y, 8}, cube.Pos{9, y, 8}
	feet := mgl32.Vec3{8.5, float32(y + 1), 8.5}
	var fail string
	onRegion(d, func(r *world.Region) {
		r.SetBlock(at, 0, ice)
		r.SetBlock(side, 0, ice)
		age := func(pos cube.Pos) int32 {
			b, _ := r.Block(pos, 0)
			a, ok := p.s.brittleAge(b)
			if !ok {
				return -1
			}
			return a
		}
		p.s.standOnBrittleIce(r, feet, false, true)
		p.s.standOnBrittleIce(r, feet, true, false)
		if a := age(at); a != 0 {
			fail = "an immune or riding entity cracked the ice"
			return
		}
		for want := int32(1); want <= brittleMaxAge; want++ {
			p.s.standOnBrittleIce(r, feet, false, false)
			if a := age(at); a != want {
				fail = "the ice did not crack to the next stage"
				return
			}
			p.s.standOnBrittleIce(r, feet, false, false)
			if a := age(at); a != want {
				fail = "the ice cracked again with a tick queued"
				return
			}
			b, _ := r.Block(at, 0)
			r.CancelTick(at, blocks.Default(b))
		}
		p.s.standOnBrittleIce(r, feet, false, false)
		if b, _ := r.Block(at, 0); b != blocks.Air() {
			fail = "the ice did not break at the last stage"
			return
		}
		if a := age(side); a != 1 {
			fail = "the ice beside did not crack"
		}
	})
	if fail != "" {
		t.Fatal(fail)
	}
}
