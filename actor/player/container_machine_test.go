package player

import (
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/block/attach"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// machineWorld is an apiWorld where blocks make their block entities.
func machineWorld(t testing.TB) (*Player, *world.Dimension) {
	t.Helper()
	return machineWorldOf(t, func(*Setup) {})
}

// machineWorldOf is machineWorld with the listeners register adds.
func machineWorldOf(t testing.TB, register func(*Setup)) (*Player, *world.Dimension) {
	t.Helper()
	p, d := apiWorld(t, register)
	var err error
	if p.s.attach, err = attach.New(p.s.reg.Blocks); err != nil {
		t.Fatal(err)
	}
	if p.s.furnaces, err = loadFurnaceFacts(); err != nil {
		t.Fatal(err)
	}
	d.SetBlockEntities(chestEntities{s: p.s})
	return p, d
}

// onRegion runs fn on the region owning chunk 0,0 and waits for it.
func onRegion(d *world.Dimension, fn func(r *world.Region)) {
	regiontest.Run(d, mcdb.ChunkPos{}, fn)
}

// freeze stops the world's ticks but for those a wait runs, so a test does its next step at the
// same tick however late the machine gives it its turn. Freeze before what must not go on
// unseen: a mob that walks off or burns in the sun, a shot in flight, an item on its way.
func freeze(d *world.Dimension) { d.Scheduler().Freeze() }

// waitRegion runs cond on the region owning chunk 0,0 in every one of its ticks until it holds,
// with the world sprinting (regiontest.Wait). cond may end the test (Fatal).
func waitRegion(t testing.TB, d *world.Dimension, cond func(r *world.Region) bool) {
	t.Helper()
	regiontest.Wait(t, d, mcdb.ChunkPos{}, cond)
}

// waitZone waits until the zone of v is loaded: an entity put in a chunk nothing holds yet goes
// with it as it unloads.
func waitZone(t *testing.T, v *world.Viewer) {
	t.Helper()
	select {
	case <-v.Ready():
	case <-time.After(2 * time.Minute):
		t.Fatal("zone never loaded")
	}
}

// setNamed places the block with these states.
func setNamed(t testing.TB, p *Player, r *world.Region, pos cube.Pos, name string, states map[string]any) {
	t.Helper()
	blocks := p.s.reg.Blocks
	id, ok := blocks.Block(name)
	if !ok {
		t.Fatalf("no block %s", name)
	}
	if states != nil {
		all := map[string]any{}
		for k, v := range blocks.States(id) {
			all[k] = v
		}
		for k, v := range states {
			all[k] = v
		}
		if id, ok = blocks.StateID(name, all); !ok {
			t.Fatalf("no state of %s: %v", name, states)
		}
	}
	if !r.SetBlock(pos, 0, id) {
		t.Fatalf("could not place %s", name)
	}
}

func TestHopperMovesChestToChest(t *testing.T) {
	t.Parallel()
	p, d := machineWorld(t)
	top, mid, low := cube.Pos{1, 70, 1}, cube.Pos{1, 69, 1}, cube.Pos{1, 68, 1}
	onRegion(d, func(r *world.Region) {
		setNamed(t, p, r, top, "minecraft:chest", nil)
		setNamed(t, p, r, mid, "minecraft:hopper", map[string]any{"facing_direction": int32(0)})
		setNamed(t, p, r, low, "minecraft:chest", nil)
		if !p.s.chestAt(r, top).Inventory(r).SetItem(3, ItemStack{Name: "minecraft:emerald", Count: 2}) {
			t.Fatal("no slot")
		}
	})
	waitRegion(t, d, func(r *world.Region) bool {
		c := p.s.chestAt(r, low)
		return c != nil && c.Inventory(r).Item(0).Count == 2 && p.s.chestAt(r, top).Inventory(r).Item(3).Empty()
	})
}

func TestHopperCollectsItemsAbove(t *testing.T) {
	t.Parallel()
	p, d := machineWorld(t)
	at := cube.Pos{1, 69, 1}
	var c *Chest
	onRegion(d, func(r *world.Region) {
		setNamed(t, p, r, at, "minecraft:hopper", nil)
		c = p.s.chestAt(r, at)
	})
	// One with a name tag, as -testcmds gives every dropped item, is still just an item.
	i := p.s.spawnItem(d, ItemStack{Name: "minecraft:emerald", Count: 3}, mgl32.Vec3{1.5, 70, 1.5}, mgl32.Vec3{}, 0, 0)
	onRegion(d, func(*world.Region) { i.SetView(func(*Player, *ItemView) {}) })
	waitRegion(t, d, func(r *world.Region) bool { return c.Inventory(r).Item(0).Count == 3 })
}

// An item on a slab or stair above a hopper is in reach of it.
func TestHopperCollectsOnPartBlockAbove(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"minecraft:smooth_stone_slab", "minecraft:oak_stairs"} {
		t.Run(name, func(t *testing.T) {
			p, d := machineWorld(t)
			at := cube.Pos{1, 69, 1}
			var c *Chest
			onRegion(d, func(r *world.Region) {
				setNamed(t, p, r, at, "minecraft:hopper", nil)
				setNamed(t, p, r, at.Side(cube.FaceUp), name, nil)
				c = p.s.chestAt(r, at)
			})
			// From above the box, over the low half of the stair: its default rises to the east.
			p.s.spawnItem(d, ItemStack{Name: "minecraft:emerald", Count: 2}, mgl32.Vec3{1.25, 71.4, 1.5}, mgl32.Vec3{}, 0, 0)
			waitRegion(t, d, func(r *world.Region) bool { return c.Inventory(r).Item(0).Count == 2 })
		})
	}
}

