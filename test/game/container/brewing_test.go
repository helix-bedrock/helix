package container_test

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/game/container"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

const (
	// kettleBrews is how many brews a kettle's fuel gives.
	kettleBrews = 2
	// kettleTicks is how long a kettle's brew takes.
	kettleTicks = 5
	// awkward is the aux value of the potion a kettle brews.
	awkward = 4
)

// kettle is a brewing stand's block: nether wart makes an awkward potion of a plain one. It
// notes what it is told.
type kettle struct {
	container.BrewingStand
	slots  [container.BrewSize]item.Stack
	sounds []string
	shown  []container.BrewingWindow
	made   int
	// refuse cancels a brew, keep leaves the ingredient in its slot.
	refuse, keep bool
}

func (k *kettle) Item(slot int) item.Stack { return k.slots[slot] }
func (k *kettle) SetItem(slot int, s item.Stack) {
	if s.Count == 0 {
		s = item.Stack{}
	}
	k.slots[slot] = s
}
func (k *kettle) SetMade(slot int, s item.Stack)      { k.made++; k.SetItem(slot, s) }
func (*kettle) IsIngredient(s item.Stack) bool        { return s.Name == blockname.NetherWart }
func (*kettle) FuelBrews(fuel item.Stack) int32       { return kettleBrews * int32(min(fuel.Count, 1)) }
func (k *kettle) PlaySound(name string)               { k.sounds = append(k.sounds, name) }
func (*kettle) ShowBottles()                          {}
func (*kettle) Changed()                              {}
func (k *kettle) Show(_, now container.BrewingWindow) { k.shown = append(k.shown, now) }
func (*kettle) ResultOf(_, bottle item.Stack) (item.Stack, bool) {
	return item.Stack{Name: itemname.Potion, Meta: awkward, Count: 1}, bottle.Name == itemname.Potion && bottle.Meta == 0
}
func (k *kettle) Brew(_ item.Stack, results [container.BrewBottles]item.Stack) ([container.BrewBottles]item.Stack, bool, bool) {
	return results, !k.keep, !k.refuse
}

// newKettle is a stand with two nether warts, one fuel and a plain potion in the first bottle slot.
func newKettle() *kettle {
	k := &kettle{}
	k.BrewingStand = container.NewBrewingStand(k)
	k.SetBrewTicks(kettleTicks)
	k.slots[container.BrewIngredient] = item.Stack{Name: blockname.NetherWart, Count: 2}
	k.slots[container.BrewFuel] = item.Stack{Name: itemname.BlazePowder, Count: 1}
	k.slots[container.BrewBottleA] = item.Stack{Name: itemname.Potion, Count: 1}
	return k
}

// run ticks the stand until a brew that started at once is done.
func (k *kettle) run() {
	for range kettleTicks + 1 {
		k.Tick()
	}
}

// TestBrew checks what one brew uses and makes, and that a refused one uses nothing.
func TestBrew(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name         string
		refuse, keep bool
		meta         int16
		warts        uint8
		fuel         int32
	}{
		{name: "brewed", meta: awkward, warts: 1, fuel: kettleBrews - 1},
		{name: "ingredient kept", keep: true, meta: awkward, warts: 2, fuel: kettleBrews - 1},
		{name: "refused", refuse: true, warts: 2, fuel: kettleBrews},
	} {
		k := newKettle()
		k.refuse, k.keep = c.refuse, c.keep
		k.run()
		bottle := k.slots[container.BrewBottleA]
		left, total := k.Fuel()
		if bottle.Meta != c.meta || k.slots[container.BrewIngredient].Count != c.warts || left != c.fuel || total != kettleBrews || !k.slots[container.BrewFuel].Empty() {
			t.Errorf("%s: bottle %+v, slots %+v, fuel %d of %d", c.name, bottle, k.slots, left, total)
		}
		_, marked := bottle.Tag[container.JustBrewedTag]
		brewed := !c.refuse
		if marked != brewed || (k.made == 1) != brewed || (len(k.sounds) == 1) != brewed {
			t.Errorf("%s: marked %v, %d made, sounds %v", c.name, marked, k.made, k.sounds)
		}
		if brewed && k.sounds[0] != packet.SoundEventPotionBrewed {
			t.Errorf("%s: sound %q", c.name, k.sounds[0])
		}
	}
}

