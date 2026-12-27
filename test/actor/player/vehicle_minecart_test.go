package player_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/actor/vehicle"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"
)

// rail is a rail in a direction: 0 along z, 1 along x, 5 up to the south.
func rail(dir int32) map[string]any {
	return map[string]any{statename.RailDirection: dir}
}

// poweredRail is a powered or activator rail along z, with power 1 or without 0.
func poweredRail(power uint8) map[string]any {
	return map[string]any{statename.RailDirection: int32(0), statename.RailDataBit: power}
}

func TestCartRollsAlongRailAndSlowsDown(t *testing.T) {
	t.Parallel()
	w, y := playertest.OpenLine(t, blockname.Rail, rail(0))
	m := w.Host.SpawnMinecart(w.Dim, entityname.Minecart, mgl32.Vec3{10.5, float32(y) + 0.5, 5.5})
	w.Run(func(*world.Region) { m.SetVelocity(mgl32.Vec3{0, 0, 0.3}) })
	w.Wait(t, func(*world.Region) bool { return m.Entity().Position()[2] > 7 })
	var far float32
	w.Run(func(*world.Region) {
		at := m.Entity().Position()
		far = at[2]
		if at[0] != 10.5 {
			t.Errorf("left the line: %v", at)
		}
		if at[1] < float32(y) || at[1] > float32(y)+1 {
			t.Errorf("not on the rail: %v, rail at %d", at, y)
		}
		if v := m.Velocity(); v[2] <= 0 || v[2] >= 0.3 {
			t.Errorf("speed %v", v)
		}
	})
	w.Wait(t, func(*world.Region) bool { return m.Entity().Position()[2] > far })
}

func TestPoweredRailSpeedsUpAndBrakes(t *testing.T) {
	t.Parallel()
	w, y := playertest.OpenLine(t, blockname.GoldenRail, poweredRail(1))
	m := w.Host.SpawnMinecart(w.Dim, entityname.Minecart, mgl32.Vec3{10.5, float32(y) + 0.5, 2.5})
	w.Run(func(*world.Region) { m.SetVelocity(mgl32.Vec3{0, 0, 0.1}) })
	w.Wait(t, func(*world.Region) bool { return m.Velocity()[2] > 0.3 })
	w.Run(func(r *world.Region) {
		for z := 0; z < 16; z++ {
			w.Set(t, r, cube.Pos{10, y, z}, blockname.GoldenRail, poweredRail(0))
		}
	})
	w.Wait(t, func(*world.Region) bool { return m.Velocity().Len() == 0 })
}

func TestPoweredRailStartsCartAgainstBlock(t *testing.T) {
	t.Parallel()
	w, y := playertest.OpenLine(t, blockname.GoldenRail, poweredRail(1))
	w.Run(func(r *world.Region) { w.Set(t, r, cube.Pos{10, y, 4}, blockname.Stone, nil) })
	m := w.Host.SpawnMinecart(w.Dim, entityname.Minecart, mgl32.Vec3{10.5, float32(y) + 0.5, 5.5})
	w.Wait(t, func(*world.Region) bool { return m.Velocity()[2] > 0 && m.Entity().Position()[2] > 6 })
}

func TestCartRollsDownSlope(t *testing.T) {
	t.Parallel()
	w, y := playertest.OpenLine(t, blockname.Rail, rail(0))
	w.Run(func(r *world.Region) {
		// Up to the south: the slope stands in the low block.
		w.Set(t, r, cube.Pos{10, y, 10}, blockname.Rail, rail(5))
		w.Set(t, r, cube.Pos{10, y, 11}, blockname.Stone, nil)
		w.Set(t, r, cube.Pos{10, y + 1, 11}, blockname.Rail, rail(0))
	})
	m := w.Host.SpawnMinecart(w.Dim, entityname.Minecart, mgl32.Vec3{10.5, float32(y) + 0.5, 10.75})
	w.Wait(t, func(*world.Region) bool { return m.Entity().Position()[2] < 8 })
	w.Run(func(*world.Region) {
		if v := m.Velocity(); v[2] >= 0 {
			t.Errorf("speed %v", v)
		}
		if at := m.Entity().Position(); at[1] >= float32(y)+1 {
			t.Errorf("still high: %v", at)
		}
	})
}

