package world_test

import (
	"fmt"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/servertest"
	"github.com/helix-bedrock/helix/internal/testwait"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"
)

// restScene is a server with a ticking area on chunk 0,0. The chunks up to 8 from it are loaded
// on BDS and released on Helix, so their entities are only known by what was written down.
type restScene struct {
	t testing.TB
	s *helix.Server
	d *world.Dimension
}

// restChunk is the chunk the tests put entities in: blocks 80 to 95.
var restChunk = mcdb.ChunkPos{5, 0}

func openRestScene(t testing.TB, conf helix.Config) (restScene, func()) {
	t.Helper()
	s, stop := servertest.Run(t, conf)
	c := restScene{t: t, s: s, d: s.Host().Overworld()}
	c.console("gamerule domobspawning false")
	c.console("tickingarea add 0 0 0 15 0 15 home")
	return c, stop
}

// console runs a command that works on the world at once.
func (c restScene) console(line string) {
	c.t.Helper()
	if out := c.s.RunCommandAndWait(line); out.Failed() {
		c.t.Fatalf("%s: %v", line, out.Messages())
	}
}

// remote runs a command as one of another region: whatever it does to an entity is queued.
func (c restScene) remote(line string) {
	c.t.Helper()
	if out := c.s.RunCommand(line); out.Failed() {
		c.t.Fatalf("%s: %v", line, out.Messages())
	}
}

// finds is how many entities a selector finds from another region.
func (c restScene) finds(sel string) int {
	out := c.s.RunCommand("testfor " + sel)
	return int(out.Successes())
}

// put makes entities in a chunk that ticks meanwhile and has it released.
func (c restScene) put(pos mcdb.ChunkPos, lines ...string) {
	c.t.Helper()
	ticket := c.d.KeepLoaded(world.Chunks(pos), true)
	servertest.WaitFor(c.t, "the chunk to tick", func() bool {
		ticks := false
		regiontest.Run(c.d, pos, func(r *world.Region) { ticks, _ = r.ChunkTicked(pos) })
		return ticks
	})
	for _, line := range lines {
		c.console(line)
	}
	regiontest.Run(c.d, pos, func(*world.Region) {})
	ticket.Release()
	c.released(pos)
}

// released waits until the chunk is not loaded.
func (c restScene) released(pos mcdb.ChunkPos) {
	c.t.Helper()
	servertest.WaitFor(c.t, "the chunk to be released", func() bool {
		done := make(chan bool, 1)
		return !c.d.RunIfLoaded(pos, func(r *world.Region) { done <- r.ChunkLoaded(pos) }) || !<-done
	})
}

// saved loads the chunk and returns the save of every entity in it, by type and first tag, with
// how many there are of each.
func (c restScene) saved(pos mcdb.ChunkPos) (saves map[string]map[string]any, n map[string]int) {
	saves, n = map[string]map[string]any{}, map[string]int{}
	regiontest.Run(c.d, pos, func(r *world.Region) {
		for _, e := range r.AppendEntities(nil) {
			if e.Chunk() != pos || e.Removed() {
				continue
			}
			if s, ok := e.Saved(); ok {
				key := fmt.Sprint(s.Data[nbtkey.Identifier])
				if tags := e.Tags(); len(tags) > 0 {
					key += tags[len(tags)-1]
				}
				saves[key] = s.Data
				n[key]++
			}
		}
	})
	return saves, n
}

// TestCommandsOnReleasedChunks finds and changes entities of a chunk Helix released and BDS keeps
// loaded, each of them once, and leaves the others there as they were.
func TestCommandsOnReleasedChunks(t *testing.T) {
	t.Parallel()
	commandsReach(t, false)
}

// TestCommandsOnOtherRegions does the same while the chunk is loaded in another region than the
// command's.
func TestCommandsOnOtherRegions(t *testing.T) {
	t.Parallel()
	commandsReach(t, true)
}

