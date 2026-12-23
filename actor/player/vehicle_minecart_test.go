package player

import (
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/actor/vehicle"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// cartWorld is a world with a straight run of rails along z at x=10, on a stone floor,
// out of reach of the test's player.
func cartWorld(t testing.TB, name string, states map[string]any) (*Player, *world.Dimension, int) {
	t.Helper()
	p, d := machineWorld(t)
	p.s.ruleSet.Load().TNTExplodes = true
	ticket := d.KeepLoaded(world.Radius(0, 0, 4), true)
	t.Cleanup(ticket.Release)
	// The chunks load in the background, and a test can only give up off the region.
	waitRegion(t, d, func(r *world.Region) bool {
		_, ok := r.Block(cube.Pos{10, 0, 15}, 0)
		return ok
	})
	var y int
	onRegion(d, func(r *world.Region) {
		y = surface(r, p.s.reg.Blocks.Air(), 10, 10)
		for z := 0; z < 16; z++ {
			setNamed(t, p, r, cube.Pos{10, y, z}, name, states)
		}
	})
	return p, d, y
}

// railStates is a rail along z.
func railStates(dir int32) map[string]any {
	return map[string]any{statename.RailDirection: dir}
}

func TestCartRollsAlongRailAndSlowsDown(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, blockname.Rail, railStates(0))
	m := p.s.SpawnMinecart(d, nameMinecart, mgl32.Vec3{10.5, float32(y) + 0.5, 5.5})
	onRegion(d, func(*world.Region) { m.SetVelocity(mgl32.Vec3{0, 0, 0.3}) })
	waitRegion(t, d, func(*world.Region) bool { return m.entity.Position()[2] > 7 })
	var far float32
	onRegion(d, func(*world.Region) {
		at := m.entity.Position()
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
	waitRegion(t, d, func(*world.Region) bool { return m.entity.Position()[2] > far })
}

func TestPoweredRailSpeedsUpAndBrakes(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, blockname.GoldenRail, map[string]any{statename.RailDirection: int32(0), statename.RailDataBit: uint8(1)})
	m := p.s.SpawnMinecart(d, nameMinecart, mgl32.Vec3{10.5, float32(y) + 0.5, 2.5})
	onRegion(d, func(*world.Region) { m.SetVelocity(mgl32.Vec3{0, 0, 0.1}) })
	waitRegion(t, d, func(*world.Region) bool { return m.Velocity()[2] > 0.3 })
	onRegion(d, func(r *world.Region) {
		for z := 0; z < 16; z++ {
			setNamed(t, p, r, cube.Pos{10, y, z}, blockname.GoldenRail, map[string]any{statename.RailDirection: int32(0), statename.RailDataBit: uint8(0)})
		}
	})
	waitRegion(t, d, func(*world.Region) bool { return m.Velocity().Len() == 0 })
}

func TestPoweredRailStartsCartAgainstBlock(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, blockname.GoldenRail, map[string]any{statename.RailDirection: int32(0), statename.RailDataBit: uint8(1)})
	onRegion(d, func(r *world.Region) { setNamed(t, p, r, cube.Pos{10, y, 4}, "minecraft:stone", nil) })
	m := p.s.SpawnMinecart(d, nameMinecart, mgl32.Vec3{10.5, float32(y) + 0.5, 5.5})
	waitRegion(t, d, func(*world.Region) bool { return m.Velocity()[2] > 0 && m.entity.Position()[2] > 6 })
}

func TestCartRollsDownSlope(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, blockname.Rail, railStates(0))
	onRegion(d, func(r *world.Region) {
		// Up to the south: the slope stands in the low block.
		setNamed(t, p, r, cube.Pos{10, y, 10}, blockname.Rail, railStates(5))
		setNamed(t, p, r, cube.Pos{10, y, 11}, "minecraft:stone", nil)
		setNamed(t, p, r, cube.Pos{10, y + 1, 11}, blockname.Rail, railStates(0))
	})
	m := p.s.SpawnMinecart(d, nameMinecart, mgl32.Vec3{10.5, float32(y) + 0.5, 10.75})
	waitRegion(t, d, func(*world.Region) bool { return m.entity.Position()[2] < 8 })
	onRegion(d, func(*world.Region) {
		if v := m.Velocity(); v[2] >= 0 {
			t.Errorf("speed %v", v)
		}
		if at := m.entity.Position(); at[1] >= float32(y)+1 {
			t.Errorf("still high: %v", at)
		}
	})
}

