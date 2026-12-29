package player

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/helix-data/commandword"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/world"
)

// TestMatchesProperties holds one entity's properties, and an entity with none, against
// has_property, with BDS 1.26.70's answers.
func TestMatchesProperties(t *testing.T) {
	defs := []definition.Property{
		{Name: "t:b", Type: definition.PropertyBool}, {Name: "t:i", Type: definition.PropertyInt},
		{Name: "t:f", Type: definition.PropertyFloat}, {Name: "t:e", Type: definition.PropertyEnum},
	}
	values := []definition.Value{{Number: 1}, {Number: 3}, {Number: 1.5}, {String: "red", IsString: true}}
	number := func(name string, low, high float64) command.PropertyFilter {
		return command.PropertyFilter{Name: name, Test: command.PropertyNumber, Min: low, Max: high}
	}
	not := func(f command.PropertyFilter) command.PropertyFilter { f.Not = true; return f }
	fraction := func(f command.PropertyFilter) command.PropertyFilter { f.Fraction = true; return f }
	red := command.PropertyFilter{Name: "t:e", Test: command.PropertyText, Text: "red"}
	on := command.PropertyFilter{Name: "t:b", Test: command.PropertyBool, On: true}
	other := command.PropertyFilter{Name: "x:y", Test: command.PropertyBool, On: true}
	has := command.PropertyFilter{Name: "t:b", Test: command.PropertyExists}
	inf := math.Inf(1)
	for i, c := range []struct {
		f          command.PropertyFilter
		some, none bool // the entity with properties, and the one without
	}{
		{on, true, false}, {not(on), false, true}, {other, false, false}, {not(other), false, true},
		{number("t:b", 2, 3), true, false}, {number("t:b", -5, -1), false, false}, {number("t:b", 0, 1), true, false},
		{number("t:i", 1, 5), true, false}, {not(number("t:i", 4, inf)), true, true}, {number("t:i", -inf, 2), false, false},
		{fraction(number("t:i", 3, 3)), false, false}, {number("t:f", 1, 2), true, false}, {number("t:f", 1, 1), false, false},
		{fraction(number("t:f", 1.5, 1.5)), true, false}, {number("t:e", 1, 1), false, false}, {red, true, false}, {not(red), false, true},
		{has, true, false}, {not(has), false, true},
		{command.PropertyFilter{Name: "x:y", Test: command.PropertyExists, Not: true}, true, true},
		{command.PropertyFilter{Name: "t:b", Not: true}, false, false},
	} {
		if got := matchesProperties(defs, values, []command.PropertyFilter{c.f}); got != c.some {
			t.Errorf("%d %+v: %v, want %v", i, c.f, got, c.some)
		}
		if got := matchesProperties(nil, nil, []command.PropertyFilter{c.f}); got != c.none {
			t.Errorf("%d %+v without properties: %v, want %v", i, c.f, got, c.none)
		}
	}
	if matchesProperties(defs, values, []command.PropertyFilter{on, number("t:i", 4, 4)}) {
		t.Error("one filter of two is enough")
	}
}

// TestItemsSeen holds a player's items against hasitem, with BDS 1.26.70's answers.
func TestItemsSeen(t *testing.T) {
	const apple, stick = "minecraft:apple", "minecraft:stick"
	var inv playerItems
	inv.main[0], inv.main[8] = ItemStack{Name: apple, Count: 2}, ItemStack{Name: apple, Count: 1}
	inv.main[9], inv.main[35] = ItemStack{Name: stick, Count: 4}, ItemStack{Name: stick, Count: 1}
	inv.offhand[0] = ItemStack{Name: "minecraft:shield", Count: 1, Tag: map[string]any{"Damage": int32(20)}}
	inv.armor[0] = ItemStack{Name: "minecraft:iron_helmet", Count: 1}
	inv.ender[3] = ItemStack{Name: "minecraft:diamond", Count: 5}
	var seen itemsSeen
	seen.publish(&inv)
	span := func(low, high int32) command.Span { return command.Span{Min: low, Max: high, Set: true} }
	for i, c := range []struct {
		f    command.ItemFilter
		want bool
	}{
		{command.ItemFilter{Item: apple}, true},
		{command.ItemFilter{Item: apple, Quantity: span(3, 3)}, true},
		{command.ItemFilter{Item: apple, Quantity: span(5, 5)}, false},
		{command.ItemFilter{Item: apple, Quantity: command.Span{Min: 3, Max: 3, Not: true, Set: true}}, false},
		{command.ItemFilter{Item: apple, Location: "slot.hotbar", Slot: span(8, 8), Quantity: span(1, 1)}, true},
		{command.ItemFilter{Item: apple, Location: "slot.inventory"}, false},
		{command.ItemFilter{Item: apple, Location: "slot.weapon.mainhand", Quantity: span(2, 2)}, true},
		{command.ItemFilter{Item: stick, Location: "slot.inventory", Slot: span(0, 0), Quantity: span(4, 4)}, true},
		{command.ItemFilter{Item: stick, Location: "slot.inventory", Slot: span(9, 9)}, false},
		{command.ItemFilter{Item: stick, Location: "slot.inventory", Slot: span(26, 26)}, true},
		{command.ItemFilter{Item: "minecraft:shield"}, true},
		{command.ItemFilter{Item: "minecraft:shield", HasData: true, Data: 20}, true},
		{command.ItemFilter{Item: "minecraft:shield", HasData: true, Data: command.AnyData}, false},
		{command.ItemFilter{Item: apple, HasData: true, Data: command.AnyData}, true},
		{command.ItemFilter{Item: "minecraft:iron_helmet", Location: "slot.armor.head"}, true},
		{command.ItemFilter{Item: "minecraft:diamond"}, false},
		{command.ItemFilter{Item: "minecraft:diamond", Location: "slot.enderchest", Slot: span(3, 3)}, true},
		{command.ItemFilter{Item: "minecraft:diamond", Quantity: span(0, 0)}, true},
		{command.ItemFilter{Item: apple, Location: "slot.chest"}, false},
	} {
		if got := seen.holds([]command.ItemFilter{c.f}); got != c.want {
			t.Errorf("%d %+v: %v, want %v", i, c.f, got, c.want)
		}
	}
	inv.main[0] = ItemStack{}
	seen.publish(&inv)
	if !seen.holds([]command.ItemFilter{{Item: apple, Quantity: span(1, 1)}}) {
		t.Error("an emptied slot still counts")
	}
	filters := []command.ItemFilter{{Item: apple}, {Item: stick, Quantity: span(5, 5)}}
	if n := testing.AllocsPerRun(100, func() { seen.publish(&inv); _ = seen.holds(filters) }); n != 0 {
		t.Errorf("%v allocations", n)
	}
}