// hopperUnder puts a hopper on the rail's line with a rail above it.
func hopperUnder(t *testing.T, w *playertest.World, y int) (*player.Chest, cube.Pos) {
	t.Helper()
	at := cube.Pos{3, y, 8}
	var c *player.Chest
	w.Run(func(r *world.Region) {
		w.Set(t, r, at, blockname.Hopper, nil)
		c = w.Host.ChestAt(r, at)
	})
	return c, at
}

func TestHopperTakesFromChestCartAbove(t *testing.T) {
	t.Parallel()
	w, y := playertest.OpenLine(t, blockname.Rail, rail(0))
	c, at := hopperUnder(t, w, y)
	w.Run(func(r *world.Region) { w.Set(t, r, at.Side(cube.FaceUp), blockname.Rail, rail(0)) })
	m := w.Host.SpawnMinecart(w.Dim, entityname.ChestMinecart, mgl32.Vec3{3.5, float32(y) + 1.5, 8.5})
	w.Run(func(r *world.Region) {
		m.Chest().Inventory(r).SetItem(3, player.ItemStack{Name: itemname.Emerald, Count: 2})
	})
	w.Wait(t, func(r *world.Region) bool {
		return c.Inventory(r).Item(0).Count == 2 && m.Chest().Inventory(r).Item(3).Empty()
	})
}

func TestHopperTakesFromMovingChestCart(t *testing.T) {
	t.Parallel()
	w, y := playertest.OpenLine(t, blockname.Rail, rail(0))
	c, at := hopperUnder(t, w, y)
	w.Run(func(r *world.Region) {
		for z := 2; z < 16; z++ {
			w.Set(t, r, cube.Pos{at[0], y + 1, z}, blockname.Rail, rail(0))
			if z != at[2] {
				w.Set(t, r, cube.Pos{at[0], y, z}, blockname.Stone, nil)
			}
		}
	})
	m := w.Host.SpawnMinecart(w.Dim, entityname.ChestMinecart, mgl32.Vec3{3.5, float32(y) + 1.5, 7})
	w.Run(func(r *world.Region) {
		m.Chest().Inventory(r).SetItem(0, player.ItemStack{Name: itemname.Emerald, Count: 5})
		m.SetVelocity(mgl32.Vec3{0, 0, 0.1})
	})
	w.Wait(t, func(r *world.Region) bool { return c.Inventory(r).Item(0).Count > 0 })
}

func TestHopperDoesNotReachCartOnBlockAbove(t *testing.T) {
	t.Parallel()
	w, y := playertest.OpenLine(t, blockname.Rail, rail(0))
	c, at := hopperUnder(t, w, y)
	w.Run(func(r *world.Region) {
		w.Set(t, r, at.Side(cube.FaceUp), blockname.Stone, nil)
		w.Set(t, r, cube.Pos{at[0], at[1] + 2, at[2]}, blockname.Rail, rail(0))
	})
	m := w.Host.SpawnMinecart(w.Dim, entityname.ChestMinecart, mgl32.Vec3{3.5, float32(y) + 2.5, 8.5})
	w.Run(func(r *world.Region) {
		m.Chest().Inventory(r).SetItem(0, player.ItemStack{Name: itemname.Emerald, Count: 2})
	})
	w.WaitTicks(t, 10)
	w.Run(func(r *world.Region) {
		if !c.Inventory(r).Item(0).Empty() {
			t.Error("the hopper reached through a block")
		}
		if m.Chest().Inventory(r).Item(0).Count != 2 {
			t.Error("the cart lost its items")
		}
	})
}