// hopperUnder puts a hopper on the rail's line with a rail above it.
func hopperUnder(t *testing.T, p *Player, d *world.Dimension, y int) (*Chest, cube.Pos) {
	t.Helper()
	at := cube.Pos{3, y, 8}
	var c *Chest
	onRegion(d, func(r *world.Region) {
		setNamed(t, p, r, at, "minecraft:hopper", nil)
		c = p.s.chestAt(r, at)
	})
	return c, at
}

func TestHopperTakesFromChestCartAbove(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, blockname.Rail, railStates(0))
	c, at := hopperUnder(t, p, d, y)
	onRegion(d, func(r *world.Region) { setNamed(t, p, r, at.Side(cube.FaceUp), blockname.Rail, railStates(0)) })
	m := p.s.SpawnMinecart(d, nameChestMinecart, mgl32.Vec3{3.5, float32(y) + 1.5, 8.5})
	onRegion(d, func(r *world.Region) {
		m.Chest().Inventory(r).SetItem(3, ItemStack{Name: "minecraft:emerald", Count: 2})
	})
	waitRegion(t, d, func(r *world.Region) bool {
		return c.Inventory(r).Item(0).Count == 2 && m.Chest().Inventory(r).Item(3).Empty()
	})
}

func TestHopperTakesFromMovingChestCart(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, blockname.Rail, railStates(0))
	c, at := hopperUnder(t, p, d, y)
	onRegion(d, func(r *world.Region) {
		for z := 2; z < 16; z++ {
			setNamed(t, p, r, cube.Pos{at[0], y + 1, z}, blockname.Rail, railStates(0))
			if z != at[2] {
				setNamed(t, p, r, cube.Pos{at[0], y, z}, "minecraft:stone", nil)
			}
		}
	})
	m := p.s.SpawnMinecart(d, nameChestMinecart, mgl32.Vec3{3.5, float32(y) + 1.5, 7})
	onRegion(d, func(r *world.Region) {
		m.Chest().Inventory(r).SetItem(0, ItemStack{Name: "minecraft:emerald", Count: 5})
		m.SetVelocity(mgl32.Vec3{0, 0, 0.1})
	})
	waitRegion(t, d, func(r *world.Region) bool { return c.Inventory(r).Item(0).Count > 0 })
}

func TestHopperDoesNotReachCartOnBlockAbove(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, blockname.Rail, railStates(0))
	c, at := hopperUnder(t, p, d, y)
	onRegion(d, func(r *world.Region) {
		setNamed(t, p, r, at.Side(cube.FaceUp), "minecraft:stone", nil)
		setNamed(t, p, r, cube.Pos{at[0], at[1] + 2, at[2]}, blockname.Rail, railStates(0))
	})
	m := p.s.SpawnMinecart(d, nameChestMinecart, mgl32.Vec3{3.5, float32(y) + 2.5, 8.5})
	onRegion(d, func(r *world.Region) {
		m.Chest().Inventory(r).SetItem(0, ItemStack{Name: "minecraft:emerald", Count: 2})
	})
	time.Sleep(500 * time.Millisecond)
	onRegion(d, func(r *world.Region) {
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
	p, d, y := cartWorld(t, blockname.Rail, railStates(0))
	at := cube.Pos{3, y + 1, 8}
	var c *Chest
	onRegion(d, func(r *world.Region) {
		setNamed(t, p, r, cube.Pos{3, y, 8}, blockname.Rail, railStates(0))
		setNamed(t, p, r, at, "minecraft:hopper", map[string]any{"facing_direction": int32(0)})
		c = p.s.chestAt(r, at)
		c.Inventory(r).SetItem(0, ItemStack{Name: "minecraft:emerald", Count: 1})
	})
	m := p.s.SpawnMinecart(d, nameChestMinecart, mgl32.Vec3{3.5, float32(y) + 0.5, 8.5})
	waitRegion(t, d, func(r *world.Region) bool {
		return m.Chest().Inventory(r).Item(0).Count == 1 && c.Inventory(r).Item(0).Empty()
	})
}

func TestHopperCartTakesFromChestAboveUntilStopped(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, blockname.ActivatorRail, map[string]any{statename.RailDirection: int32(0), statename.RailDataBit: uint8(0)})
	above := cube.Pos{3, y + 1, 8}
	var c *Chest
	onRegion(d, func(r *world.Region) {
		setNamed(t, p, r, cube.Pos{3, y, 8}, blockname.ActivatorRail, map[string]any{statename.RailDirection: int32(0), statename.RailDataBit: uint8(1)})
		setNamed(t, p, r, above, "minecraft:chest", nil)
		c = p.s.chestAt(r, above)
		c.Inventory(r).SetItem(0, ItemStack{Name: "minecraft:emerald", Count: 2})
	})
	m := p.s.SpawnMinecart(d, nameHopperMinecart, mgl32.Vec3{3.5, float32(y) + 0.5, 8.5})
	time.Sleep(400 * time.Millisecond)
	onRegion(d, func(r *world.Region) {
		if c.Inventory(r).Item(0).Count != 2 {
			t.Error("a stopped hopper cart took items")
		}
		setNamed(t, p, r, cube.Pos{3, y, 8}, blockname.ActivatorRail, map[string]any{statename.RailDirection: int32(0), statename.RailDataBit: uint8(0)})
	})
	waitRegion(t, d, func(r *world.Region) bool { return m.Chest().Inventory(r).Item(0).Count > 0 })
}