// TestInputLocksAllowed holds a player's input locks against haspermission.
func TestInputLocksAllowed(t *testing.T) {
	camera := command.PermissionFilter{Name: "camera"}
	movement := command.PermissionFilter{Name: "movement", Enabled: true}
	left := command.PermissionFilter{Name: "move_left", Enabled: true}
	for i, c := range []struct {
		locks   InputLock
		filters []command.PermissionFilter
		want    bool
	}{
		{0, []command.PermissionFilter{movement, left}, true},
		{0, []command.PermissionFilter{camera}, false},
		{LockCamera, []command.PermissionFilter{camera, movement}, true},
		{LockMovement, []command.PermissionFilter{movement}, false},
		{LockMovement, []command.PermissionFilter{left}, true},
		{0, []command.PermissionFilter{{Name: "fly", Enabled: true}}, false},
	} {
		if got := c.locks.allowed(c.filters); got != c.want {
			t.Errorf("%d: %v, want %v", i, got, c.want)
		}
	}
}

// TestHorseItems counts what a horse wears and an item in its hand, as BDS 1.26.70 does: the
// armour is in the body slot and in the container, and the hand counts only when asked for.
func TestHorseItems(t *testing.T) {
	t.Parallel()
	p, d := apiWorldOf(t, func(*Setup) {}, true)
	p.s.setUpMobs()
	p.flush = func() {}
	var o *Mob
	onRegion(d, func(*world.Region) {
		o, _ = p.s.SpawnMobEvent(d, "minecraft:horse", p.entity.Position().Add(mgl32.Vec3{3, 0, 0}), 0, "minecraft:on_tame")
	})
	if o == nil {
		t.Fatal("no horse")
	}
	const saddle, armour, stick = "minecraft:saddle", "minecraft:iron_horse_armor", "minecraft:stick"
	for _, location := range []string{commandword.SlotSaddle, commandword.SlotArmor} {
		if _, _, ok := containerPart(location, 2, 2, 0, false); ok {
			t.Errorf("a nautilus has a %s", location)
		}
	}
	waitRegion(t, d, func(*world.Region) bool { return len(o.m.Inventory()) > 1 })
	runIn(t, d, func(*world.Region) {
		o.m.SetInventorySlot(0, mobItem(ItemStack{Name: saddle, Count: 1}))
		o.m.SetInventorySlot(1, mobItem(ItemStack{Name: armour, Count: 1}))
		o.items.stacks[0] = ItemStack{Name: stick, Count: 4}
		for _, c := range []struct {
			item, location string
			slot, want     int32 // slot -1 is any
		}{
			{saddle, "", -1, 1}, {saddle, "slot.saddle", 0, 1}, {saddle, "slot.saddle", 1, 0}, {saddle, "slot.armor", -1, 0},
			{saddle, "slot.inventory", 0, 1}, {saddle, "slot.equippable", 0, 1}, {saddle, "slot.chest", -1, 0},
			{armour, "", -1, 2}, {armour, "slot.armor", 0, 1}, {armour, "slot.armor", 1, 0}, {armour, "slot.armor.body", 0, 1},
			{armour, "slot.inventory", 1, 1}, {armour, "slot.equippable", 1, 1}, {armour, "slot.armor.chest", -1, 0},
			{stick, "", -1, 0}, {stick, "slot.weapon.mainhand", -1, 4}, {stick, "slot.hotbar", -1, 0},
		} {
			f := command.ItemFilter{Item: c.item, Location: c.location, Slot: command.Span{Min: c.slot, Max: c.slot, Set: c.slot >= 0}}
			if got := (EntityTarget{e: o.entity}).count(&f); got != c.want {
				t.Errorf("%s in %q slot %d: %d, want %d", c.item, c.location, c.slot, got, c.want)
			}
		}
	})
}

// BenchmarkItemsSeen is what each tick of a player with a full inventory pays for hasitem.
func BenchmarkItemsSeen(b *testing.B) {
	var inv playerItems
	for i := range inv.main {
		inv.main[i] = ItemStack{Name: "minecraft:stick", Count: 1}
	}
	var seen itemsSeen
	b.ReportAllocs()
	for b.Loop() {
		seen.publish(&inv)
	}
}