// TestBrewStops checks that a brew stops when its ingredient goes, and is not carried on with.
func TestBrewStops(t *testing.T) {
	t.Parallel()
	k := newKettle()
	k.Tick()
	if k.BrewTime() != kettleTicks {
		t.Fatalf("brew time %d after the first tick", k.BrewTime())
	}
	k.slots[container.BrewIngredient] = item.Stack{}
	k.Tick()
	if k.BrewTime() != 0 || k.slots[container.BrewBottleA].Meta != 0 {
		t.Errorf("brew time %d, bottle %+v", k.BrewTime(), k.slots[container.BrewBottleA])
	}
}

// TestBrewingSaved checks that a stand goes on after a save and a load, and takes its fields
// out of what it read.
func TestBrewingSaved(t *testing.T) {
	t.Parallel()
	k := newKettle()
	k.Tick()
	saved := map[string]any{}
	k.Save(saved)
	again := newKettle()
	again.slots = k.slots
	again.Load(saved)
	left, total := again.Fuel()
	if again.BrewTime() != kettleTicks || left != kettleBrews || total != kettleBrews || len(saved) != 0 {
		t.Fatalf("brew time %d, fuel %d of %d, left over %v", again.BrewTime(), left, total, saved)
	}
	again.run()
	if again.slots[container.BrewBottleA].Meta != awkward {
		t.Errorf("the brew did not go on: %+v", again.slots)
	}
}

// TestBrewingWindow checks that the brew time shown is scaled to the client's own and that only
// what changed is sent.
func TestBrewingWindow(t *testing.T) {
	t.Parallel()
	k := newKettle()
	k.Tick()
	k.Tick()
	want := []container.BrewingWindow{
		{container.BrewTicks, kettleBrews, kettleBrews},
		{container.BrewTicks * (kettleTicks - 1) / kettleTicks, kettleBrews, kettleBrews},
	}
	if len(k.shown) != len(want) || k.shown[0] != want[0] || k.shown[1] != want[1] {
		t.Fatalf("shown %v, want %v", k.shown, want)
	}
	sent := map[int32]int32{}
	k.Window().Since(k.shown[0], func(key, value int32) { sent[key] = value })
	if len(sent) != 1 || sent[packet.ContainerDataBrewingStandBrewTime] != want[1][0] {
		t.Errorf("sent %v", sent)
	}
}

// TestBrewingSlots checks where hoppers put items and which slots the window has.
func TestBrewingSlots(t *testing.T) {
	t.Parallel()
	reg := regtest.Vanilla(t)
	k := newKettle()
	for _, c := range []struct {
		name        string
		above       bool
		first, last int
		ok          bool
	}{
		{blockname.NetherWart, true, container.BrewIngredient, container.BrewIngredient, true},
		{itemname.Potion, true, container.BrewIngredient, container.BrewIngredient, false},
		{itemname.GlassBottle, false, container.BrewBottleA, container.BrewBottleC, true},
		{itemname.BlazePowder, false, container.BrewFuel, container.BrewFuel, true},
	} {
		first, last, limit, ok := k.SlotsFor(reg, item.Stack{Name: c.name, Count: 1}, c.above)
		if ok != c.ok || ok && (first != c.first || last != c.last || (limit == 1) != (first == container.BrewBottleA)) {
			t.Errorf("%s from above %v: slots %d to %d of %d, %v", c.name, c.above, first, last, limit, ok)
		}
	}
	if !container.BrewingHasSlot(protocol.ContainerBrewingStandResult, container.BrewBottleC) || container.BrewingHasSlot(protocol.ContainerBrewingStandFuel, container.BrewIngredient) {
		t.Error("the window's slots are wrong")
	}
}

// TestWithBottles checks the block's bits: only a difference makes new states.
func TestWithBottles(t *testing.T) {
	t.Parallel()
	states := map[string]any{statename.BrewingStandSlotABit: uint8(1), statename.BrewingStandSlotBBit: uint8(0), statename.BrewingStandSlotCBit: uint8(0)}
	if next := container.WithBottles(states, [container.BrewBottles]bool{true}); next != nil {
		t.Errorf("same bottles made %v", next)
	}
	next := container.WithBottles(states, [container.BrewBottles]bool{false, true})
	if next[statename.BrewingStandSlotABit] != uint8(0) || next[statename.BrewingStandSlotBBit] != uint8(1) || states[statename.BrewingStandSlotABit] != uint8(1) {
		t.Errorf("states %v, before %v", next, states)
	}
}