func TestHopperFillsCartBelow(t *testing.T) {
	t.Parallel()
	w, y := playertest.OpenLine(t, blockname.Rail, rail(0))
	at := cube.Pos{3, y + 1, 8}
	var c *player.Chest
	w.Run(func(r *world.Region) {
		w.Set(t, r, cube.Pos{3, y, 8}, blockname.Rail, rail(0))
		w.Set(t, r, at, blockname.Hopper, map[string]any{statename.FacingDirection: int32(0)})
		c = w.Host.ChestAt(r, at)
		c.Inventory(r).SetItem(0, player.ItemStack{Name: itemname.Emerald, Count: 1})
	})
	m := w.Host.SpawnMinecart(w.Dim, entityname.ChestMinecart, mgl32.Vec3{3.5, float32(y) + 0.5, 8.5})
	w.Wait(t, func(r *world.Region) bool {
		return m.Chest().Inventory(r).Item(0).Count == 1 && c.Inventory(r).Item(0).Empty()
	})
}

func TestHopperCartTakesFromChestAboveUntilStopped(t *testing.T) {
	t.Parallel()
	w, y := playertest.OpenLine(t, blockname.ActivatorRail, poweredRail(0))
	above := cube.Pos{3, y + 1, 8}
	var c *player.Chest
	w.Run(func(r *world.Region) {
		w.Set(t, r, cube.Pos{3, y, 8}, blockname.ActivatorRail, poweredRail(1))
		w.Set(t, r, above, blockname.Chest, nil)
		c = w.Host.ChestAt(r, above)
		c.Inventory(r).SetItem(0, player.ItemStack{Name: itemname.Emerald, Count: 2})
	})
	m := w.Host.SpawnMinecart(w.Dim, entityname.HopperMinecart, mgl32.Vec3{3.5, float32(y) + 0.5, 8.5})
	w.WaitTicks(t, 8)
	w.Run(func(r *world.Region) {
		if c.Inventory(r).Item(0).Count != 2 {
			t.Error("a stopped hopper cart took items")
		}
		w.Set(t, r, cube.Pos{3, y, 8}, blockname.ActivatorRail, poweredRail(0))
	})
	w.Wait(t, func(r *world.Region) bool { return m.Chest().Inventory(r).Item(0).Count > 0 })
}

func TestTNTCartLightsOnPoweredActivatorRail(t *testing.T) {
	t.Parallel()
	w, y := playertest.OpenLine(t, blockname.ActivatorRail, poweredRail(1))
	m := w.Host.SpawnMinecart(w.Dim, entityname.TntMinecart, mgl32.Vec3{10.5, float32(y) + 0.5, 10.5})
	w.Wait(t, func(*world.Region) bool { return playertest.Minecart(m).Lit() })
	w.Run(func(*world.Region) { *playertest.Minecart(m).Fuse = 1 })
	w.Wait(t, func(*world.Region) bool { return playertest.Minecart(m).Gone() })
}

// TestTNTCartLitByHand is what a click on a TNT cart does on BDS 1.26.70: flint and steel and a
// fire charge light it and stay as they are, a Fire Aspect sword does nothing.
func TestTNTCartLitByHand(t *testing.T) {
	t.Parallel()
	w, y := playertest.OpenLine(t, blockname.Rail, rail(0))
	for _, c := range []struct {
		held player.ItemStack
		lit  bool
	}{
		{player.ItemStack{Name: itemname.FlintAndSteel, Count: 1}, true},
		{player.ItemStack{Name: itemname.FireCharge, Count: 2}, true},
		{player.ItemStack{Name: itemname.IronSword, Count: 1}.WithEnchant(player.EnchantFireAspect, 2), false},
	} {
		m := w.Host.SpawnMinecart(w.Dim, entityname.TntMinecart, mgl32.Vec3{10.5, float32(y) + 0.5, 10.5})
		w.Wait(t, func(*world.Region) bool { return m.Entity() != nil && m.Entity().Region() != nil })
		w.Run(func(r *world.Region) {
			w.Player.Inventory().SetItem(w.Player.HeldSlot(), c.held)
			playertest.Minecart(m).Use(w.Player)
			if got := w.Player.Held(); playertest.Minecart(m).Lit() != c.lit || got.Count != c.held.Count || got.Damage() != 0 {
				t.Errorf("%s: lit %v, left %d with damage %d", c.held.Name, playertest.Minecart(m).Lit(), got.Count, got.Damage())
			}
			playertest.Minecart(m).Remove(r)
		})
	}
}

