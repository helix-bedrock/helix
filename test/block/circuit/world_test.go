package circuit_test

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/block/attach"
	"github.com/helix-bedrock/helix/block/circuit"
	"github.com/helix-bedrock/helix/block/liquid"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/internal/testwait"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"
)

// surfaceY is the air just above the default flat world.
const surfaceY = -60

// testWorld is a flat world with circuits around chunk 0,0.
type testWorld struct {
	reg      *registry.Registry
	circuits *circuit.Ticker
	d        *world.Dimension
	// fell is every block the circuit broke.
	fell chan cube.Pos
	// leave is the viewer holding the zone, for tests that make it go.
	leave *world.Viewer
	// open makes the circuits and the dimension over the world's store, also once more after d
	// was closed, as a server that starts again.
	open func(t *testing.T)
}

// openWorld is the test world, keeping the blocks only an operator may break as a Helix
// server does by default.
func openWorld(t *testing.T) *testWorld {
	t.Helper()
	return openWorldKeeping(t, uint64(attach.OperatorOnly))
}

// openWorldKeeping is openWorld with kept as world.Config.Kept.
func openWorldKeeping(t *testing.T, kept uint64) *testWorld {
	t.Helper()
	reg := regtest.Vanilla(t)
	db, err := mcdb.Config{Blocks: reg.Blocks}.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	r, _ := mcdb.Overworld.Range()
	flat, err := world.ParseFlat("", reg.Blocks, reg.Biomes, r)
	if err != nil {
		t.Fatal(err)
	}
	attached, err := attach.New(reg.Blocks)
	if err != nil {
		t.Fatal(err)
	}
	w := &testWorld{reg: reg, fell: make(chan cube.Pos, 16)}
	fall := func(r *world.Region, pos cube.Pos, _ uint32) {
		r.SetBlock(pos, 0, reg.Blocks.Air())
		w.fell <- pos
	}
	w.open = func(t *testing.T) {
		t.Helper()
		circuits, err := circuit.NewTicker(reg, attached, fall, liquid.New(reg.Blocks))
		if err != nil {
			t.Fatal(err)
		}
		conf := world.DefaultConfig()
		conf.Store, conf.Blocks, conf.Biomes, conf.Generator = db, reg.Blocks, reg.Biomes, flat
		conf.Ticker, conf.Kept = circuits, kept
		d, err := world.New(conf)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = d.Close() })
		d.SetBlockEntities(circuits.Entities(nil))
		w.d, w.circuits = d, circuits
	}
	w.open(t)
	d := w.d
	v := d.AddViewer(func(packet.Packet) {}, func() {})
	t.Cleanup(v.Close)
	v.Move(mcdb.ChunkPos{}, 4)
	select {
	case <-v.Ready():
	case <-time.After(testwait.Limit):
		t.Fatal("zone never loaded")
	}
	w.leave = v
	return w
}

// run runs fn on the region owning chunk 0,0 and waits for it.
func (w *testWorld) run(fn func(r *world.Region)) {
	regiontest.Run(w.d, mcdb.ChunkPos{}, fn)
}

// pass lets n ticks of the region go by, however long they take: a fixed sleep is fewer ticks
// on a slow machine.
func (w *testWorld) pass(n int) {
	for range n {
		w.run(func(*world.Region) {})
	}
}

// wait looks at cond on the region in every tick until it holds, or fails the test, with the
// world sprinting (regiontest.Wait).
func (w *testWorld) wait(t *testing.T, cond func(r *world.Region) bool) {
	t.Helper()
	regiontest.Wait(t, w.d, mcdb.ChunkPos{}, cond)
}

// waitAfter is wait with act run in its first look: for what lasts a few ticks only, which may be
// over before a wait started after it looks.
func (w *testWorld) waitAfter(t *testing.T, act func(r *world.Region), cond func(r *world.Region) bool) {
	t.Helper()
	done := false
	w.wait(t, func(r *world.Region) bool {
		if !done {
			done = true
			act(r)
		}
		return cond(r)
	})
}

// state returns the default state of name with the changes.
func (w *testWorld) state(t *testing.T, name string, changes map[string]any) uint32 {
	t.Helper()
	id, ok := w.reg.Blocks.Block(name)
	if !ok {
		t.Fatalf("no block %s", name)
	}
	states := map[string]any{}
	for k, v := range w.reg.Blocks.States(id) {
		states[k] = v
	}
	for k, v := range changes {
		states[k] = v
	}
	id, ok = w.reg.Blocks.StateID(name, states)
	if !ok {
		t.Fatalf("no state of %s with %v", name, changes)
	}
	return id
}

