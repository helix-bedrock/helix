package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/block/blockuse"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// bedWorld is a world with a player beside a bed, whose head it returns, on a stone floor.
func bedWorld(t *testing.T) (*Player, *world.Dimension, cube.Pos) {
	t.Helper()
	p, d := apiWorldOf(t, func(*Setup) {}, true)
	p.s.setUpMobs()
	p.flush = func() {}
	freeze(d)
	p.s.overworld, p.gameMode = d, GameModeSurvival
	foot := cube.Pos{3, 20, 8}
	head := foot.Side(cube.FaceSouth)
	runIn(t, d, func(r *world.Region) {
		blocks := p.s.reg.Blocks
		stone, _ := blocks.Block(blockname.Stone)
		for x := range 16 {
			for z := range 16 {
				r.SetBlock(cube.Pos{x, foot[1] - 1, z}, 0, stone)
			}
		}
		bed, _ := blocks.Block(blockname.Bed)
		bed = blockuse.BedWithFacing(blocks, bed, 0)
		r.SetBlock(foot, 0, bed)
		r.SetBlock(head, 0, blockuse.BedSet(blocks, bed, blockuse.BedHead, true))
	})
	return p, d, head
}

// A monster within 8 blocks across and 5 up or down of a bed keeps players out of it, not a cow,
// not in creative and not in a peaceful world.
func TestMonstersKeepPlayersUp(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		typ        string
		off        mgl32.Vec3
		mode       int32
		difficulty int32
		want       int
	}{
		"near":     {entityname.Zombie, mgl32.Vec3{5, 0, 0}, GameModeSurvival, difficultyHard, sleepNotSafe},
		"above":    {entityname.Zombie, mgl32.Vec3{0, 4, 5}, GameModeSurvival, difficultyHard, sleepNotSafe},
		"far":      {entityname.Zombie, mgl32.Vec3{9, 0, 0}, GameModeSurvival, difficultyHard, sleepOK},
		"below":    {entityname.Zombie, mgl32.Vec3{0, -8, 0}, GameModeSurvival, difficultyHard, sleepOK},
		"cow":      {entityname.Cow, mgl32.Vec3{5, 0, 0}, GameModeSurvival, difficultyHard, sleepOK},
		"creative": {entityname.Zombie, mgl32.Vec3{5, 0, 0}, GameModeCreative, difficultyHard, sleepOK},
		"peaceful": {entityname.Zombie, mgl32.Vec3{5, 0, 0}, GameModeSurvival, difficultyPeaceful, sleepOK},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p, d, head := bedWorld(t)
			p.gameMode = c.mode
			p.s.difficulty.Store(c.difficulty)
			at := blockVec(head).Add(c.off)
			var m *Mob
			onRegion(d, func(*world.Region) { m, _ = p.s.SpawnMobEvent(d, c.typ, at, 0, "") })
			if m == nil {
				t.Fatal("no mob")
			}
			waitRegion(t, d, func(*world.Region) bool { return m.entity.Region() != nil })
			onRegion(d, func(r *world.Region) {
				m.entity.Apply(world.Movement{Pos: at})
				p.entity.Apply(world.Movement{Pos: positionAt(blockVec(head).Add(mgl32.Vec3{1.5, 0, 0.5}))})
				if got := p.startSleep(r, head, false); got != c.want || p.sleep.asleep != (c.want == sleepOK) {
					t.Errorf("answer %d, want %d (asleep %v)", got, c.want, p.sleep.asleep)
				}
			})
		})
	}
}

// Who sits in a cart gets off it to sleep.
func TestRiderSleeps(t *testing.T) {
	t.Parallel()
	p, d, head := bedWorld(t)
	cart := p.s.SpawnMinecart(d, entityname.Minecart, blockVec(head).Add(mgl32.Vec3{2, 0, 0}))
	waitRegion(t, d, func(*world.Region) bool { return cart.entity.Region() != nil })
	onRegion(d, func(r *world.Region) {
		p.entity.Apply(world.Movement{Pos: positionAt(blockVec(head).Add(mgl32.Vec3{1.5, 0, 0.5}))})
		if mount(cart, p); p.vehicle == nil {
			t.Error("not riding")
			return
		}
		if got := p.startSleep(r, head, false); got != sleepOK || !p.sleep.asleep || p.vehicle != nil {
			t.Errorf("answer %d, asleep %v, still riding %v", got, p.sleep.asleep, p.vehicle != nil)
		}
	})
}