// An item resting on a full block above a hopper is just out of reach of it.
func TestHopperLeavesItemOnFullBlockAbove(t *testing.T) {
	t.Parallel()
	p, d := machineWorld(t)
	at := cube.Pos{1, 69, 1}
	var c *Chest
	onRegion(d, func(r *world.Region) {
		setNamed(t, p, r, at, "minecraft:hopper", nil)
		setNamed(t, p, r, at.Side(cube.FaceUp), "minecraft:stone", nil)
		c = p.s.chestAt(r, at)
	})
	i := p.s.spawnItem(d, ItemStack{Name: "minecraft:emerald", Count: 2}, mgl32.Vec3{1.5, 71.4, 1.5}, mgl32.Vec3{}, 0, 0)
	waitRegion(t, d, func(*world.Region) bool { return i.onGround })
	time.Sleep(300 * time.Millisecond)
	onRegion(d, func(r *world.Region) {
		if !c.Inventory(r).Item(0).Empty() {
			t.Error("the hopper took an item through a full block")
		}
	})
}

// An item whose center is in the next chunk stays out of a hopper at the chunk's edge, even
// while its box overlaps the hopper's, as BDS: only the hopper's own chunk is searched.
func TestHopperLeavesItemInNextChunk(t *testing.T) {
	t.Parallel()
	p, d := machineWorld(t)
	ticket := d.KeepLoaded(world.Chunks(mcdb.ChunkPos{1, 0}), true)
	t.Cleanup(ticket.Release)
	// The next chunk is in the hopper's region once it is loaded beside it.
	waitRegion(t, d, func(r *world.Region) bool { _, ok := r.Block(cube.Pos{16, 69, 1}, 0); return ok })
	at := cube.Pos{15, 69, 1}
	var c *Chest
	onRegion(d, func(r *world.Region) {
		setNamed(t, p, r, at, "minecraft:hopper", nil)
		setNamed(t, p, r, cube.Pos{16, 69, 1}, "minecraft:stone", nil)
		c = p.s.chestAt(r, at)
	})
	i := p.s.spawnItem(d, ItemStack{Name: "minecraft:emerald", Count: 2}, mgl32.Vec3{16.05, 70.3, 1.5}, mgl32.Vec3{}, 0, 0)
	waitRegion(t, d, func(*world.Region) bool { return i.onGround || i.taken })
	time.Sleep(300 * time.Millisecond)
	onRegion(d, func(r *world.Region) {
		if !c.Inventory(r).Item(0).Empty() {
			t.Error("the hopper took an item from the next chunk")
		}
	})
}

func TestHopperDoesNotCollectThroughContainer(t *testing.T) {
	if !containerBlock("minecraft:trapped_chest") || !containerBlock("minecraft:red_shulker_box") || !containerBlock("minecraft:oxidized_copper_chest") {
		t.Error("a container was not seen as one")
	}
	if containerBlock("minecraft:stone") || containerBlock("minecraft:crafting_table") {
		t.Error("a plain block was seen as a container")
	}
}

