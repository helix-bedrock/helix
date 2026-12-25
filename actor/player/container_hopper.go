package player

import (
	"math/rand/v2"
	"strings"

	"github.com/helix-bedrock/helix-data/blockfamily"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/block/circuit"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/cube"
)

// tickHopper is BDS's hopper tick: once per world tick, and only on the tick after
// the circuits evaluate, so the cooldown counts every other game tick; the
// hoppers this one feeds first, so an item goes all the way down a chain the same way
// each tick; then the move, unless the hopper is turned off.
func (c *Chest) tickHopper(r *world.Region, pos cube.Pos, depth int) {
	if gate := c.s.circuits.RedstoneTick; gate != nil && !gate(r) {
		return
	}
	now := r.CurrentTick()
	if c.lastTick >= now {
		return
	}
	c.lastTick = now
	waited := c.cooldown <= 1
	c.cooldown--
	if !waited {
		return
	}
	c.cooldown = 0
	block, ok := r.Block(pos, 0)
	if !ok {
		return
	}
	_, front := c.s.frontOf(block, pos)
	if depth > 0 {
		c.tickFed(r, pos, front, depth-1)
	}
	if v, _ := c.s.reg.Blocks.States(block)[statename.ToggleBit].(uint8); v != 0 {
		return
	}
	conf := &c.s.redstone.Get().Hopper
	switch c.moveItems(r, pos, front, conf) {
	case hopperMoved:
		c.cooldown = conf.MoveCooldown
	case hopperPickedUp:
		c.cooldown = conf.PickupCooldown
	}
}

// tickFed ticks the hopper under this one, the one under its target and the one
// under the other half of its target, a random one of them last.
func (c *Chest) tickFed(r *world.Region, pos, front cube.Pos, depth int) {
	fed := [3]*Chest{c.hopperAt(r, pos.Side(cube.FaceDown)), c.hopperAt(r, front.Side(cube.FaceDown))}
	if t := c.s.chestAt(r, front); t != nil {
		if mate := t.mate(r); mate != nil {
			fed[2] = c.hopperAt(r, mate.pos.Side(cube.FaceDown))
		}
	}
	if rand.IntN(2) == 0 { //nolint:gosec // gameplay randomness
		fed[0], fed[1] = fed[1], fed[0]
	}
	if i := rand.IntN(3); i != 2 { //nolint:gosec // gameplay randomness
		fed[i], fed[2] = fed[2], fed[i]
	}
	for _, h := range fed {
		if h != nil && h != c {
			h.tickHopper(r, h.pos, depth)
		}
	}
}

// hopperAt is the hopper at pos, or nil.
func (c *Chest) hopperAt(r *world.Region, pos cube.Pos) *Chest {
	if h := c.s.chestAt(r, pos); h != nil && h.machine != nil && h.machine.hopper {
		return h
	}
	return nil
}

// moveItems is BDS's hopper move: push one item on, then if there is room pull one
// from the container above, or take items in the box above unless a container is there.
// Any other block only matters by where items can lie: on a slab or stair they are in
// the box, on a full block just out of it. It says what the move did. BDS has one
// cooldown for all of it, and both of Config's are that number by default.
func (c *Chest) moveItems(r *world.Region, pos, front cube.Pos, conf *circuit.HopperConfig) hopperResult {
	size := c.halfSize()
	result := hopperIdle
	for range conf.ItemsPerMove {
		if c.emptySlots(size) || !c.pushTo(r, front) && (front != pos.Side(cube.FaceDown) || !c.compostOne(r, front)) {
			break
		}
		result = hopperMoved
	}
	c.fromCart = false
	for range conf.ItemsPerMove {
		if c.fullSlots(size) {
			break
		}
		switch c.pullOrCollect(r, pos, conf) {
		case hopperIdle:
			return result
		case hopperPickedUp:
			return hopperPickedUp
		}
		result = hopperMoved
	}
	return result
}

// hopperResult is what one hopper move did.
type hopperResult uint8

const (
	hopperIdle hopperResult = iota
	hopperMoved
	hopperPickedUp
)

