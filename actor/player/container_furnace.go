package player

import (
	"math/rand/v2"

	"github.com/helix-bedrock/helix/game/container"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
)

// Furnaces, blast furnaces and smokers as blocks in the world: their events, the swap between
// the lit and unlit block, their experience orbs and who may put what in them. How they burn,
// cook and are saved is in game/container.

// The specs of the three, each shared by the lit and unlit block.
var (
	furnaceSpec      = newFurnaceSpec(ContainerFurnace, nbtkey.BlockEntityFurnace, byte(protocol.ContainerTypeFurnace))
	blastFurnaceSpec = newFurnaceSpec(ContainerBlastFurnace, nbtkey.BlockEntityBlastFurnace, byte(protocol.ContainerTypeBlastFurnace))
	smokerSpec       = newFurnaceSpec(ContainerSmoker, nbtkey.BlockEntitySmoker, byte(protocol.ContainerTypeSmoker))
)

// newFurnaceSpec is the spec of a kind of furnace, with its block entity's id and the type of
// its window.
func newFurnaceSpec(kind ContainerKind, id string, window byte) *machineSpec {
	k, _ := container.FurnaceKindOf(kind)
	return &machineSpec{id: id, size: container.FurnaceSize, window: window, furnace: &k}
}

// Furnace is the furnace part of a furnace's, blast furnace's or smoker's block entity:
// how long its fuel still burns and how far its item is cooked. Get it with
// [Chest.Furnace]. Runs: owner of its chunk.
type Furnace struct {
	container.Furnace
	c *Chest
	// region and pos are where it ticks, region only while it does.
	region *world.Region
	pos    cube.Pos
	// swapping says the block is being swapped, so the block entity stays.
	swapping bool
}

// FurnaceInfo is the furnace a system asks about.
type FurnaceInfo struct {
	Region  *world.Region
	Pos     cube.Pos
	Furnace *Furnace
}

// Chest returns the block entity the furnace is part of, for its slots and viewers.
func (f *Furnace) Chest() *Chest { return f.c }

// Furnace returns the furnace part of a furnace, blast furnace or smoker, nil for any
// other container.
func (c *Chest) Furnace() *Furnace { return c.furnace }

// newMachine makes the block entity of a block with a machine spec.
func (s *Host) newMachine(pos cube.Pos, spec *machineSpec) *Chest {
	c := &Chest{s: s, pos: pos, lead: true, machine: spec}
	if spec.furnace != nil {
		f := &Furnace{c: c}
		f.Furnace = container.NewFurnace(*spec.furnace, s.furnaces, (*furnaceSide)(f))
		c.furnace = f
	}
	if spec.brewing {
		b := &BrewingStand{c: c}
		b.BrewingStand = container.NewBrewingStand((*brewingSide)(b))
		c.brewing = b
	}
	return c
}

// KeepBlockEntity keeps a furnace's block entity while it swaps between its lit and
// unlit block, as BDS's flag does, and a copper chest's while its copper ages.
func (c *Chest) KeepBlockEntity(uint32) bool {
	return c.ageing || c.furnace != nil && c.furnace.swapping
}

// FurnaceFuelFunc returns how many ticks one fuel item burns for in a furnace, 0 for an
// item that is no fuel.
type FurnaceFuelFunc func(f FurnaceInfo, fuel ItemStack) int32

// FurnaceResultFunc returns what a furnace makes of one input item, false for an item
// it does not smelt. Returning false for an item stops furnaces smelting it; f says
// which furnace, so the answer may differ per block.
type FurnaceResultFunc func(f FurnaceInfo, input ItemStack) (ItemStack, bool)

// FurnaceXPFunc returns the experience one smelted item gives, by the item made.
type FurnaceXPFunc func(f FurnaceInfo, made ItemStack) float32

// vanillaFurnaceFuel is BDS's burn time of a fuel.
func vanillaFurnaceFuel(f FurnaceInfo, fuel ItemStack) int32 {
	if f.Furnace == nil {
		return 0
	}
	return f.Furnace.VanillaFuel(fuel)
}

// vanillaFurnaceResult is the furnace's recipe for one item, from the recipes now in
// force.
func vanillaFurnaceResult(f FurnaceInfo, input ItemStack) (ItemStack, bool) {
	if f.Furnace == nil {
		return ItemStack{}, false
	}
	return f.Furnace.VanillaResult(f.Furnace.c.s.Recipes(), input)
}

