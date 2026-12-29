package container_test

import (
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/game/container"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// oven is a furnace's block: it burns a coal for fuelTicks, makes iron of raw iron and notes
// what it is told.
type oven struct {
	container.Furnace
	reg    *registry.Registry
	slots  [container.FurnaceSize]item.Stack
	lit    []bool
	sounds []string
	shown  []container.FurnaceWindow
	// refuseBurn and refuseSmelt cancel those steps, keep leaves fuel and input in their slots.
	refuseBurn, refuseSmelt, keep bool
}

// fuelTicks is how long an oven's fuel burns.
const fuelTicks = 6

func (o *oven) Registry() *registry.Registry { return o.reg }
func (o *oven) Rand() *rand.Rand             { return rand.New(rand.NewPCG(1, 2)) } //nolint:gosec // a test
func (o *oven) Item(slot int) item.Stack     { return o.slots[slot] }
func (o *oven) SetItem(slot int, s item.Stack) {
	if s.Count == 0 {
		s = item.Stack{}
	}
	o.slots[slot] = s
}
func (o *oven) FuelTicks(fuel item.Stack) int32 {
	if fuel.Empty() {
		return 0
	}
	return fuelTicks
}
func (o *oven) ResultOf(in item.Stack) (item.Stack, bool) {
	return item.Stack{Name: itemname.IronIngot, Count: 1}, in.Name == itemname.RawIron || in.Name == blockname.WetSponge
}
func (o *oven) Burn(_ item.Stack, ticks int32) (int32, bool, bool) {
	return ticks, !o.keep, !o.refuseBurn
}
func (o *oven) Smelt(_, out item.Stack) (item.Stack, bool, bool) { return out, !o.keep, !o.refuseSmelt }
func (o *oven) SetLit(lit bool)                                  { o.lit = append(o.lit, lit) }
func (o *oven) PlaySound(name string)                            { o.sounds = append(o.sounds, name) }
func (*oven) Changed()                                           {}
func (o *oven) Show(_, now container.FurnaceWindow)              { o.shown = append(o.shown, now) }

// newOven is a furnace of a kind that takes three ticks for an item, holding the items.
func newOven(t *testing.T, kind container.Kind, in, fuel item.Stack) *oven {
	t.Helper()
	facts, err := container.LoadFurnaceFacts()
	if err != nil {
		t.Fatal(err)
	}
	k, ok := container.FurnaceKindOf(kind)
	if !ok {
		t.Fatalf("kind %d is no furnace", kind)
	}
	o := &oven{reg: regtest.Vanilla(t)}
	o.Furnace = container.NewFurnace(k, facts, o)
	o.slots[container.FurnaceInput], o.slots[container.FurnaceFuel] = in, fuel
	return o
}

// some is a stack of n of an item.
func some(name string, n uint8) item.Stack { return item.Stack{Name: name, Count: n} }

// same reports whether two stacks are as many of the same item.
func same(a, b item.Stack) bool { return a.Name == b.Name && a.Count == b.Count }

// BDS's burn times at a furnace's 200 ticks a cook, and a blast furnace burning twice as
// fast.
func TestFurnaceFuel(t *testing.T) {
	t.Parallel()
	f := newOven(t, container.KindFurnace, item.Stack{}, item.Stack{})
	for name, want := range map[string]int32{
		"minecraft:coal": 1600, "minecraft:charcoal": 1600, "minecraft:oak_planks": 300, "minecraft:oak_log": 300,
		"minecraft:stick": 100, "minecraft:coal_block": 16000, "minecraft:lava_bucket": 20000,
		"minecraft:crimson_planks": 0, "minecraft:stone": 0, "minecraft:bamboo": 50, "minecraft:blaze_rod": 2400,
	} {
		if got := f.VanillaFuel(some(name, 1)); got != want {
			t.Errorf("%s burns %d, want %d", name, got, want)
		}
	}
	if got := newOven(t, container.KindBlastFurnace, item.Stack{}, item.Stack{}).VanillaFuel(some(itemname.Coal, 1)); got != 800 {
		t.Errorf("coal in a blast furnace burns %d, want 800", got)
	}
}

// TestFurnaceTick follows a furnace from its first fuel until it is out.
func TestFurnaceTick(t *testing.T) {
	t.Parallel()
	f := newOven(t, container.KindFurnace, some(itemname.RawIron, 3), some(itemname.Coal, 1))
	f.SetCookTicks(3)
	for range 20 {
		f.Tick()
	}
	if f.slots[container.FurnaceInput].Count != 1 || !f.slots[container.FurnaceFuel].Empty() || !same(f.slots[container.FurnaceResult], some(itemname.IronIngot, 2)) {
		t.Errorf("one coal left %+v", f.slots)
	}
	if !slices.Equal(f.lit, []bool{true, false}) {
		t.Errorf("lit %v", f.lit)
	}
	if len(f.sounds) == 0 || f.sounds[0] != packet.SoundEventFurnaceUse {
		t.Errorf("sounds %v", f.sounds)
	}
	if last := f.shown[len(f.shown)-1]; f.Lit() || f.CookProgress() != 0 || last != f.Window() {
		t.Errorf("out: cook %d, window %v, shown %v", f.CookProgress(), f.Window(), last)
	}
}

// TestFurnaceRefused checks that a refused fuel stays and a refused smelt makes nothing, and that
// kept items are not used up.
func TestFurnaceRefused(t *testing.T) {
	t.Parallel()
	raw, coal := some(itemname.RawIron, 2), some(itemname.Coal, 2)
	for name, c := range map[string]struct {
		set    func(o *oven)
		slots  [container.FurnaceSize]item.Stack
		burned bool
	}{
		"burn":  {func(o *oven) { o.refuseBurn = true }, [...]item.Stack{raw, coal, {}}, false},
		"smelt": {func(o *oven) { o.refuseSmelt = true }, [...]item.Stack{raw, some(itemname.Coal, 1), {}}, true},
		"keep":  {func(o *oven) { o.keep = true }, [...]item.Stack{raw, coal, some(itemname.IronIngot, 1)}, true},
	} {
		f := newOven(t, container.KindFurnace, raw, coal)
		c.set(f)
		f.SetCookTicks(3)
		for range 3 {
			f.Tick()
		}
		if !slices.EqualFunc(f.slots[:], c.slots[:], same) || f.Lit() != c.burned {
			t.Errorf("%s: lit %v, slots %+v", name, f.Lit(), f.slots)
		}
	}
}

// TestFurnaceBuckets checks the bucket a lava bucket leaves and the one a wet sponge fills.
func TestFurnaceBuckets(t *testing.T) {
	t.Parallel()
	f := newOven(t, container.KindFurnace, some(blockname.WetSponge, 1), some(itemname.LavaBucket, 1))
	f.SetCookTicks(2)
	f.Tick()
	if got := f.slots[container.FurnaceFuel]; !same(got, some(itemname.Bucket, 1)) {
		t.Errorf("lava left %+v", got)
	}
	f.Tick()
	if got := f.slots[container.FurnaceFuel]; !same(got, some(itemname.WaterBucket, 1)) {
		t.Errorf("the sponge left %+v", got)
	}
}

// TestFurnaceSaved brings a burning furnace back from its fields, which leave the compound.
func TestFurnaceSaved(t *testing.T) {
	t.Parallel()
	f := newOven(t, container.KindSmoker, some(itemname.RawIron, 1), some(itemname.Coal, 1))
	f.SetBurnTime(50, 80)
	f.SetCookProgress(7)
	f.SetStoredExperience(1.5)
	saved := map[string]any{}
	f.Save(saved)
	back := newOven(t, container.KindSmoker, some(itemname.RawIron, 1), some(itemname.Coal, 1))
	back.Load(saved)
	if len(saved) != 0 {
		t.Errorf("fields left: %v", saved)
	}
	if back.Window() != f.Window() || back.StoredExperience() != 1.5 {
		t.Errorf("window %v, want %v; experience %v", back.Window(), f.Window(), back.StoredExperience())
	}
	back.Tick()
	if back.CookProgress() != 8 || !slices.Equal(back.lit, []bool{true}) {
		t.Errorf("first tick: cooked %d, lit %v", back.CookProgress(), back.lit)
	}
	old := map[string]any{"StoredXP": int16(250)}
	back.Load(old)
	if back.StoredExperience() != 2.5 {
		t.Errorf("old experience %v", back.StoredExperience())
	}
	if xp := back.TakeExperience(); xp != 2 && xp != 3 || back.StoredExperience() != 0 {
		t.Errorf("took %d, left %v", xp, back.StoredExperience())
	}
}

// TestFurnaceSlots checks which slots a window names and what machines may fill and empty.
func TestFurnaceSlots(t *testing.T) {
	t.Parallel()
	k, _ := container.FurnaceKindOf(container.KindSmoker)
	for _, c := range []struct {
		name, slot byte
		want       bool
	}{
		{protocol.ContainerSmokerIngredient, container.FurnaceInput, true},
		{protocol.ContainerFurnaceIngredient, container.FurnaceInput, false},
		{protocol.ContainerFurnaceFuel, container.FurnaceFuel, true},
		{protocol.ContainerFurnaceResult, container.FurnaceResult, true},
		{protocol.ContainerFurnaceResult, container.FurnaceInput, false},
	} {
		if got := k.HasSlot(c.name, c.slot); got != c.want {
			t.Errorf("container %d slot %d: %v", c.name, c.slot, got)
		}
	}
	if _, ok := container.FurnaceKindOf(container.KindChest); ok {
		t.Error("a chest is a furnace")
	}
	if container.FurnaceSlotFrom(true) != container.FurnaceInput || container.FurnaceSlotFrom(false) != container.FurnaceFuel {
		t.Error("a hopper fills the wrong slot")
	}
	bucket, coal := some(itemname.Bucket, 1), some(itemname.Coal, 1)
	if !container.FurnaceGives(container.FurnaceResult, coal) || !container.FurnaceGives(container.FurnaceFuel, bucket) ||
		container.FurnaceGives(container.FurnaceFuel, coal) || container.FurnaceGives(container.FurnaceInput, bucket) ||
		container.FurnaceGives(container.FurnaceResult, item.Stack{}) {
		t.Error("a hopper takes the wrong items")
	}
}

// TestAddOne checks what a slot takes one more of.
func TestAddOne(t *testing.T) {
	t.Parallel()
	coal := some(itemname.Coal, 5)
	for i, c := range []struct {
		cur  item.Stack
		want uint8
		ok   bool
	}{{item.Stack{}, 1, true}, {some(itemname.Coal, 7), 8, true}, {some(itemname.Coal, 64), 64, false}, {some(itemname.Bucket, 1), 1, false}} {
		if got, ok := container.AddOne(c.cur, coal, 64); got.Count != c.want || ok != c.ok {
			t.Errorf("case %d: %+v, %v", i, got, ok)
		}
	}
}

// TestFurnaceTickAllocs checks that a burning furnace makes no garbage.
func TestFurnaceTickAllocs(t *testing.T) {
	f := newOven(t, container.KindFurnace, some(itemname.RawIron, 64), item.Stack{})
	f.SetBurnTime(1<<30, 1<<30)
	f.shown, f.sounds = make([]container.FurnaceWindow, 0, 1<<12), make([]string, 0, 1<<12)
	if n := testing.AllocsPerRun(1000, f.Tick); n != 0 {
		t.Errorf("%v allocations a tick", n)
	}
}