// commandsReach runs commands on entities of restChunk, which stays loaded with held set.
func commandsReach(t *testing.T, held bool) {
	t.Helper()
	c, _ := openRestScene(t, servertest.Config(t))
	c.put(restChunk,
		"summon cow 88 -60 8", "tag @e[type=cow,x=88,y=-60,z=8,r=1] add Moo", "summon zombie 90 -60 8", "tag @e[type=zombie,x=90,y=-60,z=8,r=1] add Zed", "summon armor_stand 84 -60 4", "tag @e[type=armor_stand,x=84,y=-60,z=4,r=1] add Stand", "summon cow 86 -60 12", "tag @e[type=cow,x=86,y=-60,z=12,r=1] add Doomed",
		"replaceitem entity @e[tag=Stand] slot.weapon.mainhand 0 diamond_sword",
		`loot spawn 92 -60 12 loot "entities/cow"`)
	if held {
		ticket := c.d.KeepLoaded(world.Chunks(restChunk), false)
		defer ticket.Release()
	}
	before, had := c.saved(restChunk)
	if held {
		// The first search from no region has a lone one write its entities down.
		servertest.WaitFor(t, "the entities to be found", func() bool { return c.finds("@e[x=88,y=-60,z=8,r=20]") >= 5 })
	} else {
		c.released(restChunk)
	}
	if len(had) < 5 || c.finds("@e[x=88,y=-60,z=8,r=20]") < 5 {
		t.Fatalf("the chunk has %v and %d are found", had, c.finds("@e[x=88,y=-60,z=8,r=20]"))
	}
	for sel, want := range map[string]int{
		"@e[type=cow]": 2, "@e[type=cow,tag=Moo]": 1, "@e[family=zombie]": 1, "@e[type=item]": had["minecraft:item"],
		"@e[type=cow,x=88,y=-60,z=8,r=3]": 1, "@e[type=cow,x=0,y=-60,z=0,r=40]": 0, "@e[hasitem={item=diamond_sword,location=slot.weapon.mainhand}]": 1, "@e[type=cow,tag=]": 0, "@e[type=item,tag=]": had["minecraft:item"],
	} {
		if n := c.finds(sel); n != want {
			t.Errorf("%s finds %d, want %d", sel, n, want)
		}
	}
	c.remote("tag @e[tag=Moo] add red")
	if c.finds("@e[tag=red]") != 1 {
		t.Error("a tag is not seen at once")
	}
	c.remote("effect @e[tag=Zed] slowness 9999 1")
	c.remote(`loot replace entity @e[tag=Zed] slot.weapon.offhand 0 loot "entities/cow"`)
	c.remote("replaceitem entity @e[tag=Zed] slot.armor.head 0 golden_helmet")
	c.remote("damage @e[tag=Moo] 3")
	c.remote("event entity @e[tag=Zed] minecraft:as_baby")
	c.remote("kill @e[tag=Doomed]")
	if c.finds("@e[tag=Doomed]") != 0 {
		t.Error("a killed cow is found")
	}
	c.console("setblock 0 -60 0 stone") // the changes were queued before this
	var after map[string]map[string]any
	var n map[string]int
	servertest.WaitFor(t, "the changes", func() bool {
		after, n = c.saved(restChunk)
		moo, zed := after["minecraft:cowMoo"], after["minecraft:zombieZed"]
		return n["minecraft:cowDoomed"] == 0 && len(moo["Tags"].([]string)) == 2 && zed["ActiveEffects"] != nil && !reflect.DeepEqual(moo["Attributes"], before["minecraft:cowMoo"]["Attributes"])
	})
	if n["minecraft:cowMoo"] != 1 || n["minecraft:zombieZed"] != 1 || n["minecraft:armor_standStand"] != 1 {
		t.Errorf("entities doubled or lost: %v", n)
	}
	if !strings.Contains(fmt.Sprint(after["minecraft:zombieZed"]["definitions"]), "+minecraft:zombie_baby") {
		t.Error("the event did not run")
	}
	if reflect.DeepEqual(after["minecraft:zombieZed"]["Offhand"], before["minecraft:zombieZed"]["Offhand"]) {
		t.Error("no loot in the hand")
	}
	if reflect.DeepEqual(after["minecraft:zombieZed"]["Armor"], before["minecraft:zombieZed"]["Armor"]) {
		t.Error("no helmet")
	}
	if a, b := after["minecraft:armor_standStand"], before["minecraft:armor_standStand"]; !reflect.DeepEqual(a, b) {
		t.Errorf("the armour stand changed:\n%v\n%v", b, a)
	}
	// Several commands in a row keep a released chunk loaded for a while: they are found there.
	cows, helmets := 0, 0
	defer func() {
		if t.Failed() {
			t.Logf("last found %d changed cows and %d helmets; %d of all, %d resting", cows, helmets, c.finds("@e"), c.d.RestingCount())
		}
	}()
	servertest.WaitFor(t, "the changed entities to be found", func() bool {
		cows, helmets = c.finds("@e[tag=Moo,tag=red]"), c.finds("@e[hasitem={item=golden_helmet,location=slot.armor.head}]")
		return cows == 1 && helmets == 1
	})
}

