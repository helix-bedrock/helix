package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/world"
)

// oneOrb puts one orb of 1 at pos, standing still, and returns it.
func oneOrb(t *testing.T, p *Player, r *world.Region, pos mgl32.Vec3) *XPOrb {
	t.Helper()
	p.s.SpawnExperience(r, pos, 1)
	for _, e := range r.AppendEntities(nil) {
		if o, ok := e.Owner().(*XPOrb); ok && !o.taken {
			o.body.vel = mgl32.Vec3{}
			return o
		}
	}
	t.Fatal("no orb")
	return nil
}

// TestOrbSeeks checks when an orb looks for a player, whom it finds and where it goes, as on BDS.
func TestOrbSeeks(t *testing.T) {
	t.Parallel()
	p, d := meleeScene(t)
	freeze(d)
	runIn(t, d, func(r *world.Region) {
		feet := feetOf(p.entity.Position())
		// Three blocks over the player's feet is out of the box, and right over its middle.
		o := oneOrb(t, p, r, feet.Add(mgl32.Vec3{0, 3, 0}))
		defer o.remove(o.entity)
		wait := int32(o.entity.UniqueID()%xpOrbSeekSpread) + xpOrbSeekGrace //nolint:gosec // small
		for o.ticks = 1; xpOrbClockStep*o.ticks-1 <= wait; o.ticks++ {
			if o.follow(r, o.entity); o.target != nil {
				t.Fatalf("the orb had a target at tick %d, its first look is after %d", o.ticks, wait/xpOrbClockStep)
			}
		}
		if p.gameMode = GameModeSpectator; o.nearestPlayer(r, o.entity.Position()) != nil {
			t.Error("an orb found a spectator")
		}
		p.gameMode = GameModeSurvival
		before := o.entity.Position()
		o.follow(r, o.entity)
		if o.target != p {
			t.Fatal("the orb did not find the player when it was time")
		}
		moved, want := o.entity.Position().Sub(before), p.bodyCenter().Sub(before).Mul(xpOrbSeekScale)
		if !moved.ApproxEqualThreshold(want, 1e-3) || o.body.vel != (mgl32.Vec3{}) {
			t.Errorf("over the player the orb moved %v at speed %v, want %v and none", moved, o.body.vel, want)
		}
	})
}