// place sets a block as gameplay does.
func place(r *world.Region, pos cube.Pos, block uint32) {
	if r.SetBlock(pos, 0, block) {
		r.UpdateNeighbours(pos)
	}
}

func TestWireBreaksWithoutSupport(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	stone := w.state(t, "minecraft:stone", nil)
	wire := w.state(t, "minecraft:redstone_wire", nil)
	under := cube.Pos{1, surfaceY, 1}
	at := cube.Pos{1, surfaceY + 1, 1}
	w.run(func(r *world.Region) {
		place(r, under, stone)
		place(r, at, wire)
	})
	w.run(func(r *world.Region) { place(r, under, w.reg.Blocks.Air()) })
	select {
	case pos := <-w.fell:
		if pos != at {
			t.Fatalf("fell at %v, want %v", pos, at)
		}
	case <-time.After(testwait.Limit):
		t.Fatal("wire stayed with nothing under it")
	}
}

func TestWireConnects(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	stone := w.state(t, "minecraft:stone", nil)
	wire := w.state(t, "minecraft:redstone_wire", nil)
	at := cube.Pos{1, surfaceY, 1}
	east := cube.Pos{2, surfaceY, 1}
	stepBlock := cube.Pos{1, surfaceY, 2}
	stepWire := cube.Pos{1, surfaceY + 1, 2}
	w.run(func(r *world.Region) {
		place(r, at, wire)
		place(r, east, wire)
		place(r, stepBlock, stone)
		place(r, stepWire, wire)
	})
	side := func(r *world.Region, key string) any {
		b, _ := r.Block(at, 0)
		return w.reg.Blocks.States(b)[key]
	}
	w.wait(t, func(r *world.Region) bool {
		return side(r, "redstone_east") == "side" && side(r, "redstone_south") == "up"
	})
	// A conductor above cuts the wire going up.
	w.run(func(r *world.Region) { place(r, cube.Pos{1, surfaceY + 1, 1}, stone) })
	w.wait(t, func(r *world.Region) bool { return side(r, "redstone_south") == "none" })
}

func TestLampStaysLitThroughShortOff(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	block := w.state(t, "minecraft:redstone_block", nil)
	lamp := w.state(t, "minecraft:redstone_lamp", nil)
	at := cube.Pos{1, surfaceY, 1}
	source := cube.Pos{2, surfaceY, 1}
	lit := func(r *world.Region) bool {
		b, _ := r.Block(at, 0)
		return w.reg.Blocks.Name(b) == "minecraft:lit_redstone_lamp"
	}
	w.run(func(r *world.Region) {
		place(r, at, lamp)
		place(r, source, block)
	})
	w.wait(t, lit)
	w.run(func(r *world.Region) { place(r, source, w.reg.Blocks.Air()) })
	w.wait(t, func(r *world.Region) bool { return !lit(r) })
}

func TestComparatorKeepsSignal(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	block := w.state(t, "minecraft:redstone_block", nil)
	comp := w.state(t, "minecraft:unpowered_comparator", map[string]any{"minecraft:cardinal_direction": "north"})
	at := cube.Pos{1, surfaceY, 1}
	back := cube.Pos{1, surfaceY, 0}
	w.run(func(r *world.Region) {
		place(r, at, comp)
		place(r, back, block)
	})
	w.wait(t, func(r *world.Region) bool {
		b, _ := r.Block(at, 0)
		if w.reg.Blocks.Name(b) != "minecraft:powered_comparator" {
			return false
		}
		be, ok := r.BlockEntity(at)
		if !ok {
			return false
		}
		data := be.SaveData(at)
		return data[nbtkey.ID] == nbtkey.BlockEntityComparator && data["OutputSignal"] == int32(15)
	})
}

func TestContainerSum(t *testing.T) {
	cases := []struct {
		name  string
		count []int
		size  int
		want  int32
	}{
		{"empty", nil, 27, 0},
		{"one item", []int{1}, 27, 1},
		{"full", []int{64, 64, 64, 64, 64}, 5, 15},
		{"half a hopper", []int{64, 64, 32}, 5, 8},
	}
	for _, c := range cases {
		var sum circuit.ContainerSum
		for _, n := range c.count {
			sum.Add(n, 64)
		}
		if got := sum.Signal(c.size); got != c.want {
			t.Errorf("%s: signal %d, want %d", c.name, got, c.want)
		}
	}
}

