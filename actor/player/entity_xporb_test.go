package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/game/loot"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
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

// takeOrbs removes the orbs of r and returns what they were worth together.
func takeOrbs(r *world.Region) (worth int32) {
	for _, e := range r.AppendEntities(nil) {
		if o, ok := e.Owner().(*XPOrb); ok && !o.taken {
			worth += o.value
			o.remove(e)
		}
	}
	return worth
}

// TestRuleExperience checks that the game rules that stop drops stop their experience too: of
// breeding and fishing with domobloot, of a broken furnace with dotiledrops.
func TestRuleExperience(t *testing.T) {
	t.Parallel()
	p, d := meleeScene(t)
	freeze(d)
	cow := awardMob(t, p, d, entityname.Cow, mgl32.Vec3{4.5, -1, 4.5})
	at := cube.Pos{2, 0, 2}
	tables, err := loot.NewEntityTables()
	if err != nil {
		t.Fatal(err)
	}
	runIn(t, d, func(r *world.Region) {
		p.s.entityLoot = tables
		hook := &FishingHook{s: p.s, owner: p, entity: cow.entity, table: "loot_tables/gameplay/fishing.json"}
		check := func(rule, what string, on bool) {
			if worth := takeOrbs(r); (worth > 0) != on {
				t.Errorf("%s %v: %s gave %d experience", rule, on, what, worth)
			}
		}
		withRule(p, func(on bool) { p.s.ruleSet.Load().DoMobLoot = on }, func(on bool) {
			cow.Experience(nil, 5)
			check("domobloot", "breeding", on)
			if !hook.catch(r) {
				t.Fatal("the hook caught nothing")
			}
			check("domobloot", "fishing", on)
		})
		withRule(p, func(on bool) { p.s.ruleSet.Load().DoTileDrops = on }, func(on bool) {
			setNamed(t, p, r, at, blockname.Furnace, nil)
			c := p.s.chestAt(r, at)
			c.furnace.storedXP = 5 * furnaceXPScale
			c.furnaceBroken(r, at)
			check("dotiledrops", "a broken furnace", on)
		})
	})
}