func TestHopperTurnedOffHolds(t *testing.T) {
	t.Parallel()
	p, d := machineWorld(t)
	mid, low := cube.Pos{1, 69, 1}, cube.Pos{1, 68, 1}
	onRegion(d, func(r *world.Region) {
		setNamed(t, p, r, mid, "minecraft:hopper", map[string]any{"facing_direction": int32(0), "toggle_bit": uint8(1)})
		setNamed(t, p, r, low, "minecraft:chest", nil)
		p.s.chestAt(r, mid).Inventory(r).SetItem(0, ItemStack{Name: "minecraft:emerald", Count: 1})
	})
	time.Sleep(600 * time.Millisecond)
	onRegion(d, func(r *world.Region) {
		if !p.s.chestAt(r, low).Inventory(r).Item(0).Empty() {
			t.Error("hopper with power moved an item")
		}
	})
}

func TestHopperSaves(t *testing.T) {
	t.Parallel()
	p, d := machineWorld(t)
	at := cube.Pos{1, 69, 1}
	onRegion(d, func(r *world.Region) {
		setNamed(t, p, r, at, "minecraft:hopper", nil)
		c := p.s.chestAt(r, at)
		c.Inventory(r).SetItem(4, ItemStack{Name: "minecraft:emerald", Count: 3})
		saved := c.SaveData(at)
		if saved["id"] != "Hopper" {
			t.Errorf("id %v", saved["id"])
		}
		be, ok := chestEntities{s: p.s}.Load(at, saved)
		if !ok {
			t.Fatal("did not load")
		}
		back, ok := be.(*Chest)
		if !ok || back.machine == nil || back.items[4].Count != 3 {
			t.Errorf("came back as %+v", be)
		}
		if n := back.Inventory(r).Size(); n != 5 {
			t.Errorf("size %d", n)
		}
	})
}

func TestDispenserThrowsOneItem(t *testing.T) {
	t.Parallel()
	p, d := machineWorld(t)
	at := cube.Pos{1, 69, 1}
	onRegion(d, func(r *world.Region) {
		setNamed(t, p, r, at, "minecraft:dispenser", map[string]any{"facing_direction": int32(5)})
		c := p.s.chestAt(r, at)
		c.Inventory(r).SetItem(2, ItemStack{Name: "minecraft:emerald", Count: 2})
		block, _ := r.Block(at, 0)
		p.s.Dispense(r, at, block)
		if n := c.Inventory(r).Item(2).Count; n != 1 {
			t.Errorf("%d left", n)
		}
	})
}

func TestDispenserPoursAndFillsBuckets(t *testing.T) {
	t.Parallel()
	p, d := machineWorld(t)
	at, front := cube.Pos{1, 69, 1}, cube.Pos{2, 69, 1}
	onRegion(d, func(r *world.Region) {
		setNamed(t, p, r, at, "minecraft:dispenser", map[string]any{"facing_direction": int32(5)})
		c := p.s.chestAt(r, at)
		c.Inventory(r).SetItem(0, ItemStack{Name: "minecraft:water_bucket", Count: 1})
		block, _ := r.Block(at, 0)
		p.s.Dispense(r, at, block)
		b, _ := r.Block(front, 0)
		if got := p.s.reg.Blocks.Name(b); got != "minecraft:water" {
			t.Errorf("front is %s", got)
		}
		if got := c.Inventory(r).Item(0); got.Name != itemname.Bucket || got.Count != 1 {
			t.Errorf("after pouring the dispenser holds %+v", got)
		}
		p.s.Dispense(r, at, block)
		b, _ = r.Block(front, 0)
		if got := p.s.reg.Blocks.Name(b); got == "minecraft:water" {
			t.Error("the empty bucket left the water")
		}
		if got := c.Inventory(r).Item(0); got.Name != "minecraft:water_bucket" || got.Count != 1 {
			t.Errorf("after filling the dispenser holds %+v", got)
		}
	})
}