func TestComparatorReadsBlocks(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	stone := w.state(t, "minecraft:stone", nil)
	composter := w.state(t, "minecraft:composter", map[string]any{"composter_fill_level": int32(5)})
	comp := w.state(t, "minecraft:unpowered_comparator", map[string]any{"minecraft:cardinal_direction": "north"})
	at := cube.Pos{1, surfaceY, 3}
	output := func(r *world.Region) any {
		be, ok := r.BlockEntity(at)
		if !ok {
			return nil
		}
		return be.SaveData(at)["OutputSignal"]
	}
	w.run(func(r *world.Region) {
		place(r, at, comp)
		place(r, cube.Pos{1, surfaceY, 2}, composter)
	})
	w.wait(t, func(r *world.Region) bool { return output(r) == int32(5) })
	// Through a solid block, one further on.
	w.run(func(r *world.Region) {
		place(r, cube.Pos{1, surfaceY, 2}, stone)
		place(r, cube.Pos{1, surfaceY, 1}, composter)
	})
	w.wait(t, func(r *world.Region) bool {
		b, _ := r.Block(at, 0)
		return w.reg.Blocks.Name(b) == "minecraft:powered_comparator" && output(r) == int32(5)
	})
	// Through a chain as well, but not through glass.
	for name, want := range map[string]int32{"minecraft:iron_chain": 5, "minecraft:glass": 0} {
		w.run(func(r *world.Region) { place(r, cube.Pos{1, surfaceY, 2}, w.state(t, name, nil)) })
		w.wait(t, func(r *world.Region) bool { return output(r) == want })
		w.pass(6)
		w.run(func(r *world.Region) {
			if got := output(r); got != want {
				t.Errorf("through %s the comparator reads %v, want %d", name, got, want)
			}
		})
	}
	// Nothing to read turns it off.
	w.run(func(r *world.Region) { place(r, cube.Pos{1, surfaceY, 1}, stone) })
	w.wait(t, func(r *world.Region) bool {
		b, _ := r.Block(at, 0)
		return w.reg.Blocks.Name(b) == "minecraft:unpowered_comparator" && output(r) == int32(0)
	})
}

func TestLampPowerCancelsOff(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	block := w.state(t, "minecraft:redstone_block", nil)
	lamp := w.state(t, "minecraft:lit_redstone_lamp", nil)
	at := cube.Pos{1, surfaceY, 1}
	w.run(func(r *world.Region) {
		place(r, at, lamp)
		r.ScheduleTick(at, lamp, 4, 0)
		place(r, cube.Pos{2, surfaceY, 1}, block)
	})
	w.wait(t, func(r *world.Region) bool { return !r.HasScheduledTick(at, lamp) })
	w.pass(6)
	w.run(func(r *world.Region) {
		if b, _ := r.Block(at, 0); w.reg.Blocks.Name(b) != "minecraft:lit_redstone_lamp" {
			t.Errorf("lamp with power went out: %s", w.reg.Blocks.Name(b))
		}
	})
}

// name is the block at pos's name.
func (w *testWorld) name(r *world.Region, pos cube.Pos) string {
	b, _ := r.Block(pos, 0)
	return w.reg.Blocks.Name(b)
}

func TestObserverPulses(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	at := cube.Pos{4, surfaceY, 4}
	front := cube.Pos{5, surfaceY, 4}
	lamp := cube.Pos{3, surfaceY, 4}
	observer := w.state(t, "minecraft:observer", map[string]any{"minecraft:facing_direction": "east"})
	var sawLit, sawPowered bool
	w.run(func(r *world.Region) {
		place(r, lamp, w.state(t, "minecraft:redstone_lamp", nil))
		place(r, at, observer)
	})
	w.wait(t, func(r *world.Region) bool {
		b, _ := r.Block(at, 0)
		return b == observer
	})
	w.waitAfter(t, func(r *world.Region) { place(r, front, w.state(t, "minecraft:stone", nil)) }, func(r *world.Region) bool {
		b, _ := r.Block(at, 0)
		powered, _ := w.reg.Blocks.States(b)["powered_bit"].(uint8)
		sawPowered = sawPowered || powered == 1
		sawLit = sawLit || w.name(r, lamp) == "minecraft:lit_redstone_lamp"
		return sawPowered && sawLit && powered == 0
	})
}

