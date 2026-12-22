package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/game/loot"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
)

// shearScene is one dispenser with shears over a floor, and what stands in front of it.
type shearScene struct {
	p         *Player
	d         *world.Dimension
	at, front cube.Pos
}

// newShearScene puts the dispenser, facing east, on a stone floor.
func newShearScene(t *testing.T) *shearScene {
	t.Helper()
	p, d, y := cartWorld(t, blockname.Stone, nil)
	p.s.setUpMobs()
	var err error
	if p.s.entityLoot, err = loot.NewEntityTables(); err != nil {
		t.Fatal(err)
	}
	p.s.ruleSet.Load().DoTileDrops = true
	s := &shearScene{p: p, d: d, at: cube.Pos{5, y + 1, 8}, front: cube.Pos{6, y + 1, 8}}
	onRegion(d, func(r *world.Region) {
		for x := 1; x < 13; x++ {
			for z := 3; z < 13; z++ {
				setNamed(t, p, r, cube.Pos{x, y, z}, blockname.Stone, nil)
				for up := 1; up < 5; up++ {
					r.SetBlock(cube.Pos{x, y + up, z}, 0, p.s.reg.Blocks.Air())
				}
			}
		}
		setNamed(t, p, r, s.at, blockname.Dispenser, map[string]any{statename.FacingDirection: int32(5)})
		s.load(r, 0)
	})
	return s
}

// load puts shears with this damage in the dispenser's first slot.
func (s *shearScene) load(r *world.Region, damage int32) {
	s.p.s.chestAt(r, s.at).Inventory(r).SetItem(0, withDamage(ItemStack{Name: itemname.Shears, Count: 1}, damage))
}

// spawn puts a mob off from the middle of the block in front.
func (s *shearScene) spawn(t *testing.T, typ, event string, off mgl32.Vec3) *Mob {
	t.Helper()
	o, ok := s.p.s.SpawnMobEvent(s.d, typ, blockVec(s.front).Add(mgl32.Vec3{0.5, 0, 0.5}).Add(off), 0, event)
	if !ok {
		t.Fatalf("no %s", typ)
	}
	waitRegion(t, s.d, func(*world.Region) bool { return o.entity != nil && o.entity.Region() != nil && o.m.Type() == typ })
	return o
}

// fire fires the dispenser once.
func (s *shearScene) fire(r *world.Region) {
	block, _ := r.Block(s.at, 0)
	s.p.s.Dispense(r, s.at, block)
}

// shears is what the dispenser holds.
func (s *shearScene) shears(r *world.Region) ItemStack {
	return s.p.s.chestAt(r, s.at).Inventory(r).Item(0)
}

// drops counts the items lying about by name.
func drops(r *world.Region) map[string]int {
	got := map[string]int{}
	for _, e := range r.AppendEntities(nil) {
		if i, ok := e.Owner().(*ItemActor); ok && !i.taken {
			got[i.stack.Name] += int(i.stack.Count)
		}
	}
	return got
}

// TestDispenserShearsMobs fires shears at each mob BDS shears, and at babies, sheared mobs and
// others it leaves.
func TestDispenserShearsMobs(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, typ, event string
		item             string // what drops, none if the mob is left alone
		low, high        int
		wears            bool
		again            bool // a second firing shears it again
	}{
		{"sheep", entityname.Sheep, "spawn_adult", blockname.WhiteWool, 1, 3, true, false},
		{"golem", entityname.SnowGolem, "", blockname.CarvedPumpkin, 1, 1, true, false},
		{"mooshroom", entityname.Mooshroom, "minecraft:become_red_adult", blockname.RedMushroom, 5, 5, true, false},
		{"sulfur cube", entityname.SulfurCube, "minecraft:spawn_medium", blockname.Dirt, 1, 1, true, true},
		{"small sulfur cube", entityname.SulfurCube, "minecraft:spawn_small", "", 0, 0, false, false},
		{"baby sheep", entityname.Sheep, "minecraft:entity_born", "", 0, 0, false, false},
		{"cow", entityname.Cow, "", "", 0, 0, false, false},
		{"copper golem", entityname.CopperGolem, "", "", 0, 0, false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := newShearScene(t)
			freeze(s.d)
			o := s.spawn(t, c.typ, c.event, mgl32.Vec3{})
			onRegion(s.d, func(r *world.Region) {
				if c.typ == entityname.Sheep && c.item != "" {
					o.m.SetColor(0)
				}
				if c.typ == entityname.SulfurCube && c.item != "" {
					o.setItem(0, ItemStack{Name: blockname.Dirt, Count: 1})
				}
			})
			waitTicks(t, s.d, 3)
			onRegion(s.d, func(r *world.Region) {
				if err := o.entity.Position().Sub(blockVec(s.front).Add(mgl32.Vec3{0.5, 0, 0.5})).Len(); err > 0.5 {
					t.Fatalf("the mob wandered %v off", err)
				}
				s.fire(r)
				if it := s.shears(r); it.Name != itemname.Shears || (it.Damage() == 1) != c.wears {
					t.Errorf("the dispenser holds %+v", it)
				}
			})
			waitTicks(t, s.d, 3)
			onRegion(s.d, func(r *world.Region) {
				got, n := drops(r), 0
				for name, k := range got {
					if c.item == blockname.WhiteWool || name == c.item {
						n += k
					} else {
						t.Errorf("dropped %d %s", k, name)
					}
				}
				if n < c.low || n > c.high {
					t.Errorf("dropped %v, want %d to %d %s", got, c.low, c.high, c.item)
				}
				if !c.wears {
					return
				}
				before := s.shears(r).Damage()
				s.fire(r)
				if (s.shears(r).Damage() > before) != c.again {
					t.Errorf("a second firing wore the shears from %d to %d", before, s.shears(r).Damage())
				}
			})
		})
	}
}