// TestDispenserPlacesPowderSnow fires a powder snow bucket into air: the snow goes in front and
// an empty bucket stays; an empty bucket then takes the snow back.
func TestDispenserPlacesPowderSnow(t *testing.T) {
	t.Parallel()
	p, d := machineWorld(t)
	at, front := cube.Pos{1, 69, 1}, cube.Pos{2, 69, 1}
	onRegion(d, func(r *world.Region) {
		setNamed(t, p, r, at, "minecraft:dispenser", map[string]any{"facing_direction": int32(5)})
		c := p.s.chestAt(r, at)
		c.Inventory(r).SetItem(0, ItemStack{Name: itemname.PowderSnowBucket, Count: 1})
		block, _ := r.Block(at, 0)
		p.s.Dispense(r, at, block)
		b, _ := r.Block(front, 0)
		if got := p.s.reg.Blocks.Name(b); got != "minecraft:powder_snow" {
			t.Errorf("front is %s", got)
		}
		if got := c.Inventory(r).Item(0); got.Name != itemname.Bucket || got.Count != 1 {
			t.Errorf("after placing the dispenser holds %+v", got)
		}
		p.s.Dispense(r, at, block)
		if got := c.Inventory(r).Item(0); got.Name != itemname.PowderSnowBucket {
			t.Errorf("after taking the snow back the dispenser holds %+v", got)
		}
	})
}

func TestDispenserThrowsBucketItCannotPour(t *testing.T) {
	t.Parallel()
	p, d := machineWorld(t)
	at, front := cube.Pos{1, 69, 1}, cube.Pos{2, 69, 1}
	onRegion(d, func(r *world.Region) {
		setNamed(t, p, r, at, "minecraft:dispenser", map[string]any{"facing_direction": int32(5)})
		setNamed(t, p, r, front, "minecraft:stone", nil)
		c := p.s.chestAt(r, at)
		c.Inventory(r).SetItem(0, ItemStack{Name: "minecraft:water_bucket", Count: 1})
		block, _ := r.Block(at, 0)
		p.s.Dispense(r, at, block)
		if got := c.Inventory(r).Item(0); !got.Empty() {
			t.Errorf("the dispenser still holds %+v", got)
		}
		b, _ := r.Block(front, 0)
		if got := p.s.reg.Blocks.Name(b); got != "minecraft:stone" {
			t.Errorf("front is %s", got)
		}
	})
}

func TestDropperFillsContainerInFront(t *testing.T) {
	t.Parallel()
	p, d := machineWorld(t)
	at, front := cube.Pos{1, 69, 1}, cube.Pos{2, 69, 1}
	onRegion(d, func(r *world.Region) {
		setNamed(t, p, r, at, "minecraft:dropper", map[string]any{"facing_direction": int32(5)})
		setNamed(t, p, r, front, "minecraft:chest", nil)
		c := p.s.chestAt(r, at)
		c.Inventory(r).SetItem(0, ItemStack{Name: "minecraft:emerald", Count: 2})
		block, _ := r.Block(at, 0)
		p.s.Dispense(r, at, block)
		if n := p.s.chestAt(r, front).Inventory(r).Item(0).Count; n != 1 {
			t.Errorf("chest got %d", n)
		}
		if n := c.Inventory(r).Item(0).Count; n != 1 {
			t.Errorf("%d left", n)
		}
	})
}