func TestObserverIgnoresItsBack(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	at := cube.Pos{4, surfaceY, 4}
	observer := w.state(t, "minecraft:observer", map[string]any{"minecraft:facing_direction": "east"})
	w.run(func(r *world.Region) {
		place(r, at, observer)
		place(r, cube.Pos{3, surfaceY, 4}, w.state(t, "minecraft:stone", nil))
	})
	for range 10 {
		w.run(func(r *world.Region) {
			if b, _ := r.Block(at, 0); b != observer {
				t.Error("an observer fired for its back")
			}
		})
		time.Sleep(world.TickDuration)
	}
}

func TestPlateGoesDownAndComesUp(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	at := cube.Pos{4, surfaceY, 4}
	on := atomic.Bool{}
	on.Store(true)
	w.circuits.SetEntityBox(func(e *world.Entity) (lo, hi mgl32.Vec3, mob, ok bool) {
		if !on.Load() {
			return lo, hi, false, false
		}
		return mgl32.Vec3{4.2, surfaceY, 4.2}, mgl32.Vec3{4.8, surfaceY + 2, 4.8}, true, true
	})
	id := w.d.AddEntity(world.EntityConfig{UniqueID: 900, RuntimeID: 900, Pos: mgl32.Vec3{4.5, surfaceY, 4.5}})
	t.Cleanup(id.Remove)
	lamp := cube.Pos{4, surfaceY - 1, 5}
	w.run(func(r *world.Region) {
		place(r, cube.Pos{4, surfaceY - 1, 4}, w.state(t, "minecraft:stone", nil))
		place(r, lamp, w.state(t, "minecraft:redstone_lamp", nil))
		place(r, at, w.state(t, "minecraft:stone_pressure_plate", nil))
	})
	w.wait(t, func(r *world.Region) bool {
		b, _ := r.Block(at, 0)
		return w.reg.Blocks.States(b)["redstone_signal"] == int32(1) && w.name(r, lamp) == "minecraft:lit_redstone_lamp"
	})
	on.Store(false)
	w.wait(t, func(r *world.Region) bool {
		b, _ := r.Block(at, 0)
		return w.reg.Blocks.States(b)["redstone_signal"] == int32(0)
	})
}

func TestNoteBlockTunes(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	at := cube.Pos{4, surfaceY, 4}
	block := w.state(t, "minecraft:noteblock", nil)
	w.run(func(r *world.Region) {
		place(r, at, block)
		for range 26 {
			if !w.circuits.UseBlock(r, at, block) {
				t.Error("a note block did not take a use")
			}
		}
		be, ok := r.BlockEntity(at)
		if !ok {
			t.Fatal("no block entity")
		}
		saved := be.SaveData(at)
		if saved[nbtkey.ID] != nbtkey.BlockEntityMusic || saved["note"] != uint8(1) {
			t.Errorf("saved %v, want Music at note 1 after 26 uses", saved)
		}
	})
}

func TestDaylightSensorSwaps(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	at := cube.Pos{4, surfaceY, 4}
	block := w.state(t, "minecraft:daylight_detector", nil)
	w.run(func(r *world.Region) {
		place(r, at, block)
		w.circuits.UseBlock(r, at, block)
		if got := w.name(r, at); got != "minecraft:daylight_detector_inverted" {
			t.Errorf("after use it is %s", got)
		}
	})
}

func TestWireJoinsObserverBack(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	wire := cube.Pos{4, surfaceY, 4}
	w.run(func(r *world.Region) {
		place(r, cube.Pos{5, surfaceY, 4}, w.state(t, "minecraft:observer", map[string]any{"minecraft:facing_direction": "east"}))
		place(r, wire, w.state(t, "minecraft:redstone_wire", nil))
	})
	// Joined on one side, wire runs straight through. Joined on none it would show all
	// four sides.
	w.wait(t, func(r *world.Region) bool {
		b, _ := r.Block(wire, 0)
		s := w.reg.Blocks.States(b)
		return s["redstone_east"] == "side" && s["redstone_north"] == "none"
	})
}

// tripwire builds hooks with wire between them along x, each hook held by stone, and
// returns the west hook, the east hook and the middle wire.
func (w *testWorld) tripwire(t *testing.T, r *world.Region) (west, east, mid cube.Pos) {
	t.Helper()
	y := surfaceY
	stone := w.state(t, "minecraft:stone", nil)
	place(r, cube.Pos{1, y, 4}, stone)
	place(r, cube.Pos{6, y, 4}, stone)
	west, east, mid = cube.Pos{2, y, 4}, cube.Pos{5, y, 4}, cube.Pos{3, y, 4}
	place(r, west, w.state(t, "minecraft:tripwire_hook", map[string]any{"direction": int32(3)}))
	place(r, east, w.state(t, "minecraft:tripwire_hook", map[string]any{"direction": int32(1)}))
	place(r, mid, w.state(t, "minecraft:trip_wire", nil))
	place(r, cube.Pos{4, y, 4}, w.state(t, "minecraft:trip_wire", nil))
	return west, east, mid
}