// pullOrCollect is the second half of a hopper's move: one item from the container or
// cart above, or items in the box above unless the block above is a container.
func (c *Chest) pullOrCollect(r *world.Region, pos cube.Pos, conf *circuit.HopperConfig) hopperResult {
	above := pos.Side(cube.FaceUp)
	if c.pullBoneMeal(r, above) {
		return hopperMoved
	}
	if c.pullFrom(r, above) {
		return hopperMoved
	}
	if b, ok := r.Block(above, 0); ok && containerBlock(c.s.reg.Blocks.Name(b)) {
		return hopperIdle
	}
	if c.collectItems(r, pos, conf) {
		return hopperPickedUp
	}
	return hopperIdle
}

// compostOne is a hopper facing down onto a composter with no container there (BDS's
// hopper): one item of its first filled slot goes into the composter, used up
// whether or not it raised the level. False if the composter took none.
func (c *Chest) compostOne(r *world.Region, at cube.Pos) bool {
	f := c.s.farm
	if f == nil {
		return false
	}
	for i := range c.halfSize() {
		s := c.items[i]
		if s.Empty() {
			continue
		}
		if f.Compost(r, at, s.Name, 1) == 0 {
			return false
		}
		s.Count--
		c.Inventory(r).SetItem(i, s)
		return true
	}
	return false
}

// pullBoneMeal takes the bone meal of a full composter above (BDS's hopper): the
// composter empties first, so with no room for it the bone meal is lost, as in BDS.
func (c *Chest) pullBoneMeal(r *world.Region, above cube.Pos) bool {
	f := c.s.farm
	if f == nil || !f.EmptyComposter(r, above) {
		return false
	}
	return c.takeOne(r, itemHolder{}, ItemStack{Name: itemname.BoneMeal, Count: 1})
}

// containerBlock reports whether the block is one BDS's block class calls a container:
// the classes that override that check, by the names of their blocks.
func containerBlock(name string) bool {
	switch name {
	case blockname.Chest, blockname.Hopper, blockname.Dispenser, blockname.Dropper, blockname.Barrel,
		blockname.BrewingStand, blockname.Crafter, blockname.Furnace, blockname.LitFurnace,
		blockname.BlastFurnace, blockname.LitBlastFurnace, blockname.Smoker, blockname.LitSmoker:
		return true
	}
	return strings.HasSuffix(name, chestEnding) || blockfamily.ShulkerBox.Has(name)
}

// emptySlots reports whether it holds nothing.
func (c *Chest) emptySlots(size int) bool {
	for i := range size {
		if !c.items[i].Empty() {
			return false
		}
	}
	return true
}

// fullSlots reports whether every slot holds a full stack.
func (c *Chest) fullSlots(size int) bool {
	for i := range size {
		s := c.items[i]
		if s.Empty() || s.Count < s.MaxStack(c.s.reg) {
			return false
		}
	}
	return true
}

// pushTo moves one item into the container at at. A hopper given its first item
// waits, so a chain does not outrun itself.
func (c *Chest) pushTo(r *world.Region, at cube.Pos) bool {
	if to := c.s.chestAt(r, at); to != nil && to != c && !to.ender && c.pushInto(r, to) {
		return true
	}
	if b := slotBlockAt(r, at); b != nil && c.pushIntoSlots(r, at, b) {
		return true
	}
	return c.s.cartsAt(r, at, c, func(to *Chest) bool { return c.pushInto(r, to) })
}

// pushInto moves one item into a container.
func (c *Chest) pushInto(r *world.Region, to *Chest) bool {
	wasEmpty := to.machine != nil && to.machine.hopper && to.emptySlots(to.machine.size)
	for i := range c.halfSize() {
		s := c.items[i]
		if s.Empty() {
			continue
		}
		if !c.putOne(r, to, s) {
			continue
		}
		s.Count--
		c.Inventory(r).SetItem(i, s)
		if wasEmpty {
			to.cooldown = c.s.redstone.Get().Hopper.FirstItemCooldown
			if to.lastTick < r.CurrentTick() {
				to.cooldown++
			}
		}
		if c.fromCart && to.plainContainer() {
			c.s.awardEveryone(protocol.AchievementFreightStation)
		}
		return true
	}
	return false
}

// putOne puts one of s into to: a furnace takes it by the side it comes from, any other
// container in its first slot with room.
func (c *Chest) putOne(r *world.Region, to *Chest, s ItemStack) bool {
	if !to.whenWarm(r, nil) {
		return false // its items are being read; the next try finds them
	}
	to.unpackHalves(r, nil)
	if to.furnace != nil {
		return to.furnaceTakeOne(r, c.holder(), s, c.cart == nil && c.pos[1] > to.pos[1])
	}
	if to.brewing != nil {
		return to.brewTakeOne(r, c.holder(), s, c.cart == nil && c.pos[1] > to.pos[1])
	}
	return to.takeOne(r, c.holder(), s)
}

