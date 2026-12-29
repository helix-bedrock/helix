package player_test

import (
	"math"
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/componentname"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// Actors of the game that no list of entity types names.
const (
	evokerFangID   = "minecraft:evocation_fang"
	fallingBlockID = "minecraft:falling_block"
	leashKnotID    = "minecraft:leash_knot"
)

// summonWorld is a world with mobs and command blocks, with the listeners register adds, whose player is an operator out
// of the way of what is summoned.
func summonWorld(t *testing.T, register func(s *player.Setup)) *playertest.World {
	t.Helper()
	w := playertest.Open(t, player.Start{Machines: true, Register: register})
	w.In.Abilities.SetGameMode(player.GameModeCreative, player.GameModeCreative)
	w.In.Abilities.SetPermission(player.PermissionOperator)
	rules := w.HostIn.Rules()
	rules.CommandBlocksEnabled, rules.CommandBlockOutput, rules.MaxCommandChainLength = true, true, math.MaxUint16
	w.HostIn.SetUpMobs()
	t.Cleanup(w.HostIn.StartGlobal(func(v any, _ []byte) { t.Errorf("global owner panicked: %v", v) }))
	return w
}

// foundTypes are the types of the entities that have one (the test's player has none) @e finds for a command block in r, sorted.
func foundTypes(w *playertest.World, r *world.Region) []string {
	var found []string
	for _, target := range w.HostIn.CommandSource(r, cube.Pos{1, -50, 8}).Targets(command.Selector{Kind: "e"}) {
		if e, ok := target.(player.EntityTarget); ok && w.HostIn.EntityType(e) != "" {
			found = append(found, w.HostIn.EntityType(e))
		}
	}
	slices.Sort(found)
	return found
}

// TestSummonAtKinds has /ride summon lit TNT that is TNT, not a mob of its definition, and a boat that
// ignores the name given to it.
func TestSummonAtKinds(t *testing.T) {
	t.Parallel()
	w := playertest.Open(t, player.Start{Owned: true})
	*w.In.Flush = func() {} // no client to flush to
	w.HostIn.SetUpMobs()
	at := mgl32.Vec3{5, 0, 5}
	w.Run(func(r *world.Region) {
		cow, ok := w.Host.SpawnMob(r, entityname.Cow, at, 0)
		if !ok || cow.Entity().Region() != r {
			t.Error("no cow")
			return
		}
		target := w.HostIn.Target(cow.Entity())
		for _, typ := range []string{entityname.Tnt, entityname.XpOrb, entityname.EnderCrystal} {
			made, ok := w.Host.SummonAt(target, typ, "", "Bob")
			if e, isEntity := made.(player.EntityTarget); !ok || !isEntity || e.Entity() != nil {
				t.Errorf("%s was summoned as a mob", typ)
			}
		}
		// The old names make the villager that trades and its zombie, as on BDS.
		for old, want := range map[string]string{entityname.Villager: entityname.VillagerV2, entityname.ZombieVillager: entityname.ZombieVillagerV2} {
			made, ok := w.Host.SummonAt(target, old, "", "")
			if e, is := made.(player.EntityTarget); !ok || !is || w.HostIn.EntityType(e) != want {
				t.Errorf("/ride summons %v for %s, want %s", made, old, want)
			}
		}
		made, ok := w.Host.SummonAt(target, entityname.Boat, "", "Bob")
		if !ok {
			t.Error("no boat")
			return
		}
		if b, isBoat := made.(player.EntityTarget).Entity().Owner().(*player.Boat); !isBoat || *playertest.Boat(b).Name != "" {
			t.Error("the boat took the name")
		}
	})
}

// TestSummonFoundSameTick checks that what a command summons is there for the next command of the same
// tick, whatever kind of actor it is, as on BDS 1.26.70.
func TestSummonFoundSameTick(t *testing.T) {
	t.Parallel()
	w := summonWorld(t, nil)
	types := []string{
		entityname.Cow, entityname.Tnt, entityname.XpOrb, entityname.EnderCrystal, entityname.Arrow, entityname.Boat, entityname.Minecart, evokerFangID,
	}
	slices.Sort(types)
	w.Run(func(r *world.Region) {
		for i, typ := range types {
			if !w.Host.Summon(r, typ, mgl32.Vec3{float32(i) + 2.5, 100, 8.5}, 0, "", "") {
				t.Errorf("%s was not summoned", typ)
			}
		}
		if got := foundTypes(w, r); !slices.Equal(got, types) {
			t.Errorf("@e finds %v in the same tick, want %v", got, types)
		}
	})
}

// TestSummonRefusedSameTick checks that a listener still keeps a summoned mob out, and is asked on
// the region that runs the command, before the entity can be found.
func TestSummonRefusedSameTick(t *testing.T) {
	t.Parallel()
	var w *playertest.World
	asked := 0
	w = summonWorld(t, func(s *player.Setup) {
		if err := player.OnMobSpawn(s, func(e *player.MobSpawnEvent) {
			asked++
			if found := foundTypes(w, e.Region); len(found) != 0 {
				t.Errorf("%v found before the listener answered", found)
			}
			e.Cancel()
		}, player.Normal); err != nil {
			t.Fatal(err)
		}
	})
	w.Run(func(r *world.Region) {
		if w.Host.Summon(r, entityname.Cow, mgl32.Vec3{3.5, 100, 8.5}, 0, "", "") {
			t.Error("the refused mob was said to be summoned")
		}
		if found := foundTypes(w, r); asked != 1 || len(found) != 0 {
			t.Errorf("asked %d times, found %v; want once and nothing", asked, found)
		}
	})
}

// TestPlacedFoundSameTick checks that what a player or a block puts in the world is there within the same
// tick too, as measured on BDS 1.26.70, and that a boat or cushion has its item's name by then.
func TestPlacedFoundSameTick(t *testing.T) {
	t.Parallel()
	w := summonWorld(t, nil)
	at := mgl32.Vec3{8.5, 100, 8.5}
	stand := cube.Pos{8, 100, 8}
	made := map[string]func(r *world.Region){
		entityname.Boat:             func(r *world.Region) { w.Host.SpawnBoat(r, 0, false, at, 0) },
		entityname.Minecart:         func(r *world.Region) { w.Host.SpawnMinecart(r, entityname.Minecart, at) },
		entityname.ArmorStand:       func(r *world.Region) { w.Host.SpawnMob(r, entityname.ArmorStand, at, 0) },
		entityname.Cushion:          func(r *world.Region) { w.Host.SpawnCushion(r, at, 0, 0) },
		entityname.FireworksRocket:  func(r *world.Region) { w.Host.LaunchFirework(r, at, mgl32.Vec3{0, 1, 0}, player.ItemStack{}, nil) },
		entityname.LightningBolt:    func(r *world.Region) { w.Host.Strike(r, at) },
		entityname.AreaEffectCloud:  func(r *world.Region) { w.Host.SpawnCloud(r, at, 0, player.CloudSpec{}, nil) },
		entityname.FishingHook:      func(r *world.Region) { w.HostIn.CastHook(r, w.Player) },
		entityname.EyeOfEnderSignal: func(r *world.Region) { w.HostIn.ThrowEnderEye(r, at) },
		fallingBlockID:              func(r *world.Region) { w.Host.StartFalling(r, stand, w.Blocks.Air()) },
		itemname.Painting:           func(r *world.Region) { w.Host.SpawnPainting(r, stand, 0, w.HostIn.Motives()[0]) },
	}
	for typ, put := range made {
		w.Run(func(r *world.Region) {
			before := foundTypes(w, r)
			put(r)
			if found := foundTypes(w, r); len(found) != len(before)+1 || !slices.Contains(found, typ) {
				t.Errorf("%s: found %v, before %v", typ, found, before)
			}
			for _, e := range r.AppendEntities(nil) {
				if e != w.Player.Entity() {
					e.Remove()
				}
			}
		})
	}
}

// TestPeacefulKeepsMonstersOut checks who may come to a peaceful world and who leaves one that turns so.
func TestPeacefulKeepsMonstersOut(t *testing.T) {
	t.Parallel()
	w := summonWorld(t, nil)
	w.Freeze()
	kinds := map[string]bool{
		entityname.Zombie: false, entityname.Slime: false, entityname.Ghast: false, entityname.PiglinBrute: false, entityname.Vex: false,
		entityname.Shulker: true, entityname.Hoglin: true, entityname.Piglin: true, entityname.Pig: true, entityname.ZombieHorse: true,
	}
	at := mgl32.Vec3{8.5, 100, 8.5}
	w.Host.SetDifficulty(player.DifficultyHard)
	w.Run(func(r *world.Region) {
		for typ := range kinds {
			if !w.Host.Summon(r, typ, at, 0, "", "") {
				t.Errorf("%s was not summoned", typ)
			}
		}
	})
	w.Host.SetDifficulty(player.DifficultyPeaceful)
	w.Run(func(r *world.Region) {
		for _, e := range r.AppendEntities(nil) {
			o, ok := e.Owner().(*player.Mob)
			if !ok {
				continue
			}
			playertest.Mob(o).Apply()
			if stays := kinds[o.Type()]; e.Removed() == stays {
				t.Errorf("%s: removed %v, want stays %v", o.Type(), e.Removed(), stays)
			}
		}
		for typ, stays := range kinds {
			if got := w.Host.Summon(r, typ, at, 0, "", ""); got != stays {
				t.Errorf("%s summoned on peaceful: %v, want %v", typ, got, stays)
			}
		}
	})
}

// TestPaintingDrops checks who gets a painting's item back: anyone but a creative player, while entities drop.
func TestPaintingDrops(t *testing.T) {
	t.Parallel()
	w := summonWorld(t, nil)
	w.Freeze()
	for _, c := range []struct {
		name  string
		mode  int32
		rule  bool
		drops int
	}{{"survival", player.GameModeSurvival, true, 1}, {"creative", player.GameModeCreative, true, 0}, {"rule off", player.GameModeSurvival, false, 0}} {
		w.Run(func(r *world.Region) {
			*w.In.GameMode = c.mode
			w.HostIn.Rules().DoEntityDrops = c.rule
			o := w.Host.SpawnPainting(r, cube.Pos{8, 100, 8}, 0, w.HostIn.Motives()[0])
			if !o.Hurt(r, w.Player) {
				t.Errorf("%s: it still hangs", c.name)
			}
			n := 0
			for _, e := range r.AppendEntities(nil) {
				if i, ok := e.Owner().(*player.ItemActor); ok {
					n++
					if i.Stack().Name != itemname.Painting {
						t.Errorf("%s: dropped %s", c.name, i.Stack().Name)
					}
					e.Remove()
				}
			}
			if n != c.drops {
				t.Errorf("%s: %d items, want %d", c.name, n, c.drops)
			}
		})
	}
}

// TestSummonChain has a chain of command blocks summon an entity and tag what the block before it summoned.
func TestSummonChain(t *testing.T) {
	t.Parallel()
	w := summonWorld(t, nil)
	var seen []int
	summoned := []string{entityname.Cow, entityname.Tnt}
	const line = "summonchain"
	*w.HostIn.Commands = command.NewManager(nil)
	c, err := command.NewBuilder(line, "A test.").Permission(command.Host).Overload(func(src command.Source, _ command.Args, _ *command.Output) {
		seen = append(seen, len(foundTypes(w, player.SourceRegion(src))))
		w.Host.Summon(player.SourcePlace(src, w.Dim), summoned[len(seen)%len(summoned)], mgl32.Vec3{3.5, 100, 8.5}, 0, "", "")
	}).Build()
	if err != nil {
		t.Fatal(err)
	}
	w.Host.Commands().Register("test", c)
	w.Run(func(r *world.Region) {
		for i, name := range []string{blockname.CommandBlock, blockname.ChainCommandBlock, blockname.ChainCommandBlock} {
			pos := cube.Pos{2 + i, -50, 2}
			w.Set(t, r, pos, name, map[string]any{statename.FacingDirection: int32(cube.FaceEast), statename.ConditionalBit: uint8(0)})
			cb, ok := player.CommandBlockAt(r, pos)
			if !ok {
				t.Fatalf("no command block entity at %v", pos)
			}
			in := playertest.CommandBlock(cb)
			cb.Command, *in.Auto, *in.ConditionMet = line, true, true
		}
		start := cube.Pos{2, -50, 2}
		b, _ := r.Block(start, 0)
		w.Host.TickCommandBlock(r, start, b)
	})
	if want := []int{0, 1, 2}; !slices.Equal(seen, want) {
		t.Errorf("the blocks of the chain found %v entities, want %v", seen, want)
	}
}

// TestSummonKnot has a summoned leash knot stay on a fence with nothing tied to it, go with the fence, and go
// at once from anything else, a wall included, as measured on BDS 1.26.70.
func TestSummonKnot(t *testing.T) {
	t.Parallel()
	w := summonWorld(t, nil)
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
	// A knot with nothing tied to it must outlive the check for that, which comes at least every 120 ticks.
	const checks = 2 * 120
	at := func(i int) cube.Pos { return cube.Pos{2 + i, 100, 8} }
	w.Run(func(r *world.Region) {
		for i, c := range cases {
			w.Set(t, r, at(i), c.block, nil)
			pos := mgl32.Vec3{float32(at(i)[0]) + 0.5, float32(at(i)[1]) + c.up, float32(at(i)[2]) + 0.5}
			if !w.Host.CanSummon(leashKnotID) || !w.Host.Summon(r, leashKnotID, pos, 0, "", "") {
				t.Fatal("no knot was summoned")
			}
		}
		knots := map[int]*player.LeashKnot{}
		for _, e := range r.AppendEntities(nil) {
			if k, ok := e.Owner().(*player.LeashKnot); ok {
				knots[int(e.Position()[0])-2] = k
			}
		}
		for i, c := range cases {
			k := knots[i]
			if k == nil {
				t.Errorf("%s: the knot is not there in the tick it was summoned", c.block)
				continue
			}
			for range checks {
				playertest.Loose(k).Step(r)
			}
			if playertest.Loose(k).Gone() == c.stays {
				t.Errorf("knot %v above the bottom of %s: gone %v, want %v", c.up, c.block, playertest.Loose(k).Gone(), !c.stays)
			}
		}
		w.Set(t, r, at(0), blockname.Air, nil)
		if k := knots[0]; k != nil {
			if playertest.Loose(k).Step(r); !playertest.Loose(k).Gone() {
				t.Error("the knot stayed when its fence went")
			}
		}
	})
}

// TestSummonJohnny has a vindicator summoned as Johnny hunt what others leave alone, and one with another name not.
func TestSummonJohnny(t *testing.T) {
	t.Parallel()
	w := summonWorld(t, nil)
	w.Run(func(r *world.Region) {
		targets := map[string]string{}
		for i, name := range []string{"Johnny", "Jonny"} {
			at := mgl32.Vec3{5 + float32(i), -50, 8}
			if !w.Host.Summon(r, entityname.Vindicator, at, 0, "", name) {
				t.Fatalf("no vindicator called %s", name)
			}
		}
		for _, target := range w.HostIn.CommandSource(r, cube.Pos{1, -50, 8}).Targets(command.Selector{Kind: "e"}) {
			if e, ok := target.(player.EntityTarget); ok {
				if m, ok := e.Entity().Owner().(*player.Mob); ok {
					targets[m.NameTag()] = string(playertest.Mob(m).Brain.GoalComponent(componentname.BehaviorNearestAttackableTarget))
				}
			}
		}
		if len(targets) != 2 || targets["Johnny"] == targets["Jonny"] {
			t.Errorf("Johnny and Jonny look for the same targets: %v", targets)
		}
	})
}

// withRiderEvent is the event a camel husk of the desert spawns with: a husk and a parched ride it.
const withRiderEvent = "minecraft:spawn_with_rider"

// TestSummonBringsRiders has the riders of a camel husk in the world as soon as it is, before its
// first think finds it without riders and takes them away.
func TestSummonBringsRiders(t *testing.T) {
	t.Parallel()
	w := summonWorld(t, nil)
	want := []string{entityname.CamelHusk, entityname.Husk, entityname.Parched}
	w.Run(func(r *world.Region) {
		if !w.Host.Summon(r, entityname.CamelHusk, mgl32.Vec3{3.5, 100, 8.5}, 0, withRiderEvent, "") {
			t.Error("no camel husk")
		}
		if got := foundTypes(w, r); !slices.Equal(got, want) {
			t.Errorf("came with %v, want %v", got, want)
		}
	})
}

// mediumEvent is the event a sulfur cube big enough to hold a block spawns with.
const mediumEvent = "minecraft:spawn_medium"

// sulfurCube is a medium sulfur cube on solid ground, that has thought.
func sulfurCube(t *testing.T, w *playertest.World) *player.Mob {
	t.Helper()
	var cube *player.Mob
	w.Run(func(r *world.Region) {
		if !w.Host.Summon(r, entityname.SulfurCube, mgl32.Vec3{3.5, 100, 8.5}, 0, mediumEvent, "") {
			t.Error("no sulfur cube")
		}
		for _, e := range r.AppendEntitiesIn(nil, -64, -64, 64, 64) {
			if m, ok := e.Owner().(*player.Mob); ok {
				cube = m
			}
		}
	})
	if cube == nil {
		t.Fatal("the sulfur cube is not there")
	}
	w.WaitTicks(t, 2)
	return cube
}

// TestSulfurCubeSplits has a dead sulfur cube leave two small ones, and those nothing.
func TestSulfurCubeSplits(t *testing.T) {
	t.Parallel()
	w := summonWorld(t, nil)
	cube := sulfurCube(t, w)
	w.Run(func(*world.Region) { cube.Kill() })
	two := []string{entityname.SulfurCube, entityname.SulfurCube}
	w.Wait(t, func(r *world.Region) bool {
		return cube.Entity().Region() == nil && slices.Equal(foundTypes(w, r), two)
	})
	w.Run(func(r *world.Region) {
		for _, e := range r.AppendEntitiesIn(nil, -64, -64, 64, 64) {
			if m, ok := e.Owner().(*player.Mob); ok {
				m.Kill()
			}
		}
	})
	w.Wait(t, func(r *world.Region) bool { return len(foundTypes(w, r)) == 0 })
}

// TestSulfurCubePicksUp has a sulfur cube take one block off a stack on the ground: its definition names the blocks
// it wants by tags. A stick is none of them.
func TestSulfurCubePicksUp(t *testing.T) {
	t.Parallel()
	w := playertest.OpenFloor(t)
	at := w.Player.Entity().Position()
	var cube *player.Mob
	var stick, mud *player.ItemActor
	w.Run(func(*world.Region) {
		w.HostIn.Rules().MobGriefing = true
		cube, _ = w.Host.SpawnMobEvent(w.Dim, entityname.SulfurCube, at.Add(mgl32.Vec3{1.5, 0, 0}), 0, mediumEvent)
		drop := func(name string, x float32) *player.ItemActor {
			return w.Host.SpawnItem(w.Dim, player.ItemStack{Name: name, Count: 5}, at.Add(mgl32.Vec3{x, 0, 0}), mgl32.Vec3{})
		}
		stick, mud = drop(itemname.Stick, 2.5), drop(blockname.Mud, 4)
	})
	if cube == nil {
		t.Fatal("no sulfur cube")
	}
	w.Wait(t, func(*world.Region) bool {
		return playertest.Mob(cube).Brain.Equipment(mob.EquipMainhand).Name == blockname.Mud
	})
	w.Run(func(*world.Region) {
		if held := playertest.Mob(cube).Brain.Equipment(mob.EquipMainhand).Count; held != 1 || mud.Stack().Count != 4 || stick.Stack().Count != 5 {
			t.Errorf("holds %d, left %d of the mud and %d sticks", held, mud.Stack().Count, stick.Stack().Count)
		}
	})
}