// vanillaFurnaceXP is BDS's experience per item made.
func vanillaFurnaceXP(f FurnaceInfo, made ItemStack) float32 {
	if f.Furnace == nil {
		return 0
	}
	return f.Furnace.VanillaExperience(made)
}

// FurnaceBurnEvent is a furnace about to burn a new fuel item, because it went out with
// something to smelt. Cancel it to leave the furnace out this tick. BurnTime is how long
// the item burns; clear Consume to burn it without using it up.
type FurnaceBurnEvent struct {
	Cancellable
	Region   *world.Region
	Pos      cube.Pos
	Furnace  *Furnace
	Fuel     ItemStack
	BurnTime int32
	Consume  bool
}

// FurnaceSmeltEvent is a furnace done cooking one item. Cancel it to make nothing: the
// item stays and starts again. Result is what goes in the result slot; clear Consume to
// keep the input item.
type FurnaceSmeltEvent struct {
	Cancellable
	Region  *world.Region
	Pos     cube.Pos
	Furnace *Furnace
	Input   ItemStack
	Result  ItemStack
	Consume bool
}

// OnFurnaceBurn listens to furnaces burning fuel.
func OnFurnaceBurn(s *Setup, fn func(e *FurnaceBurnEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.furnaceBurnEv, fn, p, opts...)
}

// OnFurnaceSmelt listens to furnaces smelting items.
func OnFurnaceSmelt(s *Setup, fn func(e *FurnaceSmeltEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.furnaceSmeltEv, fn, p, opts...)
}

// furnaceSystems returns the furnace systems, BDS's where none are set.
func (s *Host) furnaceSystems() (FurnaceFuelFunc, FurnaceResultFunc, FurnaceXPFunc) {
	fuel, result, xp := FurnaceFuelFunc(vanillaFurnaceFuel), FurnaceResultFunc(vanillaFurnaceResult), FurnaceXPFunc(vanillaFurnaceXP)
	if s.game == nil {
		return fuel, result, xp
	}
	if f := s.game.sys.FurnaceFuel; f != nil {
		fuel = f
	}
	if f := s.game.sys.FurnaceResult; f != nil {
		result = f
	}
	if f := s.game.sys.FurnaceXP; f != nil {
		xp = f
	}
	return fuel, result, xp
}

// tickFurnace ticks the furnace at pos.
func (c *Chest) tickFurnace(r *world.Region, pos cube.Pos) {
	f := c.furnace
	f.region, f.pos = r, pos
	f.Tick()
	f.region = nil
}

// furnaceSide is a [Furnace] as its rules see the block it is part of, while it ticks. Runs:
// owner of its chunk.
type furnaceSide Furnace

// info is the furnace as systems are asked about it.
func (b *furnaceSide) info() FurnaceInfo {
	return FurnaceInfo{Region: b.region, Pos: b.pos, Furnace: (*Furnace)(b)}
}

// Registry gives most items per slot and the items of recipes.
func (b *furnaceSide) Registry() *registry.Registry { return b.c.s.reg }

// Rand is what the furnace rolls with.
func (b *furnaceSide) Rand() *rand.Rand { return b.c.s.Rand() }

// Item is what a slot holds.
func (b *furnaceSide) Item(slot int) ItemStack { return b.c.items[slot] }

// SetItem changes a slot for everyone looking.
func (b *furnaceSide) SetItem(slot int, s ItemStack) { b.c.ownInventory().SetItem(slot, s) }

// Changed has the chunk saved.
func (b *furnaceSide) Changed() { b.c.chunk.Changed() }

// FuelTicks asks the fuel system.
func (b *furnaceSide) FuelTicks(fuel ItemStack) int32 {
	fuelFn, _, _ := b.c.s.furnaceSystems()
	return fuelFn(b.info(), fuel)
}

// ResultOf asks the result system.
func (b *furnaceSide) ResultOf(input ItemStack) (ItemStack, bool) {
	_, resultFn, _ := b.c.s.furnaceSystems()
	return resultFn(b.info(), input)
}

// PlaySound plays a sound at the block's centre.
func (b *furnaceSide) PlaySound(name string) {
	playSound(b.region, b.pos, soundEvent{name: name, pos: blockCenter(b.pos), extra: -1}, nil)
}

