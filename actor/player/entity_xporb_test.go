package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/game/experience"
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
		wait := int32(o.entity.UniqueID()%experience.SeekSpread) + experience.SeekGrace //nolint:gosec // small
		for o.ticks = 1; experience.ClockStep*o.ticks-1 <= wait; o.ticks++ {
			if o.follow(r, o.entity); o.target != nil {
				t.Fatalf("the orb had a target at tick %d, its first look is after %d", o.ticks, wait/experience.ClockStep)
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
		moved, want := o.entity.Position().Sub(before), p.bodyCenter().Sub(before).Mul(experience.PullScale)
		if !moved.ApproxEqualThreshold(want, 1e-3) || o.body.vel != (mgl32.Vec3{}) {
			t.Errorf("over the player the orb moved %v at speed %v, want %v and none", moved, o.body.vel, want)
		}
	})
}

// TestOrbPath checks the way of orbs to a player against orbs recorded on BDS 1.26.70: one on the
// ground, and one that slides over the edge of a block four up. Both look for the player when their
// unique ID says, and rest with the bottom of their box on the block.
func TestOrbPath(t *testing.T) {
	t.Parallel()
	p, d := meleeScene(t)
	freeze(d)
	feet := mgl32.Vec3{8.5, 100, 8.5}
	runIn(t, d, func(r *world.Region) {
		for x := range 16 {
			for z := range 16 {
				setNamed(t, p, r, cube.Pos{x, 99, z}, blockname.Bedrock, nil)
			}
		}
		setNamed(t, p, r, cube.Pos{6, 103, 8}, blockname.Glass, nil)
		p.entity.Apply(world.Movement{Pos: p.entity.Position().Sub(feetOf(p.entity.Position())).Add(feet), OnGround: true, Tick: p.entity.Tick()})
		for _, c := range []struct {
			id    int64
			start mgl32.Vec3
			at    map[int]mgl32.Vec3 // by the orb's tick
			ticks int
		}{
			{-4294967290, mgl32.Vec3{6, 100, 4.1699}, map[int]mgl32.Vec3{24: {6, 100, 4.1699}, 35: {6.17699, 100, 4.47645}, 55: {6.71162, 100, 5.40245}, 65: {7.12533, 100, 6.11901}}, 65},
			{-4294967241, mgl32.Vec3{6.6379, 104, 8.1225}, map[int]mgl32.Vec3{49: {6.6379, 104, 8.1225}, 52: {7.23519, 104, 8.24359}, 54: {7.58302, 103.17351, 8.3141}}, 54},
		} {
			// In reach of the player it may be taken at any tick, so it gets more than one try.
			for done := false; !done; {
				o := &XPOrb{s: p.s, value: 1, health: itemHealth}
				o.body.s = p.s
				o.entity = r.NewEntity(o.config(c.id, p.s.runtimeIDs.Add(1), c.start, world.Rotation{}))
				r.Add(o.entity)
				for n := 1; n <= c.ticks && !o.taken; n++ {
					o.tick(o.entity)
					if want, ok := c.at[n]; ok && !o.taken && !o.entity.Position().ApproxEqualThreshold(want, 1e-4) {
						t.Errorf("orb %d at %v in tick %d, want %v", c.id, o.entity.Position(), n, want)
					}
				}
				if done = !o.taken; done {
					o.remove(o.entity)
				}
			}
		}
	})
}

// TestOrbReach checks that a player takes an orb its reach touches before the orb looks for it, and
// none further out, the limits measured on BDS, and that blasts and pistons find an orb.
func TestOrbReach(t *testing.T) {
	t.Parallel()
	p, d := meleeScene(t)
	freeze(d)
	runIn(t, d, func(r *world.Region) {
		feet := feetOf(p.entity.Position())
		for _, c := range []struct {
			off  mgl32.Vec3
			want bool
		}{
			{mgl32.Vec3{1.41, 0, 0}, true}, {mgl32.Vec3{0, 0, -1.44}, false},
			{mgl32.Vec3{0, 2.25, 0}, true}, {mgl32.Vec3{0, 2.375, 0}, false},
			{mgl32.Vec3{0, -0.625, 0}, true}, {mgl32.Vec3{0, -0.8, 0}, false},
		} {
			o := oneOrb(t, p, r, feet.Add(c.off))
			if _, _, _, ok := p.s.PistonBox(o.entity); !ok {
				t.Error("an orb has no box")
			}
			for range 40 * xpOrbTakeOneIn {
				p.tickPickup()
			}
			if o.taken != c.want {
				t.Errorf("orb %v from the feet: taken %v, want %v", c.off, o.taken, c.want)
			}
			if !o.taken {
				o.remove(o.entity)
			}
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
			c.furnace.SetStoredExperience(5)
			c.furnaceBroken(r, at)
			check("dotiledrops", "a broken furnace", on)
		})
	})
}
