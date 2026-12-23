package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/block/farm"
	"github.com/helix-bedrock/helix/game/daytime"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// TestEyeblossomInPotAndBee turns an eyeblossom in a flower pot by the time of day and has bees touch an
// open one: one is poisoned for 25 ticks, but not in a peaceful world, as measured on BDS 1.26.70.
func TestEyeblossomInPotAndBee(t *testing.T) {
	t.Parallel()
	p, d := machineWorld(t)
	p.s.setUpMobs()
	freeze(d)
	p.s.farm = farm.NewTicker(p.s.reg, nil, nil)
	open, _ := p.s.reg.Blocks.Block(blockname.OpenEyeblossom)
	closed, _ := p.s.reg.Blocks.Block(blockname.ClosedEyeblossom)
	pot := cube.Pos{4, 70, 4}
	onRegion(d, func(r *world.Region) {
		setNamed(t, p, r, pot, blockname.FlowerPot, nil)
		fp := p.s.loadFlowerPot(nil)
		r.SetBlockEntity(pot, fp)
		fp.SetPlant(r, pot, closed, true)
		for _, c := range []struct {
			time int32
			want uint32
		}{{18000, open}, {6000, closed}} {
			p.s.farm.SetClock(daytime.NewClock(func() int64 { return 0 }, c.time, false))
			p.s.tickPot(r, pot)
			if now, _ := fp.Plant(); now != c.want {
				t.Errorf("at %d the pot holds %s", c.time, p.s.reg.Blocks.Name(now))
			}
		}
	})
	for _, c := range []struct {
		mob        string
		difficulty int32
		poisoned   bool
	}{{entityname.Bee, DifficultyPeaceful, false}, {entityname.Cow, DifficultyHard, false}, {entityname.Bee, DifficultyHard, true}} {
		p.s.difficulty.Store(c.difficulty)
		o, ok := p.s.SpawnMobEvent(d, c.mob, mgl32.Vec3{8.5, 70, 8.5}, 0, "")
		if !ok {
			t.Fatal("no", c.mob)
		}
		onRegion(d, func(r *world.Region) {
			r.SetBlock(cube.Pos{8, 70, 8}, 0, open)
			lo, hi := mgl32.Vec3{8.3, 70, 8.3}, mgl32.Vec3{8.7, 70.5, 8.7}
			p.s.tickHazardsFrom(r, o, lo, hi, mgl32.Vec3{}, p.s.touching(r, lo, hi))
			e, has := o.m.Effects().Get(EffectPoison)
			if has != c.poisoned || has && e.Duration != eyeblossomPoison {
				t.Errorf("%s at difficulty %d: poisoned %v", c.mob, c.difficulty, has)
			}
		})
	}
}