// Burn fires the burn event, and gives everyone looking the achievement for dried kelp that
// is used up.
func (b *furnaceSide) Burn(fuel ItemStack, ticks int32) (burn int32, consume, ok bool) {
	consume = true
	if g := b.c.s.game; g != nil && g.furnaceBurnEv.Has() && !fuel.Empty() {
		e := FurnaceBurnEvent{Region: b.region, Pos: b.pos, Furnace: (*Furnace)(b), Fuel: fuel, BurnTime: ticks, Consume: true}
		g.furnaceBurnEv.fire(&e)
		if e.Cancelled() {
			return 0, false, false
		}
		ticks, consume = e.BurnTime, e.Consume
	}
	if consume && ticks > 0 && !fuel.Empty() && fuel.Name == blockname.DriedKelpBlock {
		for _, p := range b.c.viewers {
			p.awardAchievement(protocol.AchievementAlternativeFuel)
		}
	}
	return ticks, consume, true
}

// Smelt fires the smelt event.
func (b *furnaceSide) Smelt(input, result ItemStack) (made ItemStack, consume, ok bool) {
	g := b.c.s.game
	if g == nil || !g.furnaceSmeltEv.Has() {
		return result, true, true
	}
	e := FurnaceSmeltEvent{Region: b.region, Pos: b.pos, Furnace: (*Furnace)(b), Input: input, Result: result, Consume: true}
	g.furnaceSmeltEv.fire(&e)
	return e.Result, e.Consume, !e.Cancelled()
}

// SetLit swaps the block for its lit or unlit form, facing the same way, keeping the
// block entity.
func (b *furnaceSide) SetLit(lit bool) {
	r, pos, kind := b.region, b.pos, b.c.machine.furnace
	block, ok := r.Block(pos, 0)
	if !ok {
		return
	}
	blocks := b.c.s.reg.Blocks
	name := blocks.Name(block)
	want := kind.Unlit
	if lit {
		want = kind.Lit
	}
	if name == want || name != kind.Lit && name != kind.Unlit {
		return
	}
	next, ok := blocks.StateID(want, blocks.States(block))
	if !ok {
		return
	}
	b.swapping = true
	r.SetBlock(pos, 0, next)
	b.swapping = false
	r.UpdateNeighbours(pos)
	b.c.changed = true
}

// Show tells everyone with it open what changed.
func (b *furnaceSide) Show(was, now container.FurnaceWindow) {
	for _, v := range b.c.viewers {
		now.Since(was, v.sendContainerData)
		v.flushNow()
	}
}

// sendContainerData queues one value of the open window.
func (p *Player) sendContainerData(key, value int32) {
	p.send(&packet.ContainerSetData{WindowID: p.window.id, Key: key, Value: value})
}

// showAll tells a player who just opened it everything.
func (f *Furnace) showAll(p *Player) {
	f.Window().All(p.sendContainerData)
	p.flush()
}

// fuelAllowed is BDS's rule for the fuel slot: fuel only.
func (s *Host) fuelAllowed(r *world.Region, f *Furnace, it ItemStack) bool {
	fuelFn, _, _ := s.furnaceSystems()
	return fuelFn(FurnaceInfo{Region: r, Pos: f.c.pos, Furnace: f}, it) > 0
}

// furnaceTakeOne puts in one of s, which comes from a hopper or dropper above or beside it.
func (c *Chest) furnaceTakeOne(r *world.Region, from itemHolder, s ItemStack, fromAbove bool) bool {
	slot := container.FurnaceSlotFrom(fromAbove)
	if slot == container.FurnaceFuel && !c.s.fuelAllowed(r, c.furnace, s) {
		return false
	}
	next, ok := container.AddOne(c.items[slot], s, s.MaxStack(c.s.reg))
	if !ok || !c.s.mayTransfer(r, from, c.holder(), s) {
		return false
	}
	c.ownInventory().SetItem(slot, next)
	return true
}