// TestTeleportFromReleasedChunk moves entities out of a released chunk, to one that ticks and to
// another released one: each is in one place, also for a second command in the same moment.
func TestTeleportFromReleasedChunk(t *testing.T) {
	t.Parallel()
	c, _ := openRestScene(t, servertest.Config(t))
	c.put(restChunk, "summon armor_stand 88 -60 8", "tag @e[type=armor_stand,x=88,y=-60,z=8,r=1] add Home", "summon armor_stand 84 -60 8", "tag @e[type=armor_stand,x=84,y=-60,z=8,r=1] add Away")
	c.remote("tp @e[tag=Home] 4 -60 4")
	c.remote("tp @e[tag=Away] 100 -60 8")
	c.remote("tag @e[tag=Away] add late")
	defer func() {
		for _, pos := range []mcdb.ChunkPos{{0, 0}, restChunk, {6, 0}} {
			_, n := c.saved(pos)
			t.Log(pos, n)
		}
	}()
	at := func(name string, x int) string { return fmt.Sprintf("@e[tag=%s,x=%d,y=-60,z=6,r=4]", name, x) }
	servertest.WaitFor(t, "the stands to arrive", func() bool { return c.finds(at("Home", 4)) == 1 && c.finds(at("Away", 100)) == 1 })
	servertest.WaitFor(t, "the tag", func() bool { return c.finds("@e[tag=Away,tag=late]") == 1 })
	for _, name := range []string{"Home", "Away"} {
		if n := c.finds("@e[tag=" + name + "]"); n != 1 {
			t.Errorf("%d of %s", n, name)
		}
	}
	saves, n := c.saved(mcdb.ChunkPos{6, 0})
	if n["minecraft:armor_standAway"] != 1 || len(saves["minecraft:armor_standAway"]["Tags"].([]string)) != 2 {
		t.Errorf("saved: %v", saves)
	}
	if _, n := c.saved(restChunk); len(n) != 0 {
		t.Errorf("left behind: %v", n)
	}
}

// TestReleasedEntitiesAfterRestart finds no entity of a released chunk after a restart until the
// chunk ticks, with what a command changed kept.
func TestReleasedEntitiesAfterRestart(t *testing.T) {
	t.Parallel()
	conf := servertest.Config(t)
	c, stop := openRestScene(t, conf)
	c.put(restChunk, "summon armor_stand 88 -60 8", "tag @e[type=armor_stand,x=88,y=-60,z=8,r=1] add Stand", "summon armor_stand 84 -60 8", "tag @e[type=armor_stand,x=84,y=-60,z=8,r=1] add Gone")
	c.remote("tag @e[tag=Stand] add kept")
	c.remote("kill @e[tag=Gone]")
	stop() // with the changes only just asked for
	s, _ := servertest.Run(t, conf)
	c = restScene{t: t, s: s, d: s.Host().Overworld()}
	if n := c.finds("@e[type=armor_stand]"); n != 0 {
		t.Errorf("%d found before their chunk ticked", n)
	}
	c.put(restChunk)
	if n := c.finds("@e[type=armor_stand]"); n < 1 || n > 2 || c.finds("@e[tag=Stand]") != 1 {
		t.Errorf("%d found", n)
	}
}

