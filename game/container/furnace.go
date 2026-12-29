package container

import (
	"math/rand/v2"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/game/crafting"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// Furnaces, blast furnaces and smokers, ported from BDS 1.26.60's furnace block actor:
// its tick, fuel and experience rules, and the slots hoppers and players may use.

// The slots of a furnace.
const (
	// FurnaceInput holds what is cooked.
	FurnaceInput = 0
	// FurnaceFuel holds what burns.
	FurnaceFuel = 1
	// FurnaceResult holds what was made.
	FurnaceResult = 2
	// FurnaceSize is how many slots a furnace has.
	FurnaceSize = 3
)

// Furnace rules from BDS 1.26.60.
const (
	// A lit furnace plays its sound after furnaceSoundMin plus up to furnaceSoundSpread-1
	// ticks, again and again.
	furnaceSoundMin    = 20
	furnaceSoundSpread = 80
	// furnaceCoolDown is how much cooking a furnace loses each tick it cannot cook.
	furnaceCoolDown = 2
	// furnaceXPScale is how BDS keeps stored experience: in hundredths.
	furnaceXPScale = 100
	// furnaceFuelSecond turns a minecraft:fuel component's seconds into cooks: the cook
	// time times seconds over ten.
	furnaceFuelSecond = 10
	// The saved fields.
	furnaceBurnTag     = "BurnTime"
	furnaceCookTag     = "CookTime"
	furnaceDurationTag = "BurnDuration"
	furnaceXPTag       = "StoredXPInt"
	furnaceOldXPTag    = "StoredXP"
)

// FurnaceKind is what tells a furnace, a blast furnace and a smoker apart.
type FurnaceKind struct {
	// Kind is the container it is.
	Kind Kind
	// Recipes is the block its recipes name, and the key of its cook time.
	Recipes string
	// Unlit and Lit are the names of the two blocks it swaps between.
	Unlit, Lit string
	// Sound is what a lit one plays now and then.
	Sound string
	// Ingredient is the container a stack request names its input slot by.
	Ingredient byte
}

// FurnaceKindOf returns the furnace a kind of container is, by BDS's block actor
// constructors; false for a container that is none.
func FurnaceKindOf(k Kind) (FurnaceKind, bool) {
	switch k {
	case KindFurnace:
		return FurnaceKind{
			Kind: k, Recipes: crafting.BlockFurnace, Unlit: blockname.Furnace, Lit: blockname.LitFurnace,
			Sound: packet.SoundEventFurnaceUse, Ingredient: protocol.ContainerFurnaceIngredient,
		}, true
	case KindBlastFurnace:
		return FurnaceKind{
			Kind: k, Recipes: crafting.BlockBlastFurnace, Unlit: blockname.BlastFurnace, Lit: blockname.LitBlastFurnace,
			Sound: packet.SoundEventBlastFurnaceUse, Ingredient: protocol.ContainerBlastFurnaceIngredient,
		}, true
	case KindSmoker:
		return FurnaceKind{
			Kind: k, Recipes: crafting.BlockSmoker, Unlit: blockname.Smoker, Lit: blockname.LitSmoker,
			Sound: packet.SoundEventSmokerUse, Ingredient: protocol.ContainerSmokerIngredient,
		}, true
	}
	return FurnaceKind{}, false
}

// HasSlot reports whether a stack request's container and slot are a slot of this furnace's
// window: its own input, or the fuel or result.
func (k FurnaceKind) HasSlot(container, slot byte) bool {
	switch container {
	case k.Ingredient:
		return slot == FurnaceInput
	case protocol.ContainerFurnaceFuel:
		return slot == FurnaceFuel
	case protocol.ContainerFurnaceResult:
		return slot == FurnaceResult
	}
	return false
}

// FurnaceFacts are BDS's numbers for furnaces, from helix-data. They never change once
// loaded. Runs: anywhere.
type FurnaceFacts struct {
	// cook is the ticks an item takes, by the recipes' block.
	cook map[string]int32
	// fuel is how many cook times an item burns, fuelSeconds the seconds of a minecraft:fuel
	// component, both by item name.
	fuel        map[string]float32
	fuelSeconds map[string]float32
	// xp is the experience one item made gives, by its name.
	xp map[string]float32
}

// noFurnaceFacts stand in for nil facts: nothing burns or gives experience. They never change.
var noFurnaceFacts = &FurnaceFacts{}

// LoadFurnaceFacts reads helix-data's furnace facts.
func LoadFurnaceFacts() (*FurnaceFacts, error) {
	d, err := data.FurnaceData()
	if err != nil {
		return nil, err
	}
	return &FurnaceFacts{cook: d.CookTicks, fuel: d.Fuel, fuelSeconds: d.FuelSeconds, xp: d.XP}, nil
}

// FurnaceBlock is the block a [Furnace] is part of: its slots, the rules for its items and
// what the world and the players see of it.
type FurnaceBlock interface {
	// Registry gives most items per slot and the items of recipes.
	Registry() *registry.Registry
	// Rand is what the furnace rolls with.
	Rand() *rand.Rand
	// Item is what a slot holds and SetItem changes it for everyone looking.
	Item(slot int) item.Stack
	SetItem(slot int, s item.Stack)
	// FuelTicks is how many ticks a fuel item burns, 0 for no fuel.
	FuelTicks(fuel item.Stack) int32
	// ResultOf is what one input item becomes, false for an item it does not smelt.
	ResultOf(input item.Stack) (item.Stack, bool)
	// Burn is told a fuel item is about to burn for some ticks. It says how long it really
	// burns and whether the item is used up; false leaves the furnace out this tick.
	Burn(fuel item.Stack, ticks int32) (burn int32, consume, ok bool)
	// Smelt is told one item is done. It says what is made of it and whether the input is used
	// up; false makes nothing.
	Smelt(input, result item.Stack) (made item.Stack, consume, ok bool)
	// SetLit swaps the block for its lit or unlit form.
	SetLit(lit bool)
	// PlaySound plays a sound at the block.
	PlaySound(name string)
	// Changed is told something the furnace saves changed.
	Changed()
	// Show tells everyone with it open what the window shows now, was being what they know.
	Show(was, now FurnaceWindow)
}

// Furnace is the state and the rules of a furnace, blast furnace or smoker: how long its fuel
// still burns and how far its item is cooked. Runs: owner of its block.
type Furnace struct {
	block FurnaceBlock
	kind  FurnaceKind
	facts *FurnaceFacts
	// burn is how many ticks the fuel still burns, burnDuration how long it burned
	// in all, cook how far the item is (BDS's BurnTime, BurnDuration, CookTime).
	burn, burnDuration, cook int32
	// storedXP is experience left by items hoppers took out, in hundredths.
	storedXP int32
	// soundIn counts the ticks since the last sound, soundNext how many to wait.
	soundIn, soundNext int32
	// started is false for a furnace that was loaded (with its chunk, by /clone or a structure) until
	// its first tick has set the block to lit or unlit. One just set stays as it was set: a lit
	// furnace from /setblock or /fill burns on until a fuel in it is used up. Measured on BDS.
	started bool
	// cookTicks replaces the kind's cook time when not zero.
	cookTicks int32
	// input is the kind of item last seen in the input slot: a different one starts
	// cooking from nothing, as BDS's setItem does.
	input item.Stack
	// shown is what the windows were last told.
	shown FurnaceWindow
	// The last smelting lookup, for the table it was made with.
	table      *crafting.Table
	lastIn     item.Stack
	lastOut    item.Stack
	lastResult bool
}

// NewFurnace returns the furnace of a block that was just set. With nil facts nothing burns
// or gives experience.
func NewFurnace(kind FurnaceKind, facts *FurnaceFacts, block FurnaceBlock) Furnace {
	if facts == nil {
		facts = noFurnaceFacts
	}
	return Furnace{block: block, kind: kind, facts: facts, started: true}
}

// Kind returns what the furnace is: KindFurnace, KindBlastFurnace or KindSmoker.
func (f *Furnace) Kind() Kind { return f.kind.Kind }

// RecipeBlock returns the block its recipes name: "furnace", "blast_furnace" or "smoker".
func (f *Furnace) RecipeBlock() string { return f.kind.Recipes }

// BurnTime returns how many more ticks the fuel burns; 0 means it is out.
func (f *Furnace) BurnTime() int32 { return f.burn }

// BurnDuration returns how many ticks the burning fuel burns in all.
func (f *Furnace) BurnDuration() int32 { return f.burnDuration }

// SetBurnTime sets how many more ticks the fuel burns, and how long it burns in all,
// which the window's flame is drawn from. The block lights or goes out on its next tick.
func (f *Furnace) SetBurnTime(left, duration int32) {
	f.burn, f.burnDuration = max(left, 0), max(duration, left, 0)
	f.block.Changed()
}

// CookProgress returns how many ticks the item in it has cooked.
func (f *Furnace) CookProgress() int32 { return f.cook }

// SetCookProgress sets how many ticks the item in it has cooked.
func (f *Furnace) SetCookProgress(ticks int32) {
	f.cook = max(ticks, 0)
	f.block.Changed()
}

// CookTicks returns how many ticks one item takes: 200 for a furnace, 100 for a blast
// furnace or smoker, unless set.
func (f *Furnace) CookTicks() int32 {
	if f.cookTicks > 0 {
		return f.cookTicks
	}
	return max(f.facts.cook[f.kind.Recipes], 1)
}

// SetCookTicks makes this furnace take ticks to smelt one item; 0 goes back to its
// kind's. As in BDS, fuel burns for a share of the cook time, so a faster furnace uses
// its fuel faster too and smelts the same number of items with it. The window's arrow
// is scaled to match. It is kept only while the chunk is loaded: it is not saved.
func (f *Furnace) SetCookTicks(ticks int32) { f.cookTicks = max(ticks, 0) }

// StoredExperience returns the experience waiting in it, from items hoppers took out.
// BDS gives it as orbs when the furnace breaks.
func (f *Furnace) StoredExperience() float32 { return float32(f.storedXP) / furnaceXPScale }

// SetStoredExperience sets the experience waiting in it.
func (f *Furnace) SetStoredExperience(xp float32) {
	f.storedXP = int32(max(xp, 0) * furnaceXPScale)
	f.block.Changed()
}

// StoreExperience adds the worth of an item a hopper took out to the experience waiting in it.
func (f *Furnace) StoreExperience(xp float32) { f.storedXP += int32(xp * furnaceXPScale) }

// TakeExperience empties it of the experience waiting in it and returns that, rounded at random.
func (f *Furnace) TakeExperience() int32 {
	xp := RoundExperience(f.block.Rand(), f.StoredExperience())
	f.storedXP = 0
	return xp
}

// Lit reports whether it is burning.
func (f *Furnace) Lit() bool { return f.burn > 0 }

// Load takes a furnace's own fields out of a saved compound, as BDS's load does: StoredXPInt,
// or the older StoredXP short when that is missing.
func (f *Furnace) Load(saved map[string]any) {
	f.started = false
	burn, _ := saved[furnaceBurnTag].(int16)
	cook, _ := saved[furnaceCookTag].(int16)
	duration, _ := saved[furnaceDurationTag].(int16)
	f.burn, f.cook, f.burnDuration = int32(burn), int32(cook), int32(duration)
	if xp, ok := saved[furnaceXPTag].(int32); ok {
		f.storedXP = xp
	} else if xp, ok := saved[furnaceOldXPTag].(int16); ok {
		f.storedXP = int32(uint16(xp))
	}
	for _, k := range [...]string{furnaceBurnTag, furnaceCookTag, furnaceDurationTag, furnaceXPTag, furnaceOldXPTag} {
		delete(saved, k)
	}
}

// Save writes its fields as BDS does: three shorts and an int.
func (f *Furnace) Save(m map[string]any) {
	m[furnaceBurnTag] = int16(min(f.burn, 0x7FFF))             //nolint:gosec // clamped
	m[furnaceCookTag] = int16(min(f.cook, 0x7FFF))             //nolint:gosec // clamped
	m[furnaceDurationTag] = int16(min(f.burnDuration, 0x7FFF)) //nolint:gosec // clamped
	m[furnaceXPTag] = f.storedXP
}

// VanillaFuel is BDS's burn time: a minecraft:fuel component burns for the cook
// time times its seconds over ten, at least one tick; any other fuel for the cook time
// times the item's share, cut to whole ticks.
func (f *Furnace) VanillaFuel(fuel item.Stack) int32 {
	if fuel.Empty() {
		return 0
	}
	cook := float32(f.CookTicks())
	if sec, ok := f.facts.fuelSeconds[fuel.Name]; ok {
		return int32(max(1, cook*sec/furnaceFuelSecond))
	}
	return int32(cook * f.facts.fuel[fuel.Name])
}

// VanillaResult is what the furnace's recipe in the table makes of one item. The last answer
// is kept, so a furnace cooking one item looks it up once.
func (f *Furnace) VanillaResult(table *crafting.Table, input item.Stack) (item.Stack, bool) {
	if input.Empty() {
		return item.Stack{}, false
	}
	if f.table == table && f.lastIn.Name == input.Name && f.lastIn.Meta == input.Meta {
		return f.lastOut, f.lastResult
	}
	out, ok := item.Stack{}, false
	reg := f.block.Registry()
	if r := table.Smelt(f.kind.Recipes, RecipeItem(reg, input)); r != nil {
		out = item.FromNetwork(reg, r.Output[0])
		ok = !out.Empty()
	}
	f.table, f.lastIn, f.lastOut, f.lastResult = table, item.Stack{Name: input.Name, Meta: input.Meta}, out, ok
	return out, ok
}

// VanillaExperience is BDS's experience for one item made.
func (f *Furnace) VanillaExperience(made item.Stack) float32 { return f.facts.xp[made.Name] }

// RecipeItem is a stack as recipes match it: its name, meta and tags.
func RecipeItem(reg *registry.Registry, s item.Stack) crafting.Item {
	if s.Empty() {
		return crafting.Item{}
	}
	t, _ := reg.Items.ByName(s.Name)
	return crafting.Item{Name: s.Name, Meta: s.Meta, Tags: t.Tags}
}

// canSmelt is BDS's check before cooking: an input with a recipe whose result is not
// the input itself, and room for it in the result slot.
func (f *Furnace) canSmelt() (item.Stack, bool) {
	in := f.block.Item(FurnaceInput)
	if in.Empty() {
		return item.Stack{}, false
	}
	one := in
	one.Count = 1
	out, ok := f.block.ResultOf(one)
	if !ok || out.Empty() || out.Name == in.Name && out.Meta == in.Meta {
		return item.Stack{}, false
	}
	have := f.block.Item(FurnaceResult)
	if have.Empty() {
		return out, true
	}
	if !have.StacksWith(out) {
		return item.Stack{}, false
	}
	return out, have.Count < have.MaxStack(f.block.Registry())
}

// Tick is BDS's furnace tick: the fuel burns down with its sound, a new item of
// fuel is lit when there is something to smelt, the item cooks or cools, a done item is
// smelted, and the block swaps when the fire starts or stops.
func (f *Furnace) Tick() {
	if in := f.block.Item(FurnaceInput); in.Empty() != f.input.Empty() || in.Name != f.input.Name || in.Meta != f.input.Meta {
		// A loaded furnace keeps the progress it saved.
		if f.started {
			f.cook = 0
		}
		f.input = item.Stack{Name: in.Name, Meta: in.Meta, Count: min(in.Count, 1)}
	}
	wasLit := f.Lit()
	_, can := f.canSmelt()
	if f.burn > 0 {
		if f.soundIn >= f.soundNext {
			f.soundNext = f.block.Rand().Int32N(furnaceSoundSpread) + furnaceSoundMin
			f.soundIn = 0
			f.block.PlaySound(f.kind.Sound)
		}
		f.soundIn++
		f.burn--
	}
	if !f.started {
		f.started = true
		f.block.SetLit(f.Lit())
	}
	changed := false
	if f.burn == 0 && can {
		changed = f.lightFuel()
	}
	cookTicks := f.CookTicks()
	if f.burn > 0 && can {
		f.cook++
		if f.cook >= cookTicks {
			f.cook = 0
			if out, ok := f.canSmelt(); ok {
				f.smelt(out)
			}
			changed = true
		}
	} else if f.cook > 0 {
		f.cook = min(max(f.cook-furnaceCoolDown, 0), cookTicks)
	}
	if lit := f.Lit(); lit != wasLit {
		changed = true
		f.block.SetLit(lit)
	}
	if changed {
		f.block.Changed()
	}
	if now := f.Window(); now != f.shown {
		f.block.Show(f.shown, now)
		f.shown = now
	}
}

// lightFuel burns the next fuel item, using it up: a lava bucket leaves its bucket. It
// reports whether the furnace is now lit.
func (f *Furnace) lightFuel() bool {
	fuel := f.block.Item(FurnaceFuel)
	ticks, consume, ok := f.block.Burn(fuel, f.block.FuelTicks(fuel))
	if !ok {
		return false
	}
	f.burn, f.burnDuration = max(ticks, 0), max(ticks, 0)
	if f.burn <= 0 {
		return false
	}
	if consume && !fuel.Empty() {
		next := fuel
		if next.Count == 1 && next.Name == itemname.LavaBucket {
			next = item.Stack{Name: itemname.Bucket, Count: 1}
		} else {
			next.Count--
		}
		f.block.SetItem(FurnaceFuel, next)
	}
	return true
}

// smelt makes one item: the result goes in its slot, a wet sponge turns a bucket in the
// fuel slot into a water bucket, and one input item is used.
func (f *Furnace) smelt(out item.Stack) {
	in := f.block.Item(FurnaceInput)
	one := in
	one.Count = 1
	out, consume, ok := f.block.Smelt(one, out)
	if !ok {
		return
	}
	if !out.Empty() {
		have := f.block.Item(FurnaceResult)
		switch {
		case have.Empty():
			f.block.SetItem(FurnaceResult, out)
		case have.StacksWith(out):
			// BDS adds the whole result; Helix stops at a full stack, which only a
			// plugin's recipe making several items could pass.
			have.Count = uint8(min(int(have.Count)+int(out.Count), int(have.MaxStack(f.block.Registry())))) //nolint:gosec // at most a stack
			f.block.SetItem(FurnaceResult, have)
		}
	}
	if fuel := f.block.Item(FurnaceFuel); in.Name == blockname.WetSponge && fuel.Name == itemname.Bucket && fuel.Meta == 0 {
		f.block.SetItem(FurnaceFuel, item.Stack{Name: itemname.WaterBucket, Count: 1})
	}
	if consume {
		in.Count--
		f.block.SetItem(FurnaceInput, in)
	}
}

// FurnaceWindow is what a furnace's window shows: the arrow scaled to the kind's own cook
// time, which the client divides by, then the ticks the fuel still burns and burns in all.
type FurnaceWindow [3]int32

// furnaceWindowKeys are the keys BDS's furnace window reads its values by.
var furnaceWindowKeys = [len(FurnaceWindow{})]int32{packet.ContainerDataFurnaceTickCount, packet.ContainerDataFurnaceLitTime, packet.ContainerDataFurnaceLitDuration}

// Window returns what the window shows now.
func (f *Furnace) Window() FurnaceWindow {
	progress := f.cook
	if base, ticks := f.facts.cook[f.kind.Recipes], f.CookTicks(); ticks > 0 && base != ticks {
		progress = int32(int64(f.cook) * int64(base) / int64(ticks))
	}
	return FurnaceWindow{progress, f.burn, f.burnDuration}
}

// All calls send with every value and its key, for a player who just opened the window.
func (w FurnaceWindow) All(send func(key, value int32)) {
	sendAllData(furnaceWindowKeys[:], w[:], send)
}

// Since calls send with the values that are not as in was, each with its key.
func (w FurnaceWindow) Since(was FurnaceWindow, send func(key, value int32)) {
	sendNewData(furnaceWindowKeys[:], was[:], w[:], send)
}

// FurnaceSlotFrom is BDS's rule for where a hopper or dropper puts an item: from above in the
// input, from any other side in the fuel slot, which takes only fuel.
func FurnaceSlotFrom(above bool) int {
	if above {
		return FurnaceInput
	}
	return FurnaceFuel
}

// FurnaceGives is BDS's rule for what a hopper under a furnace takes: the result, and an empty
// bucket left in the fuel slot.
func FurnaceGives(slot int, s item.Stack) bool {
	return !s.Empty() && (slot == FurnaceResult || slot == FurnaceFuel && s.Name == itemname.Bucket)
}

// RoundExperience is BDS's rounding of experience: down, or up with the chance of the part
// past the whole number, rolled with rnd.
func RoundExperience(rnd *rand.Rand, v float32) int32 {
	if v <= 0 {
		return 0
	}
	whole := int32(v)
	if frac := v - float32(whole); frac > 0 && rnd.Float32() < frac {
		whole++
	}
	return whole
}

// sendAllData calls send with every value of a window and its key, for a player who just opened
// it. keys has a key for each value.
func sendAllData(keys, values []int32, send func(key, value int32)) {
	for i, v := range values {
		send(keys[i], v)
	}
}

// sendNewData calls send with the values of a window that are not as in was, each with its key.
func sendNewData(keys, was, values []int32, send func(key, value int32)) {
	for i, v := range values {
		if v != was[i] {
			send(keys[i], v)
		}
	}
}