func TestTripwireAttachesAndFires(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	var west, east, mid cube.Pos
	w.run(func(r *world.Region) { west, east, mid = w.tripwire(t, r) })
	bit := func(r *world.Region, pos cube.Pos, key string) bool {
		b, _ := r.Block(pos, 0)
		v, _ := w.reg.Blocks.States(b)[key].(uint8)
		return v == 1
	}
	w.wait(t, func(r *world.Region) bool {
		return bit(r, west, "attached_bit") && bit(r, east, "attached_bit") && bit(r, mid, "attached_bit")
	})
	on := atomic.Bool{}
	on.Store(true)
	w.circuits.SetEntityBox(func(e *world.Entity) (lo, hi mgl32.Vec3, mob, ok bool) {
		if !on.Load() {
			return lo, hi, false, false
		}
		return mgl32.Vec3{3.2, surfaceY, 4.2}, mgl32.Vec3{3.8, surfaceY + 2, 4.8}, true, true
	})
	e := w.d.AddEntity(world.EntityConfig{UniqueID: 901, RuntimeID: 901, Pos: mgl32.Vec3{3.5, surfaceY, 4.5}})
	t.Cleanup(e.Remove)
	lamp := cube.Pos{2, surfaceY, 5}
	w.run(func(r *world.Region) { place(r, lamp, w.state(t, "minecraft:redstone_lamp", nil)) })
	w.wait(t, func(r *world.Region) bool {
		return bit(r, mid, "powered_bit") && bit(r, west, "powered_bit") && bit(r, east, "powered_bit") &&
			w.name(r, lamp) == "minecraft:lit_redstone_lamp"
	})
	on.Store(false)
	w.wait(t, func(r *world.Region) bool { return !bit(r, mid, "powered_bit") && !bit(r, west, "powered_bit") })
}

func TestTripwireCutWithoutShearsFires(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	var west, mid cube.Pos
	w.run(func(r *world.Region) { west, _, mid = w.tripwire(t, r) })
	w.run(func(r *world.Region) {
		b, _ := r.Block(mid, 0)
		w.circuits.DestroyBlock(r, mid, b, "minecraft:diamond_sword")
		h, _ := r.Block(west, 0)
		if v, _ := w.reg.Blocks.States(h)["powered_bit"].(uint8); v != 1 {
			t.Error("cutting a wire by hand should set it off")
		}
	})
}

func TestTrappedChestPowersWhileOpen(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	at := cube.Pos{4, surfaceY, 4}
	lamp := cube.Pos{5, surfaceY, 4}
	w.run(func(r *world.Region) {
		place(r, at, w.state(t, "minecraft:trapped_chest", nil))
		place(r, lamp, w.state(t, "minecraft:redstone_lamp", nil))
	})
	w.wait(t, func(r *world.Region) bool {
		_, ok := r.Block(lamp, 0)
		return ok
	})
	w.run(func(r *world.Region) { w.circuits.SetChestViewers(r, at, 1) })
	w.wait(t, func(r *world.Region) bool { return w.name(r, lamp) == "minecraft:lit_redstone_lamp" })
	w.run(func(r *world.Region) { w.circuits.SetChestViewers(r, at, 0) })
	w.wait(t, func(r *world.Region) bool { return w.name(r, lamp) == "minecraft:redstone_lamp" })
}

