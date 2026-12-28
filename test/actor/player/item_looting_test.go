package player_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/enchantname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/game/loot"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
)

// killDrops kills n cows at once with held and averages the leather and beef they drop.
func killDrops(t *testing.T, w *playertest.World, held player.ItemStack, n int) (leather, beef float32) {
	t.Helper()
	p := w.Player
	cows := make([]*player.Mob, 0, n)
	w.Run(func(*world.Region) {
		p.Inventory().SetItem(p.HeldSlot(), held)
		for i := range n {
			if o, ok := w.Host.SpawnMobEvent(w.Dim, entityname.Cow, mgl32.Vec3{float32(1 + i%14), -1, float32(1 + i/14%3*4)}, 0, ""); ok {
				cows = append(cows, o)
			}
		}
	})
	w.WaitTicks(t, 2)
	w.Run(func(*world.Region) {
		for _, o := range cows {
			playertest.Mob(o).Brain.SetHealth(1)
			w.In.AttackMob(o)
		}
	})
	w.WaitTicks(t, 22)
	w.Run(func(r *world.Region) {
		for _, e := range r.AppendEntities(nil) {
			// An item that joined another keeps its count until it leaves on the next tick.
			if it, ok := e.Owner().(*player.ItemActor); ok && !e.Removed() {
				switch it.Stack().Name {
				case itemname.Leather:
					leather += float32(it.Stack().Count)
				case itemname.Beef, itemname.CookedBeef:
					beef += float32(it.Stack().Count)
				}
				e.Remove()
			}
		}
		inv := p.Inventory()
		for i, s := range inv.Items() {
			if i == p.HeldSlot() {
				continue
			}
			switch s.Name {
			case itemname.Leather:
				leather += float32(s.Count)
			case itemname.Beef, itemname.CookedBeef:
				beef += float32(s.Count)
			default:
				continue
			}
			inv.SetItem(i, player.ItemStack{})
		}
	})
	return leather / float32(n), beef / float32(n)
}

// TestLooting kills 240 cows with and without Looting III. A cow drops 0 to 2 leather and
// 1 to 3 beef (averages 1 and 2); Looting adds round(random 0..1 x level) of each, 1.5 on
// average at level III, but nothing to a cow whose leather came out as 0 (a third of them). The mean of so many is 0.08 off as a rule, of 40 it was 0.2, which
// went past the bounds of 0.45 in one run of 20.
func TestLooting(t *testing.T) {
	t.Parallel()
	w := playertest.OpenFloor(t)
	var err error
	if *w.HostIn.EntityLoot, err = loot.NewEntityTables(); err != nil {
		t.Fatal(err)
	}
	sword := player.ItemStack{Name: itemname.IronSword, Count: 1}
	const cows = 240
	l0, b0 := killDrops(t, w, sword, cows)
	l3, b3 := killDrops(t, w, sword.WithEnchant(w.EnchantID(t, enchantname.Looting), 3), cows)
	near := func(got, want float32) bool { return got > want-0.45 && got < want+0.45 }
	if !near(l0, 1) || !near(b0, 2) || !near(l3, 2) || !near(b3, 3.5) {
		t.Errorf("average drops: plain leather %.2f beef %.2f, Looting III leather %.2f beef %.2f", l0, b0, l3, b3)
	}
}

// TestPetKillLoots checks that blazes killed by a player's wolf leave rods and those killed by a wild wolf none.
func TestPetKillLoots(t *testing.T) {
	t.Parallel()
	w := playertest.OpenFloor(t)
	var err error
	if *w.HostIn.EntityLoot, err = loot.NewEntityTables(); err != nil {
		t.Fatal(err)
	}
	const blazes = 40
	for _, tame := range []bool{false, true} {
		w.Run(func(r *world.Region) {
			at := mgl32.Vec3{12, -1, 12}
			wolf, _ := w.Host.SpawnMob(r, entityname.Wolf, at, 0)
			killer := playertest.Mob(wolf).Brain
			if tame {
				killer.SetOwner(behavior.ID(*w.In.UniqueID))
			}
			for range blazes {
				o, _ := w.Host.SpawnMob(r, entityname.Blaze, at, 0)
				brain := playertest.Mob(o).Brain
				brain.SetHealth(1)
				wolf.Attack(killer, brain.ID())
			}
		})
		w.WaitTicks(t, 22)
		w.Run(func(r *world.Region) {
			rods := 0
			for _, e := range r.AppendEntities(nil) {
				if i, ok := e.Owner().(*player.ItemActor); ok {
					rods += int(i.Stack().Count)
					e.Remove()
				}
			}
			if (rods > 0) != tame {
				t.Errorf("tame %v: %d rods of %d blazes", tame, rods, blazes)
			}
		})
	}
}

// TestBabyLoot checks who leaves loot by age: a baby squid leaves no ink, a baby zombie its flesh.
func TestBabyLoot(t *testing.T) {
	t.Parallel()
	w := playertest.OpenFloor(t)
	var err error
	if *w.HostIn.EntityLoot, err = loot.NewEntityTables(); err != nil {
		t.Fatal(err)
	}
	const mobs = 20
	for _, c := range []struct {
		typ, event, item string
		drops            bool
	}{
		{entityname.Squid, "minecraft:entity_born", itemname.InkSac, false},
		{entityname.Squid, "minecraft:ageable_grow_up", itemname.InkSac, true},
		{entityname.Zombie, "minecraft:as_baby", itemname.RottenFlesh, true},
	} {
		var born []*player.Mob
		w.Run(func(*world.Region) {
			for i := range mobs {
				if o, ok := w.Host.SpawnMobEvent(w.Dim, c.typ, mgl32.Vec3{12, -1, float32(i%14 + 1)}, 0, c.event); ok {
					born = append(born, o)
				}
			}
		})
		w.WaitTicks(t, 2)
		w.Run(func(*world.Region) {
			for _, o := range born {
				playertest.Mob(o).Brain.SetHealth(1)
				w.In.AttackMob(o)
			}
		})
		w.WaitTicks(t, 2)
		w.Run(func(r *world.Region) {
			left := 0
			for _, e := range r.AppendEntities(nil) {
				if i, ok := e.Owner().(*player.ItemActor); ok {
					if i.Stack().Name == c.item {
						left++
					}
					e.Remove()
				}
			}
			if len(born) != mobs || (left > 0) != c.drops {
				t.Errorf("%s after %s: %d stacks of %s from %d", c.typ, c.event, left, c.item, len(born))
			}
		})
	}
}
