package container

import (
	"maps"

	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/game/crafting"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/internal/nbtnum"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// Brewing stands, from BDS 1.26.60: blaze powder gives 20 brews, a brew takes 400 ticks and stops
// when the ingredient changes or nothing can be brewed, and each bottle with a mix for the
// ingredient becomes its result. The recipes are BDS's own, from the CraftingData packet
// ([crafting.Table.Brew]).

// The slots of a brewing stand.
const (
	// BrewIngredient holds what is brewed into the bottles.
	BrewIngredient = 0
	// BrewBottleA is the first of the slots that hold a bottle each.
	BrewBottleA = 1
	// BrewBottleC is the last of them.
	BrewBottleC = 3
	// BrewFuel holds the blaze powder.
	BrewFuel = 4
	// BrewSize is how many slots a brewing stand has.
	BrewSize = 5
	// BrewBottles is how many of them hold bottles.
	BrewBottles = BrewBottleC - BrewBottleA + 1
)

// Brewing rules from BDS 1.26.60.
const (
	// BrewTicks is how long one brew takes.
	BrewTicks = 400
	// blazePowderBrews is how many brews one blaze powder gives.
	blazePowderBrews = 20
	// brewTimeTag is the saved field of the ticks a brew has left, a short like the others.
	brewTimeTag = "CookTime"
	// brewFuelTag is the saved field of the brews left of the burning fuel.
	brewFuelTag = "FuelAmount"
	// brewTotalTag is the saved field of the brews that fuel gave.
	brewTotalTag = "FuelTotal"
	// JustBrewedTag marks a potion a stand made. It stays on the item.
	JustBrewedTag = "wasJustBrewed"
)

// bottleStates are the block states that show a bottle in each bottle slot.
var bottleStates = [BrewBottles]string{statename.BrewingStandSlotABit, statename.BrewingStandSlotBBit, statename.BrewingStandSlotCBit}

// BrewingBlock is the block a [BrewingStand] is part of: its slots, the rules for its items and
// what the world and the players see of it.
type BrewingBlock interface {
	// Item is what a slot holds.
	Item(slot int) item.Stack
	// SetItem changes a slot for everyone looking.
	SetItem(slot int, s item.Stack)
	// SetMade puts a new item in a slot, with an identity of its own.
	SetMade(slot int, s item.Stack)
	// IsIngredient reports whether an item may be brewed into bottles.
	IsIngredient(s item.Stack) bool
	// FuelBrews is how many brews one fuel item gives, 0 for no fuel.
	FuelBrews(fuel item.Stack) int32
	// ResultOf is what a bottle becomes with an ingredient, false for nothing.
	ResultOf(ingredient, bottle item.Stack) (item.Stack, bool)
	// Brew is told a brew is done. It says what the bottles become (an empty one stays as it is)
	// and whether the ingredient is used up; false brews nothing.
	Brew(ingredient item.Stack, results [BrewBottles]item.Stack) (made [BrewBottles]item.Stack, consume, ok bool)
	// PlaySound plays a sound at the block.
	PlaySound(name string)
	// ShowBottles has the block show which bottle slots hold something.
	ShowBottles()
	// Changed is told something the stand saves changed.
	Changed()
	// Show tells everyone with it open what the window shows now, was being what they know.
	Show(was, now BrewingWindow)
}

// BrewingStand is the state and the rules of a brewing stand: its fuel and how far the brew is.
// Runs: owner of its block.
type BrewingStand struct {
	// block is the block it is part of.
	block BrewingBlock
	// brewTime counts down from the brew's ticks while brewing.
	brewTime int32
	// fuel is how many brews are left of the blaze powder burning, fuelTotal how many it gave.
	fuel, fuelTotal int32
	// ingredient is the item brewing started with: another one stops it.
	ingredient string
	// ticks replaces [BrewTicks] when not zero; not saved.
	ticks int32
	// shown is what the windows were last told.
	shown BrewingWindow
}

// NewBrewingStand returns the brewing stand of a block that was just set.
func NewBrewingStand(block BrewingBlock) BrewingStand { return BrewingStand{block: block} }

// BrewTime returns how many ticks the brew has left, 0 when not brewing.
func (b *BrewingStand) BrewTime() int32 { return b.brewTime }

// SetBrewTime sets how many ticks the brew has left.
func (b *BrewingStand) SetBrewTime(ticks int32) {
	b.brewTime = max(ticks, 0)
	b.block.Changed()
}

// Fuel returns how many brews are left of the burning fuel, and how many it gave.
func (b *BrewingStand) Fuel() (left, total int32) { return b.fuel, b.fuelTotal }

// SetFuel sets how many brews are left of the burning fuel, and how many it gave, which
// the window's bar is drawn from.
func (b *BrewingStand) SetFuel(left, total int32) {
	b.fuel, b.fuelTotal = max(left, 0), max(total, left, 0)
	b.block.Changed()
}

// BrewTicks returns how long one brew takes: 400 ticks unless set.
func (b *BrewingStand) BrewTicks() int32 {
	if b.ticks > 0 {
		return b.ticks
	}
	return BrewTicks
}

// SetBrewTicks makes this stand take ticks for a brew; 0 goes back to 400. The window's
// bubbles are scaled to match. It is kept only while the chunk is loaded.
func (b *BrewingStand) SetBrewTicks(ticks int32) { b.ticks = max(ticks, 0) }

// Load takes the stand's own fields out of a saved compound. Its slots must be loaded before.
func (b *BrewingStand) Load(saved map[string]any) {
	t, _ := saved[brewTimeTag].(int16)
	f, _ := saved[brewFuelTag].(int16)
	total, _ := saved[brewTotalTag].(int16)
	b.brewTime, b.fuel, b.fuelTotal = int32(t), int32(f), int32(total)
	b.ingredient = b.block.Item(BrewIngredient).Name
	for _, k := range [...]string{brewTimeTag, brewFuelTag, brewTotalTag} {
		delete(saved, k)
	}
}

// Save writes its fields as BDS does: three shorts.
func (b *BrewingStand) Save(m map[string]any) {
	m[brewTimeTag] = int16(min(b.brewTime, 0x7FFF))   //nolint:gosec // clamped
	m[brewFuelTag] = int16(min(b.fuel, 0x7FFF))       //nolint:gosec // clamped
	m[brewTotalTag] = int16(min(b.fuelTotal, 0x7FFF)) //nolint:gosec // clamped
}

// canBrew is BDS's check before brewing: an ingredient, fuel left, and a bottle with a mix for it.
func (b *BrewingStand) canBrew() bool {
	in := b.block.Item(BrewIngredient)
	if in.Empty() || b.fuel <= 0 || !b.block.IsIngredient(in) {
		return false
	}
	for i := BrewBottleA; i <= BrewBottleC; i++ {
		if _, ok := b.block.ResultOf(in, b.block.Item(i)); ok {
			return true
		}
	}
	return false
}

// Tick is BDS's brewing stand tick: with no fuel left a fuel item is used, a brew
// starts when one can, counts down while the ingredient stays, and at the end the bottles
// are brewed, one fuel is used and the brewed sound plays. The block shows which bottle slots
// hold something.
func (b *BrewingStand) Tick() {
	changed := false
	if fuel := b.block.Item(BrewFuel); b.fuel == 0 && !fuel.Empty() {
		if n := b.block.FuelBrews(fuel); n > 0 {
			b.fuel, b.fuelTotal = n, n
			fuel.Count--
			b.block.SetItem(BrewFuel, fuel)
			changed = true
		}
	}
	can := b.canBrew()
	switch {
	case b.brewTime <= 0:
		if can {
			b.brewTime, b.ingredient = b.BrewTicks(), b.block.Item(BrewIngredient).Name
			changed = true
		}
	default:
		b.brewTime--
		switch {
		case b.brewTime == 0 && can:
			b.brew()
			changed = true
		case b.brewTime == 0, !can, b.block.Item(BrewIngredient).Name != b.ingredient:
			b.brewTime = 0
			changed = true
		}
	}
	if changed {
		b.block.Changed()
	}
	b.block.ShowBottles()
	if now := b.Window(); now != b.shown {
		b.block.Show(b.shown, now)
		b.shown = now
	}
}

// brew makes each bottle with a mix its result, then uses one ingredient. One fuel goes and the
// brewed sound plays.
func (b *BrewingStand) brew() {
	in := b.block.Item(BrewIngredient)
	var results [BrewBottles]item.Stack
	for i := range results {
		bottle := b.block.Item(BrewBottleA + i)
		if out, ok := b.block.ResultOf(in, bottle); ok && (out.Name != bottle.Name || out.Meta != bottle.Meta) {
			results[i] = out
		}
	}
	results, consume, ok := b.block.Brew(in, results)
	if !ok {
		return
	}
	for i, out := range results {
		if !out.Empty() {
			out = out.WithTag(JustBrewedTag, nbtnum.Bool(true))
			out.Count = 1
			b.block.SetMade(BrewBottleA+i, out)
		}
	}
	if consume {
		in.Count--
		b.block.SetItem(BrewIngredient, in)
	}
	b.fuel--
	b.block.PlaySound(packet.SoundEventPotionBrewed)
}

// SlotsFor is BDS's rule for where a hopper or dropper puts an item: from above into the
// ingredient slot if it is an ingredient; from any other side into a bottle slot if it is a
// potion or glass bottle, else the fuel slot if it is fuel. It gives the first and last slot
// to try and the most each may hold, false for an item it does not take.
func (b *BrewingStand) SlotsFor(reg *registry.Registry, s item.Stack, above bool) (first, last int, limit uint8, ok bool) {
	switch {
	case above:
		return BrewIngredient, BrewIngredient, s.MaxStack(reg), b.block.IsIngredient(s)
	case isPotion(s) || s.Name == itemname.GlassBottle:
		return BrewBottleA, BrewBottleC, 1, true
	}
	return BrewFuel, BrewFuel, s.MaxStack(reg), b.block.FuelBrews(s) > 0
}

// BrewingWindow is what a brewing stand's window shows: the brew time scaled to [BrewTicks],
// which the client counts from, then the brews left of the fuel and how many it gave.
type BrewingWindow [3]int32

// brewingWindowKeys are the keys BDS's brewing stand window reads its values by.
var brewingWindowKeys = [len(BrewingWindow{})]int32{packet.ContainerDataBrewingStandBrewTime, packet.ContainerDataBrewingStandFuelAmount, packet.ContainerDataBrewingStandFuelTotal}

// Window returns what the window shows now.
func (b *BrewingStand) Window() BrewingWindow {
	t := b.brewTime
	if ticks := b.BrewTicks(); ticks != BrewTicks {
		t = int32(int64(t) * BrewTicks / int64(ticks))
	}
	return BrewingWindow{t, b.fuel, b.fuelTotal}
}

// All calls send with every value and its key, for a player who just opened the window.
func (w BrewingWindow) All(send func(key, value int32)) {
	sendAllData(brewingWindowKeys[:], w[:], send)
}

// Since calls send with the values that are not as in was, each with its key.
func (w BrewingWindow) Since(was BrewingWindow, send func(key, value int32)) {
	sendNewData(brewingWindowKeys[:], was[:], w[:], send)
}

// BrewingHasSlot reports whether a stack request's container and slot are a slot of a brewing
// stand's window.
func BrewingHasSlot(container, slot byte) bool {
	switch container {
	case protocol.ContainerBrewingStandInput:
		return slot == BrewIngredient
	case protocol.ContainerBrewingStandResult:
		return slot >= BrewBottleA && slot <= BrewBottleC
	case protocol.ContainerBrewingStandFuel:
		return slot == BrewFuel
	}
	return false
}

// WithBottles returns a brewing stand's block states with its bottle slots shown as filled says,
// nil when states show them already. It leaves states as they are.
func WithBottles(states map[string]any, filled [BrewBottles]bool) map[string]any {
	same := true
	for i, name := range bottleStates {
		if v, _ := states[name].(uint8); v != nbtnum.Bool(filled[i]) {
			same = false
		}
	}
	if same {
		return nil
	}
	next := maps.Clone(states)
	if next == nil {
		next = make(map[string]any, len(bottleStates))
	}
	for i, name := range bottleStates {
		next[name] = nbtnum.Bool(filled[i])
	}
	return next
}

// VanillaBrewFuel is BDS's fuel: blaze powder gives 20 brews.
func VanillaBrewFuel(fuel item.Stack) int32 {
	if fuel.Name == itemname.BlazePowder {
		return blazePowderBrews
	}
	return 0
}

// VanillaBrewResult is what a bottle becomes with an ingredient by the table's recipes, false
// for nothing.
func VanillaBrewResult(reg *registry.Registry, table *crafting.Table, ingredient, bottle item.Stack) (item.Stack, bool) {
	if ingredient.Empty() || bottle.Empty() {
		return item.Stack{}, false
	}
	in, ok1 := brewItem(reg, bottle)
	reagent, ok2 := brewItem(reg, ingredient)
	if !ok1 || !ok2 {
		return item.Stack{}, false
	}
	out, ok := table.Brew(in, reagent)
	if !ok {
		return item.Stack{}, false
	}
	t, ok := reg.Items.ByID(int16(out.ID)) //nolint:gosec // network IDs are int16
	if !ok {
		return item.Stack{}, false
	}
	return item.Stack{Name: t.Name, Meta: int16(out.Meta), Count: 1}, true //nolint:gosec // aux values are int16
}

// IsBrewIngredient is BDS's rule for the ingredient slot: the reagent of a mix, or pufferfish.
func IsBrewIngredient(reg *registry.Registry, table *crafting.Table, s item.Stack) bool {
	if s.Empty() {
		return false
	}
	if s.Name == itemname.Pufferfish {
		return true
	}
	b, ok := brewItem(reg, s)
	return ok && table.BrewIngredient(b)
}

// IsBrewBottle is BDS's rule for what a player may put in a bottle slot: a potion of any kind
// or a bottle some mix starts from.
func IsBrewBottle(reg *registry.Registry, table *crafting.Table, s item.Stack) bool {
	if s.Empty() {
		return false
	}
	if isPotion(s) {
		return true
	}
	b, ok := brewItem(reg, s)
	return ok && table.BrewBottle(b)
}

// isPotion reports whether an item is a potion of any kind, which hoppers put in the bottle slots.
func isPotion(s item.Stack) bool {
	return s.Name == itemname.Potion || s.Name == itemname.SplashPotion || s.Name == itemname.LingeringPotion
}

// brewItem is an item as the brewing recipes name it, false for one the registry does not know.
func brewItem(reg *registry.Registry, s item.Stack) (crafting.BrewItem, bool) {
	t, ok := reg.Items.ByName(s.Name)
	if !ok {
		return crafting.BrewItem{}, false
	}
	return crafting.BrewItem{ID: int32(t.ID), Meta: int32(s.Meta)}, true
}