// furnaceGiveOne gives a hopper under it one item it may take, a result first. A result taken stores its experience.
func (c *Chest) furnaceGiveOne(r *world.Region, to *Chest) bool {
	for _, slot := range [...]int{container.FurnaceResult, container.FurnaceFuel} {
		s := c.items[slot]
		if !container.FurnaceGives(slot, s) || !to.takeOne(r, c.holder(), s) {
			continue
		}
		if slot == container.FurnaceResult {
			_, _, xpFn := c.s.furnaceSystems()
			one := s
			one.Count = 1
			c.furnace.StoreExperience(xpFn(FurnaceInfo{Region: r, Pos: c.pos, Furnace: c.furnace}, one))
		}
		s.Count--
		c.ownInventory().SetItem(slot, s)
		return true
	}
	return false
}

// resultTaken gives a player who took count of made out of the result slot its
// experience, as BDS's furnace output slot does: the items' worth, rounded at random,
// as orbs at the player. The furnace's stored experience is then thrown away unless a
// hopper that is on stands under it, as BDS does.
func (c *Chest) resultTaken(r *world.Region, p *Player, made ItemStack, count int) {
	f := c.furnace
	_, _, xpFn := c.s.furnaceSystems()
	xp := container.RoundExperience(r.Rand(), float32(count)*xpFn(FurnaceInfo{Region: r, Pos: c.pos, Furnace: f}, made))
	if xp > 0 && p.entity != nil {
		c.s.SpawnExperience(r, p.entity.Position(), xp)
	}
	if !c.hopperBelowOn(r) {
		f.SetStoredExperience(0)
	}
	c.chunk.Changed()
}

// hopperBelowOn reports whether a hopper that is not turned off is under the furnace.
func (c *Chest) hopperBelowOn(r *world.Region) bool {
	below := c.pos.Side(cube.FaceDown)
	h := c.hopperAt(r, below)
	if h == nil {
		return false
	}
	b, ok := r.Block(below, 0)
	if !ok {
		return false
	}
	off, _ := c.s.reg.Blocks.States(b)[statename.ToggleBit].(uint8)
	return off == 0
}

// furnaceBroken gives the experience a broken furnace holds, as orbs at its corner: the
// stored experience and what its result slot is worth, each rounded at random. With the
// doTileDrops game rule off it is lost.
func (c *Chest) furnaceBroken(r *world.Region, pos cube.Pos) {
	f := c.furnace
	_, _, xpFn := c.s.furnaceSystems()
	xp := f.TakeExperience()
	if out := c.items[container.FurnaceResult]; !out.Empty() {
		one := out
		one.Count = 1
		xp += container.RoundExperience(r.Rand(), float32(out.Count)*xpFn(FurnaceInfo{Region: r, Pos: pos, Furnace: f}, one))
	}
	if c.s.rules().DoTileDrops {
		c.s.SpawnExperience(r, blockVec(pos), xp)
	}
}

// furnaceSlot reports whether a stack request's container and slot are a slot of the
// furnace the player has open: its kind's input, or the fuel or result.
func (p *Player) furnaceSlot(containerID, slot byte) bool {
	w := &p.window
	if !w.open || w.inv == nil {
		return false
	}
	kind, ok := container.FurnaceKindOf(w.kind)
	return ok && kind.HasSlot(containerID, slot)
}

// furnaceFuelAllowed is BDS's check of an item put in the open furnace's fuel slot.
func (p *Player) furnaceFuelAllowed(s ItemStack) bool {
	if p.entity == nil {
		return false
	}
	r := p.entity.Region()
	if r == nil {
		return false
	}
	c := p.windowChest(r)
	if c == nil || c.furnace == nil {
		return false
	}
	return p.s.fuelAllowed(r, c.furnace, s)
}

// furnaceInputAllowed is the open furnace's ingredient slot: only an item the furnace has a
// recipe for. BDS's server lets anything in (FurnaceIngredientContainerValidation's
// isItemAllowed is true), but its client refuses an item with no recipe for the
// furnace's tag (FurnaceInputContainerController, client 1.26.60.4); Helix
// refuses it too, so the client puts the item back.
func (p *Player) furnaceInputAllowed(s ItemStack) bool {
	if p.entity == nil {
		return false
	}
	r := p.entity.Region()
	if r == nil {
		return false
	}
	c := p.windowChest(r)
	if c == nil || c.furnace == nil {
		return false
	}
	_, resultFn, _ := p.s.furnaceSystems()
	_, ok := resultFn(FurnaceInfo{Region: r, Pos: c.pos, Furnace: c.furnace}, s)
	return ok
}