// takeOne puts one of s, which comes from from, in the first slot that has room for it.
func (c *Chest) takeOne(r *world.Region, from itemHolder, s ItemStack) bool {
	if c.shulker && isShulkerBox(s.Name) || !c.shulkerRoomFor(s) {
		return false
	}
	limit := s.MaxStack(c.s.reg)
	for i, size := 0, c.Inventory(r).Size(); i < size; i++ {
		if c.machine != nil && c.machine.crafter && !c.crafterTakes(i, s) {
			continue
		}
		cur := c.Inventory(r).Item(i)
		switch {
		case cur.Empty():
			if !c.s.mayTransfer(r, from, c.holder(), s) {
				return false
			}
			one := s
			one.Count = 1
			c.Inventory(r).SetItem(i, one)
			return true
		case cur.StacksWith(s) && cur.Count < limit:
			if !c.s.mayTransfer(r, from, c.holder(), s) {
				return false
			}
			cur.Count++
			c.Inventory(r).SetItem(i, cur)
			return true
		}
	}
	return false
}

// pullFrom takes one item from the container at at, from its first slot that this
// one has room for.
func (c *Chest) pullFrom(r *world.Region, at cube.Pos) bool {
	if from := c.s.chestAt(r, at); from != nil && from != c && !from.ender && c.pullOne(r, from) {
		return true
	}
	if b := slotBlockAt(r, at); b != nil && c.pullFromSlots(r, at, b) {
		return true
	}
	return c.s.cartsAt(r, at, c, func(from *Chest) bool {
		if !c.pullOne(r, from) {
			return false
		}
		c.fromCart = c.fromCart || from.travels()
		return true
	})
}

// pullOne takes one item from a container, from its first slot this one has room for.
func (c *Chest) pullOne(r *world.Region, from *Chest) bool {
	if !from.whenWarm(r, nil) {
		return false // its items are being read; the next try finds them
	}
	from.unpackHalves(r, nil)
	if from.furnace != nil {
		return from.furnaceGiveOne(r, c)
	}
	if from.brewing != nil {
		return from.brewGiveOne(r, c)
	}
	for i, size := 0, from.Inventory(r).Size(); i < size; i++ {
		s := from.Inventory(r).Item(i)
		if s.Empty() || !c.takeOne(r, from.holder(), s) {
			continue
		}
		s.Count--
		from.Inventory(r).SetItem(i, s)
		return true
	}
	return false
}

// collectItems takes in whatever items overlap the box above the hopper. A stack that
// fits goes in whole. An item only some players may see stays out, as those players' own;
// a name tag or lifetime changes nothing about what the item is. As BDS, only items kept
// in the chunks under the shrunk box are looked at (for a hopper, its own chunk), so an
// item whose center is in the next chunk stays out even while it overlaps the box, and
// a box only touching the item's box does not take it.
func (c *Chest) collectItems(r *world.Region, pos cube.Pos, conf *circuit.HopperConfig) bool {
	x, y, z := float32(pos[0]), float32(pos[1]), float32(pos[2])
	inset := conf.PickupInset
	var buf [16]*world.Entity
	for _, o := range r.AppendEntitiesIn(buf[:0], x+inset, z+inset, x+1-inset, z+1-inset) {
		i, ok := o.Owner().(*ItemActor)
		if !ok || i.taken || i.rule != nil || i.pickupDelay == itemNeverPickedUp {
			continue
		}
		at := o.Position()
		if at[0]+ItemHalfSize <= x+inset || at[0]-ItemHalfSize >= x+1-inset ||
			at[2]+ItemHalfSize <= z+inset || at[2]-ItemHalfSize >= z+1-inset ||
			at[1]+ItemHalfSize <= y+conf.PickupLow+inset || at[1]-ItemHalfSize >= y+conf.PickupHigh-inset {
			continue
		}
		if !c.mayPickUp(r, i) {
			continue
		}
		left := c.Inventory(r).AddItem(i.stack)
		if left.Count == i.stack.Count {
			continue
		}
		if left.Empty() {
			i.taken = true
			i.entity.ItemsMoved()
			i.entity.Remove()
		} else {
			i.stack.Count = left.Count
			i.sendStackSize()
		}
		return true
	}
	return false
}