func TestActivatorRailThrowsOutRider(t *testing.T) {
	t.Parallel()
	w, y := playertest.OpenLine(t, blockname.Rail, rail(0))
	m := w.Host.SpawnMinecart(w.Dim, entityname.Minecart, mgl32.Vec3{10.5, float32(y) + 0.5, 10.5})
	w.Run(func(*world.Region) {
		w.In.Mount(m)
		if m.Rider() != w.Player || w.In.Vehicle() != any(m) {
			t.Fatal("did not mount")
		}
	})
	w.Run(func(r *world.Region) {
		w.Set(t, r, cube.Pos{10, y, 10}, blockname.ActivatorRail, poweredRail(1))
	})
	w.Wait(t, func(*world.Region) bool { return m.Rider() == nil && w.In.Vehicle() == nil })
}

func TestCartBreaksAfterHitsAndDrops(t *testing.T) {
	t.Parallel()
	w, y := playertest.OpenLine(t, blockname.Rail, rail(0))
	m := w.Host.SpawnMinecart(w.Dim, entityname.ChestMinecart, mgl32.Vec3{10.5, float32(y) + 0.5, 10.5})
	w.Run(func(r *world.Region) {
		w.HostIn.Rules().DoEntityDrops = true
		m.Chest().Inventory(r).SetItem(0, player.ItemStack{Name: itemname.Emerald, Count: 2})
		for range 4 {
			if m.Hurt(r, 1, nil) {
				t.Error("broke too soon")
			}
		}
		if !m.Hurt(r, 1, nil) {
			t.Error("did not break on the fifth hit")
		}
	})
	w.Wait(t, func(r *world.Region) bool {
		var names []string
		var buf [16]*world.Entity
		for _, e := range r.AppendEntitiesIn(buf[:0], 8, 8, 13, 13) {
			if i, ok := e.Owner().(*player.ItemActor); ok {
				names = append(names, i.Stack().Name)
			}
		}
		return len(names) == 2
	})
}

func TestCartSavesAndLoads(t *testing.T) {
	t.Parallel()
	w, y := playertest.OpenLine(t, blockname.Rail, rail(0))
	m := w.Host.SpawnMinecart(w.Dim, entityname.HopperMinecart, mgl32.Vec3{10.5, float32(y) + 0.5, 10.5})
	w.Run(func(r *world.Region) {
		m.Chest().Inventory(r).SetItem(2, player.ItemStack{Name: itemname.Emerald, Count: 3})
		saved, ok := playertest.Minecart(m).Save()
		if !ok || saved.Data[nbtkey.Identifier] != entityname.HopperMinecart {
			t.Fatalf("saved %v", saved)
		}
		saved.ID = 77
		if !w.HostIn.LoadEntity(r, mcdb.ChunkPos{}, chunk.Entity{ID: saved.ID, Data: saved.Data}) {
			t.Fatal("did not load")
		}
		var buf [16]*world.Entity
		for _, e := range r.AppendEntitiesIn(buf[:0], 0, 0, 16, 16) {
			if b, ok := e.Owner().(*player.Minecart); ok && e.UniqueID() == 77 {
				if s := b.Chest().Inventory(r).Item(2); s.Count != 3 {
					t.Errorf("came back with %+v", s)
				}
				return
			}
		}
		t.Error("the loaded cart is not there")
	})
}

func TestDispenserPutsCartOnRail(t *testing.T) {
	t.Parallel()
	w, y := playertest.OpenLine(t, blockname.Rail, rail(1))
	at := cube.Pos{10, y, 15}
	w.Run(func(r *world.Region) {
		w.Set(t, r, cube.Pos{10, y, 14}, blockname.Rail, rail(0))
		w.Set(t, r, at, blockname.Dispenser, map[string]any{statename.FacingDirection: int32(2)})
		w.Host.ChestAt(r, at).Inventory(r).SetItem(0, player.ItemStack{Name: itemname.Minecart, Count: 2})
		b, _ := r.Block(at, 0)
		w.Host.Dispense(r, at, b)
		if n := w.Host.ChestAt(r, at).Inventory(r).Item(0).Count; n != 1 {
			t.Errorf("%d left", n)
		}
	})
	// The cart joins the region after this task.
	w.Wait(t, func(r *world.Region) bool {
		var buf [16]*world.Entity
		for _, e := range r.AppendEntitiesIn(buf[:0], 9, 12, 12, 16) {
			if _, ok := e.Owner().(*player.Minecart); ok {
				return true
			}
		}
		return false
	})
}