func TestTNTCartLightsOnPoweredActivatorRail(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, blockname.ActivatorRail, map[string]any{statename.RailDirection: int32(0), statename.RailDataBit: uint8(1)})
	m := p.s.SpawnMinecart(d, nameTNTMinecart, mgl32.Vec3{10.5, float32(y) + 0.5, 10.5})
	waitRegion(t, d, func(*world.Region) bool { return m.lit })
	onRegion(d, func(*world.Region) { m.fuse = 1 })
	waitRegion(t, d, func(*world.Region) bool { return m.gone })
}

// TestTNTCartLitByHand is what a click on a TNT cart does on BDS 1.26.70: flint and steel and a
// fire charge light it and stay as they are, a Fire Aspect sword does nothing.
func TestTNTCartLitByHand(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, blockname.Rail, railStates(0))
	for _, c := range []struct {
		held ItemStack
		lit  bool
	}{
		{ItemStack{Name: itemname.FlintAndSteel, Count: 1}, true},
		{ItemStack{Name: itemname.FireCharge, Count: 2}, true},
		{ItemStack{Name: itemname.IronSword, Count: 1}.WithEnchant(enchantFireAspect, 2), false},
	} {
		m := p.s.SpawnMinecart(d, nameTNTMinecart, mgl32.Vec3{10.5, float32(y) + 0.5, 10.5})
		waitRegion(t, d, func(*world.Region) bool { return m.entity != nil && m.entity.Region() != nil })
		onRegion(d, func(r *world.Region) {
			p.inventory.main[p.inventory.held] = c.held
			m.use(p)
			if got := p.inventory.Held(); m.lit != c.lit || got.Count != c.held.Count || got.Damage() != 0 {
				t.Errorf("%s: lit %v, left %d with damage %d", c.held.Name, m.lit, got.Count, got.Damage())
			}
			m.remove(r)
		})
	}
}

func TestActivatorRailThrowsOutRider(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, blockname.Rail, railStates(0))
	m := p.s.SpawnMinecart(d, nameMinecart, mgl32.Vec3{10.5, float32(y) + 0.5, 10.5})
	onRegion(d, func(*world.Region) {
		mount(m, p)
		if m.Rider() != p || p.vehicle != m {
			t.Fatal("did not mount")
		}
	})
	onRegion(d, func(r *world.Region) {
		setNamed(t, p, r, cube.Pos{10, y, 10}, blockname.ActivatorRail, map[string]any{statename.RailDirection: int32(0), statename.RailDataBit: uint8(1)})
	})
	waitRegion(t, d, func(*world.Region) bool { return m.Rider() == nil && p.vehicle == nil })
}

func TestCartBreaksAfterHitsAndDrops(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, blockname.Rail, railStates(0))
	m := p.s.SpawnMinecart(d, nameChestMinecart, mgl32.Vec3{10.5, float32(y) + 0.5, 10.5})
	onRegion(d, func(r *world.Region) {
		m.Chest().Inventory(r).SetItem(0, ItemStack{Name: "minecraft:emerald", Count: 2})
		for range 4 {
			if m.Hurt(r, 1, nil) {
				t.Error("broke too soon")
			}
		}
		if !m.Hurt(r, 1, nil) {
			t.Error("did not break on the fifth hit")
		}
	})
	waitRegion(t, d, func(r *world.Region) bool {
		var names []string
		var buf [16]*world.Entity
		for _, e := range r.AppendEntitiesIn(buf[:0], 8, 8, 13, 13) {
			if i, ok := e.Owner().(*ItemActor); ok {
				names = append(names, i.stack.Name)
			}
		}
		return len(names) == 2
	})
}

