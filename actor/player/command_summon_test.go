package player

import (
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/server/plugin"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// TestSummonAtKinds has /ride summon lit TNT that is TNT, not a mob of its definition, and a boat that
// ignores the name given to it.
func TestSummonAtKinds(t *testing.T) {
	t.Parallel()
	p, d := apiWorldOf(t, func(*Setup) {}, true)
	p.flush = func() {} // no client to flush to
	p.s.setUpMobs()
	at := mgl32.Vec3{5, 0, 5}
	runIn(t, d, func(r *world.Region) {
		cow, ok := p.s.newMob(entityname.Cow, at, 0, definition.InitSpawned, "")
		if !ok || !cow.spawnNow(r, SpawnCommand) {
			t.Error("no cow")
			return
		}
		target := EntityTarget{e: cow.entity}
		for _, typ := range []string{nameTNT, entityname.XpOrb, entityname.EnderCrystal} {
			made, ok := p.s.SummonAt(target, typ, "", "Bob")
			if e, isEntity := made.(EntityTarget); !ok || !isEntity || e.e != nil {
				t.Errorf("%s was summoned as a mob", typ)
			}
		}
		made, ok := p.s.SummonAt(target, entityname.Boat, "", "Bob")
		if !ok {
			t.Error("no boat")
			return
		}
		if b, isBoat := made.(EntityTarget).e.Owner().(*Boat); !isBoat || b.name != "" {
			t.Error("the boat took the name")
		}
	})
}

// summonWorld is a commandWorld with mobs, whose player is out of the way of what is summoned.
func summonWorld(t *testing.T) (*Player, *world.Dimension) {
	t.Helper()
	p, d := commandWorld(t)
	p.s.setUpMobs()
	p.s.global = newGlobal(func(v any, _ []byte) { t.Errorf("global owner panicked: %v", v) })
	t.Cleanup(p.s.global.close)
	return p, d
}

// foundTypes are the types of the entities that have one (the test's player has none) @e finds for a command block in r, sorted.
func foundTypes(p *Player, r *world.Region) []string {
	src := &CommandBlockSource{h: p.s, r: r, d: r.Dimension(), pos: cube.Pos{1, -50, 8}}
	var found []string
	for _, target := range src.Targets(command.Selector{Kind: "e"}) {
		if e, ok := target.(EntityTarget); ok && e.entityType() != "" {
			found = append(found, e.entityType())
		}
	}
	slices.Sort(found)
	return found
}

// TestSummonFoundSameTick checks that what a command summons is there for the next command of the same
// tick, whatever kind of actor it is, as on BDS 1.26.70.
func TestSummonFoundSameTick(t *testing.T) {
	t.Parallel()
	p, d := summonWorld(t)
	types := []string{
		entityname.Cow, entityname.Tnt, entityname.XpOrb, entityname.EnderCrystal, entityname.Arrow, entityname.Boat, entityname.Minecart, nameEvokerFang,
	}
	slices.Sort(types)
	onRegion(d, func(r *world.Region) {
		for i, typ := range types {
			if !p.s.Summon(r, typ, mgl32.Vec3{float32(i) + 2.5, 100, 8.5}, 0, "", "") {
				t.Errorf("%s was not summoned", typ)
			}
		}
		if got := foundTypes(p, r); !slices.Equal(got, types) {
			t.Errorf("@e finds %v in the same tick, want %v", got, types)
		}
	})
}

// TestSummonRefusedSameTick checks that a listener still keeps a summoned mob out, and is asked on
// the region that runs the command, before the entity can be found.
func TestSummonRefusedSameTick(t *testing.T) {
	t.Parallel()
	p, d := summonWorld(t)
	asked := 0
	p.s.game.mobSpawnEv.add(plugin.NewOwners(nil).Get("test"), Normal, func(e *MobSpawnEvent) {
		asked++
		if found := foundTypes(p, e.Region); len(found) != 0 {
			t.Errorf("%v found before the listener answered", found)
		}
		e.Cancel()
	})
	p.s.game.mobSpawnEv.freeze(new([]refresher))
	onRegion(d, func(r *world.Region) {
		if p.s.Summon(r, entityname.Cow, mgl32.Vec3{3.5, 100, 8.5}, 0, "", "") {
			t.Error("the refused mob was said to be summoned")
		}
		if found := foundTypes(p, r); asked != 1 || len(found) != 0 {
			t.Errorf("asked %d times, found %v; want once and nothing", asked, found)
		}
	})
}

// TestSummonChain has a chain of command blocks summon an entity and tag what the block before it summoned.
func TestSummonChain(t *testing.T) {
	t.Parallel()
	p, d := summonWorld(t)
	var seen []int
	summoned := []string{entityname.Cow, entityname.Tnt}
	const line = "summonchain"
	p.s.commands = command.NewManager(nil)
	c, err := command.NewBuilder(line, "A test.").Permission(command.Host).Overload(func(src command.Source, _ command.Args, _ *command.Output) {
		seen = append(seen, len(foundTypes(p, SourceRegion(src))))
		p.s.Summon(SourcePlace(src, d), summoned[len(seen)%len(summoned)], mgl32.Vec3{3.5, 100, 8.5}, 0, "", "")
	}).Build()
	if err != nil {
		t.Fatal(err)
	}
	p.s.commands.Register("test", c)
	onRegion(d, func(r *world.Region) {
		for i, name := range []string{blockname.CommandBlock, blockname.ChainCommandBlock, blockname.ChainCommandBlock} {
			cb := placeCommand(t, p, r, cube.Pos{2 + i, -50, 2}, name, cube.FaceEast, false)
			cb.Command, cb.auto, cb.conditionMet = line, true, true
		}
		start := cube.Pos{2, -50, 2}
		b, _ := r.Block(start, 0)
		p.s.TickCommandBlock(r, start, b)
	})
	if want := []int{0, 1, 2}; !slices.Equal(seen, want) {
		t.Errorf("the blocks of the chain found %v entities, want %v", seen, want)
	}
}

// TestSummonKnot has a summoned leash knot stay on a fence with nothing tied to it, go with the fence, and go
// at once from anything else, a wall included, as measured on BDS 1.26.70.
func TestSummonKnot(t *testing.T) {
	t.Parallel()
	p, d := summonWorld(t)
	cases := []struct {
		block string
		up    float32
		stays bool
	}{
		{blockname.OakFence, 0, true},
		{blockname.NetherBrickFence, 0, true},
		{blockname.OakFence, 0.45, true},
		{blockname.OakFence, -0.45, true},
		{blockname.OakFence, 0.5, false},
		{blockname.OakFence, -0.7, false},
		{blockname.CobblestoneWall, 0, false},
		{blockname.FenceGate, 0, false},
		{blockname.Stone, 0, false},
	}
	// A knot with nothing tied to it must outlive the check for that, which comes at least this often.
	const checks = 2 * paintingCheck * (1 + paintingCheckSpread)
	at := func(i int) cube.Pos { return cube.Pos{2 + i, 100, 8} }
	onRegion(d, func(r *world.Region) {
		for i, c := range cases {
			setNamed(t, p, r, at(i), c.block, nil)
			pos := floorCenter(at(i)).Add(mgl32.Vec3{0, c.up, 0})
			if !p.s.CanSummon(leashKnotID) || !p.s.Summon(r, leashKnotID, pos, 0, "", "") {
				t.Fatal("no knot was summoned")
			}
		}
		knots := map[int]*LeashKnot{}
		for _, e := range r.AppendEntities(nil) {
			if k, ok := e.Owner().(*LeashKnot); ok {
				knots[int(e.Position()[0])-2] = k
			}
		}
		for i, c := range cases {
			k := knots[i]
			if k == nil {
				t.Errorf("%s: the knot is not there in the tick it was summoned", c.block)
				continue
			}
			for range int(checks) {
				k.tick(k.entity)
			}
			if k.gone == c.stays {
				t.Errorf("knot %v above the bottom of %s: gone %v, want %v", c.up, c.block, k.gone, !c.stays)
			}
		}
		setNamed(t, p, r, at(0), blockname.Air, nil)
		if k := knots[0]; k != nil {
			if k.tick(k.entity); !k.gone {
				t.Error("the knot stayed when its fence went")
			}
		}
	})
}