func TestRiderSitsInTheCartAndLandsBeside(t *testing.T) {
	t.Parallel()
	w, y := playertest.OpenLine(t, blockname.Rail, rail(0))
	m := w.Host.SpawnMinecart(w.Dim, entityname.Minecart, mgl32.Vec3{10.5, float32(y) + 0.5, 8.5})
	w.Run(func(*world.Region) {
		w.In.Mount(m)
		at := m.Entity().Position()
		want := at.Add(mgl32.Vec3{0, player.StandEyeHeight + player.PlayerRidingOffset + player.CartSeatY, 0})
		if got := w.In.SeatPosition(); !got.ApproxEqualThreshold(want, 1e-4) {
			t.Errorf("seat at %v, want %v", got, want)
		}
		w.In.LetOff(m)
		if m.Rider() != nil || w.In.Vehicle() != nil || w.In.Riding() {
			t.Error("still riding")
		}
		got := w.Player.Entity().Position()
		if feet := got[1] - player.StandEyeHeight; feet < float32(y) || feet > float32(y)+0.01 {
			t.Errorf("landed with feet at %v, floor at %d", feet, y)
		}
		if got[0] == at[0] && got[2] == at[2] {
			t.Errorf("landed in the cart at %v", got)
		}
	})
}

func TestCartLandsOnCart(t *testing.T) {
	t.Parallel()
	// Off rails: a rail under them would pull the upper cart down on to it.
	w, y := playertest.OpenLine(t, blockname.Stone, nil)
	low := w.Host.SpawnMinecart(w.Dim, entityname.Minecart, mgl32.Vec3{10.5, float32(y) + 1 + vehicle.CartOffset, 5.5})
	high := w.Host.SpawnMinecart(w.Dim, entityname.Minecart, mgl32.Vec3{10.5, float32(y) + 4, 5.5})
	w.Wait(t, func(*world.Region) bool {
		return playertest.Minecart(high).Cart.OnGround && playertest.Minecart(low).Cart.OnGround
	})
	w.Run(func(*world.Region) {
		if got, want := high.Entity().Position()[1]-low.Entity().Position()[1], float32(vehicle.CartHeight); got < want-0.01 || got > want+0.01 {
			t.Errorf("upper cart %v above the lower, want %v (%v %v)", got, want, high.Entity().Position(), low.Entity().Position())
		}
	})
}

// TestCartChecksEntityChunks checks a cart asks for the world-wide check of every entity's
// chunk each tick it is on a rail or carries a rider, and not otherwise, as on BDS.
func TestCartChecksEntityChunks(t *testing.T) {
	t.Parallel()
	rising := func(w *playertest.World) bool {
		var before uint64
		w.Run(func(*world.Region) { before = w.Dim.EntityChunkChecks() })
		for range 3 {
			w.Run(func(*world.Region) {})
		}
		var after uint64
		w.Run(func(*world.Region) { after = w.Dim.EntityChunkChecks() })
		return after > before
	}
	w, y := playertest.OpenLine(t, blockname.Rail, rail(0))
	w.Host.SpawnMinecart(w.Dim, entityname.Minecart, mgl32.Vec3{10.5, float32(y) + 0.5, 5.5})
	if !rising(w) {
		t.Error("a cart on a rail asked for no check")
	}
	w, y = playertest.OpenLine(t, blockname.Stone, nil)
	m := w.Host.SpawnMinecart(w.Dim, entityname.Minecart, mgl32.Vec3{10.5, float32(y) + 1, 5.5})
	if rising(w) {
		t.Error("an empty cart off the rails asked for a check")
	}
	w.Run(func(*world.Region) { w.In.Mount(m) })
	if !rising(w) {
		t.Error("a ridden cart asked for no check")
	}
}