func TestCartSavesAndLoads(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, blockname.Rail, railStates(0))
	m := p.s.SpawnMinecart(d, nameHopperMinecart, mgl32.Vec3{10.5, float32(y) + 0.5, 10.5})
	onRegion(d, func(r *world.Region) {
		m.Chest().Inventory(r).SetItem(2, ItemStack{Name: "minecraft:emerald", Count: 3})
		saved, ok := m.saveEntity(m.entity)
		if !ok || saved.Data["identifier"] != nameHopperMinecart {
			t.Fatalf("saved %v", saved)
		}
		saved.ID = 77
		if !p.s.loadEntity(r, mcdb.ChunkPos{}, chunk.Entity{ID: saved.ID, Data: saved.Data}) {
			t.Fatal("did not load")
		}
		var buf [16]*world.Entity
		for _, e := range r.AppendEntitiesIn(buf[:0], 0, 0, 16, 16) {
			if b, ok := e.Owner().(*Minecart); ok && e.UniqueID() == 77 {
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
	p, d, y := cartWorld(t, blockname.Rail, railStates(1))
	at := cube.Pos{10, y, 15}
	onRegion(d, func(r *world.Region) {
		setNamed(t, p, r, cube.Pos{10, y, 14}, blockname.Rail, railStates(0))
		setNamed(t, p, r, at, "minecraft:dispenser", map[string]any{"facing_direction": int32(2)})
		p.s.chestAt(r, at).Inventory(r).SetItem(0, ItemStack{Name: nameMinecart, Count: 2})
		b, _ := r.Block(at, 0)
		p.s.Dispense(r, at, b)
		if n := p.s.chestAt(r, at).Inventory(r).Item(0).Count; n != 1 {
			t.Errorf("%d left", n)
		}
	})
	// The cart joins the region after this task.
	waitRegion(t, d, func(r *world.Region) bool {
		var buf [16]*world.Entity
		for _, e := range r.AppendEntitiesIn(buf[:0], 9, 12, 12, 16) {
			if _, ok := e.Owner().(*Minecart); ok {
				return true
			}
		}
		return false
	})
}

func TestRiderSitsInTheCartAndLandsBeside(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, blockname.Rail, railStates(0))
	m := p.s.SpawnMinecart(d, nameMinecart, mgl32.Vec3{10.5, float32(y) + 0.5, 8.5})
	onRegion(d, func(*world.Region) {
		mount(m, p)
		at := m.entity.Position()
		want := at.Add(mgl32.Vec3{0, posHeight + playerRidingOffset + cartSeatY, 0})
		if got := p.seatPosition(); !got.ApproxEqualThreshold(want, 1e-4) {
			t.Errorf("seat at %v, want %v", got, want)
		}
		letOff(m, p)
		if m.Rider() != nil || p.vehicle != nil || p.riding {
			t.Error("still riding")
		}
		got := p.entity.Position()
		if feet := got[1] - posHeight; feet < float32(y) || feet > float32(y)+0.01 {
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
	p, d, y := cartWorld(t, "minecraft:stone", nil)
	low := p.s.SpawnMinecart(d, nameMinecart, mgl32.Vec3{10.5, float32(y) + 1 + vehicle.CartOffset, 5.5})
	high := p.s.SpawnMinecart(d, nameMinecart, mgl32.Vec3{10.5, float32(y) + 4, 5.5})
	waitRegion(t, d, func(*world.Region) bool { return high.cart.OnGround && low.cart.OnGround })
	onRegion(d, func(*world.Region) {
		if got, want := high.entity.Position()[1]-low.entity.Position()[1], float32(vehicle.CartHeight); got < want-0.01 || got > want+0.01 {
			t.Errorf("upper cart %v above the lower, want %v (%v %v)", got, want, high.entity.Position(), low.entity.Position())
		}
	})
}

// TestCartChecksEntityChunks checks a cart asks for the world-wide check of every entity's
// chunk each tick it is on a rail or carries a rider, and not otherwise, as on BDS.
func TestCartChecksEntityChunks(t *testing.T) {
	t.Parallel()
	rising := func(d *world.Dimension) bool {
		var before uint64
		onRegion(d, func(*world.Region) { before = d.EntityChunkChecks() })
		for range 3 {
			onRegion(d, func(*world.Region) {})
		}
		var after uint64
		onRegion(d, func(*world.Region) { after = d.EntityChunkChecks() })
		return after > before
	}
	p, d, y := cartWorld(t, blockname.Rail, railStates(0))
	p.s.SpawnMinecart(d, nameMinecart, mgl32.Vec3{10.5, float32(y) + 0.5, 5.5})
	if !rising(d) {
		t.Error("a cart on a rail asked for no check")
	}
	p, d, y = cartWorld(t, blockname.Stone, nil)
	m := p.s.SpawnMinecart(d, nameMinecart, mgl32.Vec3{10.5, float32(y) + 1, 5.5})
	if rising(d) {
		t.Error("an empty cart off the rails asked for a check")
	}
	onRegion(d, func(*world.Region) { mount(m, p) })
	if !rising(d) {
		t.Error("a ridden cart asked for no check")
	}
}