// TestRepeatedCommandHoldsChunk runs a command every tick on an entity of a released chunk: the
// chunk loads once and stays, and is released some seconds after the last one.
func TestRepeatedCommandHoldsChunk(t *testing.T) {
	t.Parallel()
	c, _ := openRestScene(t, servertest.Config(t))
	c.put(restChunk, "summon armor_stand 88 -60 8", "tag @e[type=armor_stand,x=88,y=-60,z=8,r=1] add Stand")
	loads := 0
	loaded := func() bool {
		done := make(chan bool, 1)
		return c.d.RunIfLoaded(restChunk, func(r *world.Region) { done <- r.ChunkLoaded(restChunk) }) && <-done
	}
	// The first load waits for the disk to take the chunk's save, however long that is.
	const stays = 30
	// The chunk has a minute to come, and then a minute for each look: how long the looks take
	// together is the machine's affair.
	end := time.Now().Add(testwait.Limit)
	for was, rounds := false, 0; rounds < stays; time.Sleep(50 * time.Millisecond) {
		c.remote("effect @e[tag=Stand] speed 5")
		now := loaded()
		switch {
		case !now:
			rounds = 0
		case !was:
			loads++
			rounds = 1
		default:
			rounds++
		}
		was = now
		if loads > 2 || time.Now().After(end) {
			t.Fatalf("the chunk was loaded %d times, now %v, %d rounds of %d", loads, now, rounds, stays)
		}
		if now {
			end = time.Now().Add(testwait.Limit)
		}
	}
	c.released(restChunk)
	if n := c.finds("@e[tag=Stand]"); n != 1 {
		t.Errorf("%d found after it was released", n)
	}
}

// TestForgottenPastEveryArea finds nothing in a chunk BDS would not have loaded, and nothing
// there once an area covers it again until it ticks.
func TestForgottenPastEveryArea(t *testing.T) {
	t.Parallel()
	c, _ := openRestScene(t, servertest.Config(t))
	c.put(mcdb.ChunkPos{8, 0}, "summon armor_stand 136 -60 8", "tag @e[type=armor_stand,x=136,y=-60,z=8,r=1] add Edge")
	c.put(mcdb.ChunkPos{9, 0}, "summon armor_stand 152 -60 8", "tag @e[type=armor_stand,x=152,y=-60,z=8,r=1] add Past")
	if c.finds("@e[tag=Edge]") != 1 || c.finds("@e[tag=Past]") != 0 {
		t.Error("the area does not end 8 chunks out")
	}
	servertest.WaitFor(t, "the far one to be forgotten", func() bool { return c.d.RestingCount() == 1 })
	spawn := c.d.NewAreaHold(world.HolderSpawn)
	defer spawn.Release()
	spawn.MoveBox(144, 0, 159, 15)
	if c.finds("@e[tag=Past]") != 0 {
		t.Error("found before its chunk ticked")
	}
	c.put(mcdb.ChunkPos{9, 0})
	if c.finds("@e[tag=Past]") != 1 {
		t.Error("not found after its chunk ticked")
	}
}

// BenchmarkReleasedCows is what cows of released chunks cost: bytes for each, and the search of a
// command that finds them all.
func BenchmarkReleasedCows(b *testing.B) {
	for _, n := range []int{1000, 10000} {
		b.Run(strconv.Itoa(n), func(b *testing.B) {
			c, stop := openRestScene(b, servertest.Config(b))
			defer stop()
			h := c.s.Host()
			// The ticking area is no neighbour, whose region would keep what it last worked on.
			c.console("tickingarea remove_all")
			c.console("tickingarea add 8000 0 8000 8015 0 8015 far")
			spawn := c.d.NewAreaHold(world.HolderSpawn)
			spawn.MoveBox(32, -80, 127, 127)
			ticket := c.d.KeepLoaded(world.Box(32, -80, 127, 127), false)
			for i := range n {
				if _, ok := h.SpawnMob(c.d, entityname.Cow, mgl32.Vec3{36.5 + float32(i%6*16), -60, -75.5 + float32(i/6%12*16)}, 0); !ok {
					b.Fatal("no cow")
				}
			}
			servertest.WaitFor(b, "the cows", func() bool { return c.finds("@e[type=cow]") == n })
			ticket.Release()
			servertest.WaitFor(b, "the chunks to be released", func() bool { return c.d.RestingCount() == n })
			heap := func() uint64 {
				var m runtime.MemStats
				for range 3 {
					runtime.GC()
				}
				runtime.ReadMemStats(&m)
				return m.HeapAlloc
			}
			// The rest of the world may still settle: the least of a few.
			least := func() uint64 {
				v := heap()
				for range 5 {
					time.Sleep(200 * time.Millisecond)
					v = min(v, heap())
				}
				return v
			}
			for b.Loop() {
				if c.finds("@e[type=cow]") != n {
					b.Fatal("not all found")
				}
			}
			with := least()
			spawn.Release()
			servertest.WaitFor(b, "the cows to be forgotten", func() bool { return c.d.RestingCount() == 0 })
			b.ReportMetric((float64(with)-float64(least()))/float64(n), "B/cow")
		})
	}
}