// TestOpenShulkerLetsWireStep puts a shulker box on the corner wire climbs past onto a
// stone block: shut, it cuts the step; open, the wire on the stone is powered, as in BDS.
func TestOpenShulkerLetsWireStep(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	low, box, high := cube.Pos{4, surfaceY, 4}, cube.Pos{4, surfaceY + 1, 4}, cube.Pos{5, surfaceY + 1, 4}
	wire := w.state(t, "minecraft:redstone_wire", nil)
	w.run(func(r *world.Region) {
		place(r, box, w.state(t, "minecraft:undyed_shulker_box", nil))
		place(r, cube.Pos{5, surfaceY, 4}, w.state(t, "minecraft:stone", nil))
		place(r, high, wire)
		place(r, low, wire)
		place(r, cube.Pos{3, surfaceY, 4}, wire)
		place(r, cube.Pos{2, surfaceY, 4}, w.state(t, "minecraft:redstone_torch", map[string]any{"torch_facing_direction": "top"}))
	})
	signal := func(r *world.Region, at cube.Pos) int32 {
		s, _ := w.states(r, at)["redstone_signal"].(int32)
		return s
	}
	w.wait(t, func(r *world.Region) bool { return signal(r, low) > 0 })
	w.run(func(r *world.Region) {
		if s := signal(r, high); s != 0 {
			t.Errorf("shut box: wire on the stone has %d, want 0", s)
		}
	})
	w.run(func(r *world.Region) { w.circuits.SetShulkerOpen(r, box, true) })
	w.wait(t, func(r *world.Region) bool { return signal(r, high) > 0 })
	w.run(func(r *world.Region) { w.circuits.SetShulkerOpen(r, box, false) })
	w.wait(t, func(r *world.Region) bool { return signal(r, high) == 0 })
}

func TestPowerLightsTNT(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	got := make(chan cube.Pos, 1)
	w.circuits.SetPowerTNT(func(r *world.Region, pos cube.Pos) {
		select {
		case got <- pos:
		default:
		}
	})
	at := cube.Pos{4, surfaceY, 4}
	w.run(func(r *world.Region) { place(r, at, w.state(t, "minecraft:tnt", nil)) })
	w.run(func(r *world.Region) { place(r, cube.Pos{5, surfaceY, 4}, w.state(t, "minecraft:redstone_block", nil)) })
	select {
	case pos := <-got:
		if pos != at {
			t.Errorf("lit %v", pos)
		}
	case <-time.After(testwait.Limit):
		t.Fatal("power did not reach the TNT")
	}
}

// TestObserverSeesWaterFlow is BDS: water spreading into the block an observer looks at
// changes that block's state, so it fires like any other change.
func TestObserverSeesWaterFlow(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	at := cube.Pos{4, surfaceY, 4}
	observer := w.state(t, "minecraft:observer", map[string]any{"minecraft:facing_direction": "east"})
	w.run(func(r *world.Region) { place(r, at, observer) })
	w.wait(t, func(r *world.Region) bool {
		b, _ := r.Block(at, 0)
		return b == observer
	})
	water := w.state(t, "minecraft:water", nil)
	w.waitAfter(t, func(r *world.Region) {
		source := cube.Pos{6, surfaceY, 4}
		place(r, source, water)
		r.ScheduleTick(source, water, 1, 0)
	}, func(r *world.Region) bool {
		b, _ := r.Block(at, 0)
		powered, _ := w.reg.Blocks.States(b)["powered_bit"].(uint8)
		return powered == 1
	})
}

// TestJukeboxGivesPower is a jukebox's producer turned on by what it plays.
func TestJukeboxGivesPower(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	at := cube.Pos{4, surfaceY, 4}
	lamp := cube.Pos{5, surfaceY, 4}
	w.run(func(r *world.Region) {
		place(r, at, w.state(t, "minecraft:jukebox", nil))
		place(r, lamp, w.state(t, "minecraft:redstone_lamp", nil))
	})
	w.wait(t, func(r *world.Region) bool {
		w.circuits.SetJukeboxPower(r, at, 15)
		return w.name(r, lamp) == "minecraft:lit_redstone_lamp"
	})
}

// A hit powers what touches the target, then stops after its wait. Other blocks are not
// targets.
func TestHitTargetPowersThenStops(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	at, lamp := cube.Pos{4, surfaceY, 4}, cube.Pos{4, surfaceY, 5}
	w.run(func(r *world.Region) {
		place(r, at, w.state(t, "minecraft:target", nil))
		place(r, lamp, w.state(t, "minecraft:redstone_lamp", nil))
		if w.circuits.HitTarget(r, lamp, mgl32.Vec3{4.5, surfaceY + 1, 5.5}, false) != 0 {
			t.Error("a lamp took a hit as a target")
		}
	})
	w.waitAfter(t, func(r *world.Region) {
		if w.circuits.HitTarget(r, at, mgl32.Vec3{4.5, surfaceY + 1, 4.5}, false) == 0 {
			t.Error("the target took no hit")
		}
	}, func(r *world.Region) bool { return w.name(r, lamp) == "minecraft:lit_redstone_lamp" })
	w.wait(t, func(r *world.Region) bool { return w.name(r, lamp) == "minecraft:redstone_lamp" })
}