// TestPowderSnowIntoBubbleColumn pours powder snow into a bubble column, from a dispenser and
// as a player's bucket places it: as in BDS the column stays on layer 0 and the snow takes
// the water's place in the second layer. A plain water source is replaced by the snow.
func TestPowderSnowIntoBubbleColumn(t *testing.T) {
	t.Parallel()
	p, d := machineWorld(t)
	at, front := cube.Pos{1, 69, 1}, cube.Pos{2, 69, 1}
	blocks := p.s.reg.Blocks
	name := func(r *world.Region, pos cube.Pos, layer uint8) string {
		b, _ := r.Block(pos, layer)
		return blocks.Name(b)
	}
	column := func(r *world.Region, pos cube.Pos) {
		water, _ := blocks.Block("minecraft:water")
		r.SetBlock(pos, 0, water)
		setNamed(t, p, r, pos, "minecraft:bubble_column", nil)
	}
	onRegion(d, func(r *world.Region) {
		setNamed(t, p, r, at, "minecraft:dispenser", map[string]any{"facing_direction": int32(5)})
		column(r, front)
		if got := name(r, front, 1); got != "minecraft:water" {
			t.Fatalf("column holds %s", got)
		}
		c := p.s.chestAt(r, at)
		c.Inventory(r).SetItem(0, ItemStack{Name: itemname.PowderSnowBucket, Count: 1})
		block, _ := r.Block(at, 0)
		p.s.Dispense(r, at, block)
		if a, b := name(r, front, 0), name(r, front, 1); a != "minecraft:bubble_column" || b != "minecraft:powder_snow" {
			t.Errorf("dispensed into a column: layers %s, %s", a, b)
		}

		snow, _ := blocks.Block("minecraft:powder_snow")
		cell := cube.Pos{4, 69, 4}
		column(r, cell)
		target, _ := r.Block(cell, 0)
		if !p.s.game.replaceable(p, r, cell, target, snow) || !p.s.placePowderSnow(r, cell, target, snow) {
			t.Fatal("a bucket may not pour powder snow into a column")
		}
		if a, b := name(r, cell, 0), name(r, cell, 1); a != "minecraft:bubble_column" || b != "minecraft:powder_snow" {
			t.Errorf("poured into a column: layers %s, %s", a, b)
		}

		water, _ := blocks.Block("minecraft:water")
		pool := cube.Pos{6, 69, 6}
		r.SetBlock(pool, 0, water)
		target, _ = r.Block(pool, 0)
		if !p.s.game.replaceable(p, r, pool, target, snow) || !p.s.placePowderSnow(r, pool, target, snow) {
			t.Fatal("a bucket may not pour powder snow into water")
		}
		if a, b := name(r, pool, 0), name(r, pool, 1); a != "minecraft:powder_snow" || b != "minecraft:air" {
			t.Errorf("poured into water: layers %s, %s", a, b)
		}
	})
}

// TestItemPushedOffStairStep checks an item dropped into the lower half of a stair, as a
// dispenser facing down drops it: BDS 1.26.70 moves it off the step onto the slab top,
// to the low side, instead of letting it fall through (measured on BDS).
func TestItemPushedOffStairStep(t *testing.T) {
	t.Parallel()
	p, d := machineWorld(t)
	at := cube.Pos{1, 69, 1}
	for _, c := range []struct {
		weirdo int32
		wantX  float32
	}{{1, 1.625}, {0, 1.375}} {
		onRegion(d, func(r *world.Region) {
			setNamed(t, p, r, at, "minecraft:stone_stairs", map[string]any{"weirdo_direction": c.weirdo, "upside_down_bit": uint8(0)})
			got, pushed := p.s.shapes().Depenetrate(r, mgl32.Vec3{1.5, 69.6, 1.5}, itemHalfSize)
			if !pushed[0] || !pushed[1] || abs32(got[0]-c.wantX) > 1e-4 || abs32(got[1]-69.625) > 1e-4 || got[2] != 1.5 {
				t.Errorf("weirdo %d: at %v, pushed %v", c.weirdo, got, pushed)
			}
		})
	}
}

// TestEntityBoxFollowsPose checks that plates and pistons see a player in its pose: a swimming player lies under what
// passes over it, a sneaking one is lower than one standing, and all touch the floor they are on.
func TestEntityBoxFollowsPose(t *testing.T) {
	t.Parallel()
	p, d, y := poolWorld(t)
	freeze(d)
	runIn(t, d, func(*world.Region) {
		p.entity = d.NewEntity(world.EntityConfig{UniqueID: 1 << 30, RuntimeID: 1 << 30, Pos: positionIn(cube.Pos{10, y, 10}), Owner: p})
		for flags, height := range map[uint8]float32{0: playerHeight, 1 << MoveSneaking: sneakHeight, 1 << MoveSwimming: lowHeight} {
			p.move.flags = flags
			for name, box := range map[string]func(*world.Entity) (lo, hi mgl32.Vec3, mob, ok bool){"plate": p.s.PlateBox, "piston": p.s.PistonBox} {
				lo, hi, _, ok := box(p.entity)
				if !ok || mgl32.Abs(lo[1]-float32(y)) > 1e-4 || mgl32.Abs(hi[1]-lo[1]-height) > 1e-4 {
					t.Errorf("%s, flags %b: %v to %v, want %v high", name, flags, lo, hi, height)
				}
			}
		}
	})
}