// waitTicks waits until the region has ticked n more times.
func waitTicks(t *testing.T, d *world.Dimension, n uint64) {
	t.Helper()
	var from uint64
	onRegion(d, func(r *world.Region) { from = uint64(r.CurrentTick()) })                     //nolint:gosec // ticks are positive
	waitRegion(t, d, func(r *world.Region) bool { return uint64(r.CurrentTick()) >= from+n }) //nolint:gosec // ticks are positive
}

// TestDispenserShearsHive takes a full hive's honeycomb, breaking worn-out shears, and leaves
// one not full.
func TestDispenserShearsHive(t *testing.T) {
	t.Parallel()
	s := newShearScene(t)
	onRegion(s.d, func(r *world.Region) {
		setNamed(t, s.p, r, s.front, blockname.Beehive, map[string]any{statename.HoneyLevel: int32(4)})
		s.fire(r)
		if s.shears(r).Damage() != 0 {
			t.Errorf("a hive not full wore the shears: %+v", s.shears(r))
		}
		setNamed(t, s.p, r, s.front, blockname.Beehive, map[string]any{statename.HoneyLevel: int32(5)})
		s.load(r, 238)
		s.fire(r)
		if it := s.shears(r); !it.Empty() {
			t.Errorf("the worn-out shears are still %+v", it)
		}
		if s.p.s.fullHive(r, s.front) {
			t.Error("the hive is still full")
		}
	})
	waitTicks(t, s.d, 3)
	onRegion(s.d, func(r *world.Region) {
		if got := drops(r); got[itemname.Honeycomb] != 3 || len(got) != 1 {
			t.Errorf("the hives gave %v", got)
		}
	})
}

// TestDispenserCutsLeads cuts a led sheep loose before shearing it, and every lead a holder
// has at once.
func TestDispenserCutsLeads(t *testing.T) {
	t.Parallel()
	s := newShearScene(t)
	sheep := s.spawn(t, entityname.Sheep, "minecraft:entity_born", mgl32.Vec3{})
	held := make([]*Mob, 0, 2)
	for range 2 {
		held = append(held, s.spawn(t, entityname.Cow, "", mgl32.Vec3{0, 0, 3}))
	}
	onRegion(s.d, func(r *world.Region) {
		for _, o := range held {
			o.m.SetLeashHolder(behavior.ID(sheep.entity.UniqueID()))
		}
		s.fire(r)
		for _, o := range held {
			if o.m.LeashHolder() != behavior.NoID || o.m.Flag(protocol.EntityDataFlagLeashed) {
				t.Error("a cow is still on its lead")
			}
		}
		if n := s.shears(r).Damage(); n != 1 {
			t.Errorf("the shears wore %d", n)
		}
	})
	waitTicks(t, s.d, 3)
	onRegion(s.d, func(r *world.Region) {
		if got := drops(r); got[itemname.Lead] != 2 || len(got) != 1 {
			t.Errorf("dropped %v", got)
		}
	})
}

