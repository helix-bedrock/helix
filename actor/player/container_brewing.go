package player

import (
	"github.com/helix-bedrock/helix/game/container"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"

	"github.com/helix-bedrock/helix-data/blockname"
)

// Brewing stands as blocks in the world: their systems and event, the bottles their block shows
// and who may put what in them. How they brew and are saved is in game/container.

// brewingStandSpec is the brewing stand's machine spec.
var brewingStandSpec = &machineSpec{id: nbtkey.BlockEntityBrewingStand, size: container.BrewSize, window: byte(protocol.ContainerTypeBrewingStand), brewing: true}

// BrewingStand is the brewing part of a brewing stand's block entity: its fuel and how far the
// brew is. Get it with [Chest.BrewingStand]. Runs: owner of its chunk.
type BrewingStand struct {
	container.BrewingStand
	// c is the block entity it is part of.
	c *Chest
	// region is where it is while it is asked something, nil otherwise.
	region *world.Region
	// pos is the block it was last asked at.
	pos cube.Pos
}

// BrewingStand returns the brewing part of a brewing stand, nil for any other container.
func (c *Chest) BrewingStand() *BrewingStand { return c.brewing }

// Chest returns the block entity the brewing stand is part of, for its slots and viewers.
func (b *BrewingStand) Chest() *Chest { return b.c }

// BrewInfo is the brewing stand a system asks about.
type BrewInfo struct {
	Region *world.Region
	Pos    cube.Pos
	Stand  *BrewingStand
}

// BrewFuelFunc returns how many brews one fuel item gives, 0 for an item that is no fuel.
type BrewFuelFunc func(b BrewInfo, fuel ItemStack) int32

// BrewResultFunc returns what a bottle becomes with an ingredient, false for nothing.
// Returning false for every bottle stops the ingredient brewing.
type BrewResultFunc func(b BrewInfo, ingredient, bottle ItemStack) (ItemStack, bool)

// vanillaBrewFuel is BDS's fuel.
func vanillaBrewFuel(_ BrewInfo, fuel ItemStack) int32 { return container.VanillaBrewFuel(fuel) }

// vanillaBrewResult matches BDS over the recipes now in force.
func vanillaBrewResult(b BrewInfo, ingredient, bottle ItemStack) (ItemStack, bool) {
	if b.Stand == nil {
		return ItemStack{}, false
	}
	s := b.Stand.c.s
	return container.VanillaBrewResult(s.reg, s.Recipes(), ingredient, bottle)
}

// brewSystems returns the brewing systems, BDS's where none are set.
func (s *Host) brewSystems() (BrewFuelFunc, BrewResultFunc) {
	fuel, result := BrewFuelFunc(vanillaBrewFuel), BrewResultFunc(vanillaBrewResult)
	if s.game == nil {
		return fuel, result
	}
	if f := s.game.sys.BrewFuel; f != nil {
		fuel = f
	}
	if f := s.game.sys.BrewResult; f != nil {
		result = f
	}
	return fuel, result
}

// BrewEvent is a brewing stand finishing a brew. Results are what slots 1 to 3 become (an
// empty one stays as it is); clear Consume to keep the ingredient. Cancel to brew nothing:
// the fuel and ingredient stay.
type BrewEvent struct {
	Cancellable
	Region     *world.Region
	Pos        cube.Pos
	Stand      *BrewingStand
	Ingredient ItemStack
	Results    [3]ItemStack
	Consume    bool
}

// OnBrew listens to brewing stands finishing brews.
func OnBrew(s *Setup, fn func(e *BrewEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.brewEv, fn, p, opts...)
}

// tickBrewing ticks the brewing stand at pos.
func (c *Chest) tickBrewing(r *world.Region, pos cube.Pos) {
	b := c.brewing
	b.region, b.pos = r, pos
	b.Tick()
	b.region = nil
}

// brewingSide is a [BrewingStand] as its rules see the block it is part of. Runs: owner of its
// chunk.
type brewingSide BrewingStand

// info is the brewing stand as systems are asked about it.
func (b *brewingSide) info() BrewInfo {
	return BrewInfo{Region: b.region, Pos: b.pos, Stand: (*BrewingStand)(b)}
}

// Item is what a slot holds.
func (b *brewingSide) Item(slot int) ItemStack { return b.c.items[slot] }

// SetItem changes a slot for everyone looking.
func (b *brewingSide) SetItem(slot int, s ItemStack) { b.c.ownInventory().SetItem(slot, s) }

// SetMade puts a new item in a slot, with a network ID of its own.
func (b *brewingSide) SetMade(slot int, s ItemStack) { b.SetItem(slot, b.c.s.freshStack(s)) }

// IsIngredient asks the recipes now in force.
func (b *brewingSide) IsIngredient(s ItemStack) bool {
	return container.IsBrewIngredient(b.c.s.reg, b.c.s.Recipes(), s)
}