// TestDispenserShearsAcrossTickingEdge shears mobs standing in a chunk that is loaded but not
// ticking, from a dispenser in one that is: as on BDS each firing shears them again, until
// their chunk ticks.
func TestDispenserShearsAcrossTickingEdge(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ typ, event, item string }{
		{entityname.Sheep, "spawn_adult", ""},
		{entityname.SnowGolem, "", blockname.CarvedPumpkin},
		{entityname.Mooshroom, "minecraft:become_red_adult", blockname.RedMushroom},
		{entityname.Bogged, "", ""},
	} {
		t.Run(c.typ, func(t *testing.T) {
			s := newShearScene(t)
			s.at, s.front = cube.Pos{15, s.at[1], 8}, cube.Pos{16, s.at[1], 8}
			s.d.SetEntityLoader(s.p.s.loadEntity)
			// The zone ends with the mob's chunk, {1, 0}, then with the dispenser's.
			v := s.d.AddViewer(func(packet.Packet) {}, func() {})
			defer v.Close()
			v.Move(mcdb.ChunkPos{-3, 0}, 8)
			beside := mcdb.ChunkPos{1, 0}
			state := func(ticking bool) {
				t.Helper()
				waitRegion(t, s.d, func(r *world.Region) bool {
					recent, loaded := r.ChunkTicked(beside)
					return loaded && recent == ticking
				})
			}
			state(true)
			onRegion(s.d, func(r *world.Region) {
				for x := 15; x < 20; x++ {
					for z := 6; z < 11; z++ {
						setNamed(t, s.p, r, cube.Pos{x, s.at[1] - 1, z}, blockname.Stone, nil)
						for up := range 4 {
							r.SetBlock(cube.Pos{x, s.at[1] + up, z}, 0, s.p.s.reg.Blocks.Air())
						}
					}
				}
				setNamed(t, s.p, r, s.at, blockname.Dispenser, map[string]any{statename.FacingDirection: int32(5)})
				s.load(r, 0)
			})
			o := s.spawn(t, c.typ, c.event, mgl32.Vec3{})
			waitTicks(t, s.d, 3)
			v.Move(mcdb.ChunkPos{-4, 0}, 8)
			state(false)
			for i := range int32(3) {
				if i == 2 && c.typ == entityname.Sheep {
					// Sheared with its chunk unloaded and loaded again in between.
					v.Move(mcdb.ChunkPos{-6, 0}, 8)
					waitRegion(t, s.d, func(r *world.Region) bool {
						_, loaded := r.ChunkTicked(beside)
						return !loaded
					})
					v.Move(mcdb.ChunkPos{-4, 0}, 8)
					state(false)
					onRegion(s.d, func(r *world.Region) {
						o = nil
						for _, e := range r.AppendEntities(nil) {
							if m, ok := e.Owner().(*Mob); ok && m.m.Type() == c.typ {
								o = m
							}
						}
					})
					if o == nil {
						t.Fatal("the mob did not come back")
					}
				}
				waitTicks(t, s.d, 3)
				onRegion(s.d, func(r *world.Region) {
					s.fire(r)
					if n := s.shears(r).Damage(); n != i+1 {
						t.Errorf("firing %d wore the shears to %d", i+1, n)
					}
					if o.m.Flag(protocol.EntityDataFlagSheared) || o.m.Type() != c.typ {
						t.Error("the mob changed without ticking")
					}
				})
			}
			waitTicks(t, s.d, 3)
			onRegion(s.d, func(r *world.Region) {
				n := 0
				for name, k := range drops(r) {
					if c.item == "" || name == c.item {
						n += k
					}
				}
				if want := map[string]int{entityname.Mooshroom: 15}[c.typ]; n < max(want, 3) {
					t.Errorf("dropped %v", drops(r))
				}
			})
			v.Move(mcdb.ChunkPos{-3, 0}, 8)
			state(true)
			waitTicks(t, s.d, 3)
			onRegion(s.d, func(r *world.Region) {
				if c.typ != entityname.Mooshroom && !o.m.Flag(protocol.EntityDataFlagSheared) {
					t.Error("the mob ticked and is not sheared")
				}
				cows := 0
				for _, e := range r.AppendEntities(nil) {
					if m, ok := e.Owner().(*Mob); ok && m.m.Type() == entityname.Cow {
						cows++
					}
				}
				if want := map[string]int{entityname.Mooshroom: 1}[c.typ]; cows != want {
					t.Errorf("%d cows, want %d", cows, want)
				}
				s.fire(r)
				if n := s.shears(r).Damage(); n != 3 {
					t.Errorf("the shears wore to %d on a sheared mob", n)
				}
			})
		})
	}
}