// FuelBrews asks the fuel system.
func (b *brewingSide) FuelBrews(fuel ItemStack) int32 {
	fuelFn, _ := b.c.s.brewSystems()
	return fuelFn(b.info(), fuel)
}

// ResultOf asks the result system.
func (b *brewingSide) ResultOf(ingredient, bottle ItemStack) (ItemStack, bool) {
	_, resultFn := b.c.s.brewSystems()
	return resultFn(b.info(), ingredient, bottle)
}

// Brew fires the brew event.
func (b *brewingSide) Brew(ingredient ItemStack, results [container.BrewBottles]ItemStack) (made [container.BrewBottles]ItemStack, consume, ok bool) {
	g := b.c.s.game
	if g == nil || !g.brewEv.Has() {
		return results, true, true
	}
	e := BrewEvent{Region: b.region, Pos: b.pos, Stand: (*BrewingStand)(b), Ingredient: ingredient, Results: results, Consume: true}
	g.brewEv.fire(&e)
	return e.Results, e.Consume, !e.Cancelled()
}

// PlaySound plays a sound at the block's centre.
func (b *brewingSide) PlaySound(name string) {
	playSound(b.region, b.pos, soundEvent{name: name, pos: blockCenter(b.pos), extra: -1}, nil)
}

// ShowBottles sets the block's bits that say which bottle slots hold something.
func (b *brewingSide) ShowBottles() {
	r, pos := b.region, b.pos
	block, ok := r.Block(pos, 0)
	if !ok {
		return
	}
	blocks := b.c.s.reg.Blocks
	if blocks.Name(block) != blockname.BrewingStand {
		return
	}
	var filled [container.BrewBottles]bool
	for i := range filled {
		filled[i] = !b.c.items[container.BrewBottleA+i].Empty()
	}
	next := container.WithBottles(blocks.States(block), filled)
	if next == nil {
		return
	}
	if id, ok := blocks.StateID(blockname.BrewingStand, next); ok && r.SetBlock(pos, 0, id) {
		r.UpdateNeighbours(pos)
	}
}

// Changed has the chunk saved.
func (b *brewingSide) Changed() { b.c.chunk.Changed() }

// Show tells everyone with it open what changed.
func (b *brewingSide) Show(was, now container.BrewingWindow) {
	for _, v := range b.c.viewers {
		now.Since(was, v.sendContainerData)
		v.flushNow()
	}
}

// showAll tells a player who just opened it everything.
func (b *BrewingStand) showAll(p *Player) {
	b.Window().All(p.sendContainerData)
	p.flush()
}

// brewTakeOne puts in one of s, which comes from a hopper or dropper above or beside it.
func (c *Chest) brewTakeOne(r *world.Region, from itemHolder, s ItemStack, fromAbove bool) bool {
	b := c.brewing
	was := b.region
	b.region, b.pos = r, c.pos
	first, last, limit, ok := b.SlotsFor(c.s.reg, s, fromAbove)
	b.region = was
	if !ok {
		return false
	}
	for slot := first; slot <= last; slot++ {
		next, room := container.AddOne(c.items[slot], s, limit)
		if !room {
			continue
		}
		if !c.s.mayTransfer(r, from, c.holder(), s) {
			return false
		}
		c.ownInventory().SetItem(slot, next)
		return true
	}
	return false
}

// brewGiveOne is BDS's canPullOutItem: a hopper under it takes from the bottle slots only.
func (c *Chest) brewGiveOne(r *world.Region, to *Chest) bool {
	for slot := container.BrewBottleA; slot <= container.BrewBottleC; slot++ {
		s := c.items[slot]
		if s.Empty() || !to.takeOne(r, c.holder(), s) {
			continue
		}
		s.Count--
		c.ownInventory().SetItem(slot, s)
		return true
	}
	return false
}

// brewingSlot reports whether a stack request's container and slot are a slot of the
// brewing stand the player has open.
func (p *Player) brewingSlot(containerID, slot byte) bool {
	w := &p.window
	return w.open && w.inv != nil && w.kind == ContainerBrewingStand && container.BrewingHasSlot(containerID, slot)
}

// brewingAllows is BDS's container rules for the open brewing stand: the ingredient slot takes
// ingredients, the bottle slots one potion each, the fuel slot fuel.
func (p *Player) brewingAllows(containerID byte, s ItemStack) bool {
	switch containerID {
	case protocol.ContainerBrewingStandInput:
		return container.IsBrewIngredient(p.s.reg, p.s.Recipes(), s)
	case protocol.ContainerBrewingStandResult:
		return s.Count == 1 && container.IsBrewBottle(p.s.reg, p.s.Recipes(), s)
	case protocol.ContainerBrewingStandFuel:
		fuelFn, _ := p.s.brewSystems()
		return fuelFn(BrewInfo{}, s) > 0
	}
	return false
}
