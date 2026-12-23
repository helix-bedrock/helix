package player

import (
	"maps"
	"math/rand/v2"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/actor/vehicle"
	"github.com/helix-bedrock/helix/block/circuit"
	"github.com/helix-bedrock/helix/block/liquid"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
)

// Hopper, dispenser and dropper rules from BDS 1.26.60.
const (
	// A dispensed item starts ejectReach from the block's centre towards its front,
	// ejectLow above the bottom of the block when it faces a side.
	ejectReach = 0.7
	// machineBucketPour is the click's data when a dispenser pours a bucket.
	machineBucketPour = 1000
	// ejectLow is how high above the bottom of the block an item thrown sideways starts.
	ejectLow = 0.3
	// shotDrop is how far below ejectReach from the centre a shot projectile starts, whichever
	// way the dispenser faces: 0.3 above the bottom sideways, 1.0 above it facing up and 0.4
	// below it facing down, as measured on BDS 1.26.70.
	shotDrop = 0.2
	// ejectUp is the upward speed, in blocks per tick, of an item thrown sideways or
	// down; BDS throws an item from a machine facing down upwards too.
	ejectUp = 0.2
	// ejectDropSide and ejectDropVertical are how far below where it is thrown from the
	// item appears, thrown sideways or up.
	ejectDropSide     = -0.15625
	ejectDropVertical = -0.125
	// ejectDownY is where an item thrown down appears, as an offset from the bottom of
	// the machine: its centre 0.4 below it, as measured on BDS 1.26.70.
	ejectDownY = -0.4
	// transferCooldownTag is the saved hopper cooldown.
	transferCooldownTag = "TransferCooldown"
)

// machineSpec is what makes each of these block entities differ.
type machineSpec struct {
	id     string
	size   int
	window byte
	hopper bool
	// dropper pushes into a container in front of it.
	dropper bool
	// crafter makes recipes instead of giving out what it holds.
	crafter bool
	// furnace smelts: a furnace, blast furnace or smoker, lit or not.
	furnace *furnaceKind
	// brewing brews potions: a brewing stand.
	brewing bool
	// barrel shows open_bit while anyone has it open.
	barrel bool
}

// machineSpecs are the blocks that have only slots.
var machineSpecs = map[string]*machineSpec{
	blockname.Hopper:          {id: "Hopper", size: 5, window: byte(protocol.ContainerTypeHopper), hopper: true},
	blockname.Dispenser:       {id: "Dispenser", size: 9, window: byte(protocol.ContainerTypeDispenser)},
	blockname.Dropper:         {id: "Dropper", size: 9, window: byte(protocol.ContainerTypeDropper), dropper: true},
	blockname.Crafter:         {id: nbtkey.BlockEntityCrafter, size: crafterSize, window: byte(protocol.ContainerTypeCrafter), crafter: true},
	blockname.Furnace:         furnaceSpec,
	blockname.LitFurnace:      furnaceSpec,
	blockname.BlastFurnace:    blastFurnaceSpec,
	blockname.LitBlastFurnace: blastFurnaceSpec,
	blockname.Smoker:          smokerSpec,
	blockname.LitSmoker:       smokerSpec,
	blockname.BrewingStand:    brewingStandSpec,
	blockname.Barrel:          {id: nbtkey.BlockEntityBarrel, size: barrelSize, window: byte(protocol.ContainerTypeContainer), barrel: true},
}

// machineByID is the spec of a saved id, nil if it is no such block.
func machineByID(id string) *machineSpec {
	for _, spec := range machineSpecs {
		if spec.id == id {
			return spec
		}
	}
	return nil
}

// loadMachine brings back a saved hopper, dispenser or dropper.
func (s *Host) loadMachine(pos cube.Pos, saved map[string]any, spec *machineSpec) *Chest {
	c := s.newMachine(pos, spec)
	c.saved = maps.Clone(saved)
	if c.furnace != nil {
		c.furnace.load(saved)
	}
	for _, item := range compounds(saved[nbtkey.Items]) {
		slot, _ := item[nbtkey.Slot].(uint8)
		if int(slot) < spec.size {
			c.items[slot] = s.loadedItem(item)
		}
	}
	c.cooldown, _ = saved[transferCooldownTag].(int32)
	if v, ok := saved[disabledSlotsTag].(int16); ok {
		c.disabled = uint16(v) & allCrafterSlots //nolint:gosec // masked
	}
	if c.brewing != nil {
		c.brewing.load(saved)
	}
	delete(c.saved, disabledSlotsTag)
	delete(c.saved, nbtkey.Items)
	delete(c.saved, transferCooldownTag)
	return c
}

// halfSize is how many slots this block entity itself has.
func (c *Chest) halfSize() int {
	if c.machine != nil {
		return c.machine.size
	}
	return chestSize
}

// windowType is the kind of window the client opens for it.
func (c *Chest) windowType() byte {
	if c.machine != nil {
		return c.machine.window
	}
	return byte(protocol.ContainerTypeContainer)
}

// frontOf is the block a hopper or dispenser faces. A hopper has no up.
func (s *Host) frontOf(block uint32, pos cube.Pos) (cube.Face, cube.Pos) {
	f := cube.FaceDown
	if v, ok := s.reg.Blocks.States(block)[statename.FacingDirection].(int32); ok && v >= int32(cube.FaceDown) && v <= int32(cube.FaceEast) {
		f = cube.Face(v)
	}
	return f, pos.Side(f)
}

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
	return strings.HasSuffix(name, "_chest") || strings.HasSuffix(name, "_shulker_box")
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
		if s.Empty() || s.Count < s.maxStack(c.s.reg) {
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
	if dp, ok := DecoratedPotAt(r, at); ok {
		return c.pushIntoPot(r, at, dp)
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
	limit := s.maxStack(c.s.reg)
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
		case cur.stacksWith(s) && cur.Count < limit:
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

// pushIntoPot moves one item into a decorated pot: from the first filled slot the pot
// takes it from.
func (c *Chest) pushIntoPot(r *world.Region, at cube.Pos, dp *DecoratedPot) bool {
	for i := range c.halfSize() {
		if c.putSlotInPot(r, at, dp, i) {
			return true
		}
	}
	return false
}

// putSlotInPot moves one item of a slot into a decorated pot, false if it has no room.
func (c *Chest) putSlotInPot(r *world.Region, at cube.Pos, dp *DecoratedPot, slot int) bool {
	s := c.items[slot]
	if !dp.hopperPut(r, at, c.holder(), s) {
		return false
	}
	s.Count--
	c.Inventory(r).SetItem(slot, s)
	return true
}

// pullFrom takes one item from the container at at, from its first slot that this
// one has room for.
func (c *Chest) pullFrom(r *world.Region, at cube.Pos) bool {
	if from := c.s.chestAt(r, at); from != nil && from != c && !from.ender && c.pullOne(r, from) {
		return true
	}
	if dp, ok := DecoratedPotAt(r, at); ok {
		return dp.hopperTake(r, at, c)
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

// CircuitHooks are the blocks redstone answers for. Any may be nil.
type CircuitHooks struct {
	// Use is a player using a block; false if it does nothing.
	Use func(r *world.Region, pos cube.Pos, block uint32) bool
	// Attack is a player starting to break a block.
	Attack func(r *world.Region, pos cube.Pos, block uint32)
	// Destroy is a player about to break a block with the item called item in hand.
	Destroy func(r *world.Region, pos cube.Pos, block uint32, item string)
	// ChestViewers says how many have the trapped chest at pos open.
	ChestViewers func(r *world.Region, pos cube.Pos, n int32)
	// ShulkerOpen is a player opening (open) or closing the shulker box at pos, each time
	// one does, which takes the box out of the circuit while it is open, as in BDS.
	ShulkerOpen func(r *world.Region, pos cube.Pos, open bool)
	// RingBell is a player with this yaw clicking the bell at pos, false if that does not
	// ring it.
	RingBell func(r *world.Region, pos cube.Pos, block uint32, yaw float32) bool
	// WindBell is a wind burst reaching the bell at pos, false if that does not ring it.
	WindBell func(r *world.Region, pos cube.Pos, block uint32) bool
	// HitBell is a projectile hitting the bell at pos, false if the block is not a bell.
	HitBell func(r *world.Region, pos cube.Pos, block uint32) bool
	// JukeboxPower gives the jukebox at pos this power.
	JukeboxPower func(r *world.Region, pos cube.Pos, power int32)
	// HitTarget is a projectile landing at hit on the target block at pos: the power it
	// gives, 0 if the block is not a target. arrow says it was an arrow or trident.
	HitTarget func(r *world.Region, pos cube.Pos, hit mgl32.Vec3, arrow bool) int32
	// StrikeRod is lightning striking the lightning rod at pos, false if it is no rod.
	StrikeRod func(r *world.Region, pos cube.Pos) bool
	// PulseLectern is a page turned on the lectern at pos, false if it is no lectern.
	PulseLectern func(r *world.Region, pos cube.Pos) bool
	// ActivateSculk turns the sculk sensor at pos on with power, false if it is no sensor or
	// is already on.
	ActivateSculk func(r *world.Region, pos cube.Pos, power int32) bool
	// SculkInput is the power going into the calibrated sculk sensor at pos from behind.
	SculkInput func(r *world.Region, pos cube.Pos) int32
	// CartOnRail is a minecart in the block at pos.
	CartOnRail func(r *world.Region, pos cube.Pos)
	// Signal is the strength of the circuit part at pos, -1 for none: what an armour
	// stand takes its pose from.
	Signal func(r *world.Region, pos cube.Pos) int32
	// RedstoneTick reports whether this is the tick after r's circuits evaluated, the only
	// tick BDS's hoppers act on. Nil means every tick.
	RedstoneTick func(r *world.Region) bool
	// IsComponent reports whether a block state is one redstone deals with, for the
	// redstone debug view. Nil means none is.
	IsComponent func(block uint32) bool
	// Links calls in for each circuit part feeding the one at pos and out for each it
	// feeds, false when pos has none (circuit.Ticker.Links), for the redstone debug view.
	// Nil means no links are shown.
	Links func(r *world.Region, pos cube.Pos, in, out circuit.LinkFn) bool
	// Changes gives the circuit parts of r that changed in its last evaluation, in order,
	// with a count of the evaluations recorded and the region tick of that one
	// (circuit.Ticker.Changes), for the redstone ticks debug view. Nil means none is shown.
	Changes func(r *world.Region) (changes []circuit.PartChange, round uint64, tick int64)
}

// SetCircuitHooks sets what redstone answers for. Call it before any player joins.
func (s *Host) SetCircuitHooks(h CircuitHooks) { s.circuits = h }

// shulkerCircuit tells the circuit a player opened (open) or closed a shulker box. BDS does
// it for every player, not only the first to open or the last to close: the first of two
// viewers to close puts the box back while the lid is still up.
func (c *Chest) shulkerCircuit(r *world.Region, open bool) {
	if report := c.s.circuits.ShulkerOpen; report != nil && c.shulker && c.cart == nil && c.boat == nil {
		report(r, c.pos, open)
	}
}

// viewersChanged tells a trapped chest, both halves of a double one, who has it open.
func (c *Chest) viewersChanged(r *world.Region) {
	report := c.s.circuits.ChestViewers
	if report == nil || c.cart != nil {
		return
	}
	b, ok := r.Block(c.pos, 0)
	if !ok || c.s.chests.kind[b] != chestTrapped {
		return
	}
	lead, follower := c.halves(r)
	n := int32(len(lead.viewers)) + lead.mobViewers //nolint:gosec // few players
	report(r, lead.pos, n)
	if follower != nil {
		report(r, follower.pos, n)
	}
}

// EntityBox is what pressure plates see of an entity: players, dropped items and lit TNT, not
// experience orbs. Runs: owner of the entity's region.
func (s *Host) EntityBox(e *world.Entity) (lo, hi mgl32.Vec3, mob, ok bool) {
	at := e.Position()
	switch o := e.Owner().(type) {
	case *Player:
		lo, hi = o.box(at)
		return lo, hi, true, true
	case *Mob:
		if o.gone {
			return lo, hi, false, false
		}
		bx := o.m.Box()
		return mglVec(bx.Min), mglVec(bx.Max), true, true
	case *ItemActor:
		// An item's position is the middle of its box, as its own moves take it.
		half := mgl32.Vec3{itemHalfSize, itemHalfSize, itemHalfSize}
		return at.Sub(half), at.Add(half), false, true
	case *PrimedTNT:
		half := mgl32.Vec3{tntHalfSize, tntHalfSize, tntHalfSize}
		return at.Sub(half), at.Add(half), false, true
	case *Minecart:
		lo, hi = vehicle.CartBox(at)
		return lo, hi, false, true
	case *Boat:
		lo, hi = vehicle.BoatBox(at)
		return lo, hi, false, true
	}
	return lo, hi, false, false
}

// PlateBox is what plates and buttons see of an entity: EntityBox, and projectiles, which pistons
// and carts do not take. Their box is taken as centred on their position. Runs: owner of the
// entity's region.
func (s *Host) PlateBox(e *world.Entity) (lo, hi mgl32.Vec3, mob, ok bool) {
	if t, isProjectile := e.Owner().(*Projectile); isProjectile {
		at, half := e.Position(), mgl32.Vec3{t.spec.Width / 2, t.spec.Height / 2, t.spec.Width / 2}
		return at.Sub(half), at.Add(half), false, true
	}
	return s.EntityBox(e)
}

// IsArrow says e is an arrow, what presses wood buttons.
func (s *Host) IsArrow(e *world.Entity) bool {
	t, isProjectile := e.Owner().(*Projectile)
	return isProjectile && t.spec.ID == nameArrow
}

// PistonBox is what pistons see of an entity: EntityBox, falling blocks, experience orbs
// and end crystals. Runs: owner of the entity's region.
func (s *Host) PistonBox(e *world.Entity) (lo, hi mgl32.Vec3, mob, ok bool) {
	switch o := e.Owner().(type) {
	case *EndCrystal:
		// Its definition's pushable has is_pushable_by_piston, so pistons move it, as BDS.
		lo, hi, ok = o.BlastBox()
		return lo, hi, false, ok
	case *FallingBlock:
		lo, hi, ok = o.BuildBox()
		return lo, hi, false, ok
	case *XPOrb:
		lo, hi, ok = o.BlastBox()
		return lo, hi, false, ok
	case *Projectile:
		// Those with minecraft:pushable_by_block, as BDS: all but shulker bullets.
		if o.gone || !o.spec.PushableByBlock {
			return lo, hi, false, false
		}
		lo, hi = o.box(e)
		return lo, hi, false, true
	}
	return s.EntityBox(e)
}

// MovedShape is the box around the collision shape of a block a piston moves, in the
// block's own space; false for a block with no shape, which pushes nothing. Runs: owner of
// the block's region.
func (s *Host) MovedShape(r *world.Region, pos cube.Pos, block uint32) (lo, hi mgl32.Vec3, ok bool) {
	for i, b := range s.shapes().At(r, pos, block) {
		bLo, bHi := mgl32.Vec3{b[0], b[1], b[2]}, mgl32.Vec3{b[3], b[4], b[5]}
		if i == 0 {
			lo, hi = bLo, bHi
			continue
		}
		for a := range 3 {
			lo[a], hi[a] = min(lo[a], bLo[a]), max(hi[a], bHi[a])
		}
	}
	return lo, hi, lo != hi
}

// PistonPush moves an entity a piston runs into, stopped by blocks as BDS's actor move is,
// and throws it when slime pushed it. A player's position is the client's, so the server
// moves it and corrects the client. True for a falling block an arm pushed, which pushes on
// what is behind it. Runs: owner of the entity's region.
func (s *Host) PistonPush(r *world.Region, e *world.Entity, p circuit.Push) bool {
	throw, thrown := mgl32.Vec3{}, p.Launch && p.By.Len() >= 1e-4
	if thrown {
		throw = p.By.Normalize()
	}
	switch o := e.Owner().(type) {
	case *Mob:
		o.pistonPush(r, e, p.By, throw, thrown)
		return false
	case *Player:
		o.pistonPush(r, p.By, throw, thrown)
		return false
	case *Projectile:
		switch {
		case o.gone:
		default:
			o.pistonPush(r, e, p.By)
		}
		return false
	}
	moved, ok := s.clipBoxMove(r, e, p.By)
	if ok {
		e.Apply(world.Movement{Pos: e.Position().Add(moved), Rot: e.Rotation(), OnGround: e.OnGround(), Tick: e.Tick()})
	}
	switch o := e.Owner().(type) {
	case *FallingBlock:
		if thrown {
			o.vel = throw
		}
		return p.Arm
	case *ItemActor:
		if thrown {
			o.vel = throw
			pushed(e, throw)
		}
	case *XPOrb:
		if thrown {
			o.body.vel = throw
			pushed(e, throw)
		}
	case *PrimedTNT:
		if thrown {
			o.vel = throw
		}
	}
	return false
}

// pistonPush moves the mob, stopped by blocks as BDS's actor move is, and only one with
// pushable_by_block, as BDS, whether the arm or a moved block pushes it; slime throws any.
// The mob's body is where it is; the entity follows it at the mob's next Apply.
func (m *Mob) pistonPush(r *world.Region, e *world.Entity, by, throw mgl32.Vec3, thrown bool) {
	if m.gone {
		return
	}
	if thrown {
		m.m.SetVelocity(vec(throw))
	}
	if !m.m.PushableByBlock() {
		return
	}
	moved, ok := m.s.clipBoxMove(r, e, by)
	if !ok {
		return
	}
	if e.Apply(world.Movement{Pos: e.Position().Add(moved), Rot: e.Rotation(), OnGround: e.OnGround(), Tick: e.Tick()}) {
		m.m.SetPos(vec(e.Position()))
	}
}

// clipBoxMove is how far an entity's box gets along by before blocks stop it, axis by axis;
// false when it does not move.
func (s *Host) clipBoxMove(r *world.Region, e *world.Entity, by mgl32.Vec3) (mgl32.Vec3, bool) {
	lo, hi, _, ok := s.PistonBox(e)
	if !ok {
		return mgl32.Vec3{}, false
	}
	var moved mgl32.Vec3
	// A long push, as BDS: the box jumps all but the last
	// pistonPushTail of the way when nothing solid is where it lands, and only that tail
	// runs into blocks. A push of up to about the entity's own size moves through blocks.
	reach := max(hi[0]-lo[0], hi[1]-lo[1])*0.5 + 0.5
	if n := by.Len(); n*n >= reach*reach {
		jump := by.Mul((n - pistonPushTail) / n)
		jLo, jHi := lo.Add(jump), hi.Add(jump)
		if !s.shapes().Blocked(r, jLo, jHi) {
			moved, lo, hi, by = jump, jLo, jHi, by.Sub(jump)
		}
	}
	for axis := range 3 {
		d := s.shapes().Sweep(r, lo, hi, axis, by[axis])
		moved[axis] += d
		lo[axis] += d
		hi[axis] += d
	}
	return moved, moved != (mgl32.Vec3{})
}

// pistonPushTail is how much of a long piston push still runs into blocks, as BDS.
const pistonPushTail = 0.4

// pistonPush moves the player and tells its client where it now is, and how fast it goes
// when slime threw it.
func (p *Player) pistonPush(r *world.Region, by, throw mgl32.Vec3, thrown bool) {
	if p.entity == nil || p.dead() || p.spectating() {
		return
	}
	if thrown {
		p.move.velocity = throw
	}
	moved, ok := p.s.clipBoxMove(r, p.entity, by)
	if !ok {
		return
	}
	rot, onGround, tick := p.entity.Rotation(), p.entity.OnGround(), p.entity.Tick()
	pos := p.entity.Position().Add(moved)
	p.s.handlers.movement(p, world.Movement{Pos: pos, Rot: rot, OnGround: onGround, Tick: tick})
	p.send(&packet.CorrectPlayerMovePrediction{
		PredictionType: packet.PredictionTypePlayer, Position: pos, Delta: p.move.velocity,
		Rotation: mgl32.Vec2{rot.Pitch, rot.Yaw}, OnGround: onGround, Tick: tick,
	})
	p.flush()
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
		if at[0]+itemHalfSize <= x+inset || at[0]-itemHalfSize >= x+1-inset ||
			at[2]+itemHalfSize <= z+inset || at[2]-itemHalfSize >= z+1-inset ||
			at[1]+itemHalfSize <= y+conf.PickupLow+inset || at[1]-itemHalfSize >= y+conf.PickupHigh-inset {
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

// HitTarget is a projectile landing at hit on the target block at pos, for whatever makes
// projectiles: the power the target gives, 0 if the block is not one. Runs: owner of the region.
func (s *Host) HitTarget(r *world.Region, pos cube.Pos, hit mgl32.Vec3, arrow bool) int32 {
	if fn := s.circuits.HitTarget; fn != nil {
		return fn(r, pos, hit, arrow)
	}
	return 0
}

// Dispense fires the dispenser or dropper at pos, as BDS does: a random slot holding
// something; a dropper's goes into a container in front of it if there is one, or stays when that
// has no room, and otherwise the item flies out, with smoke and a click. Nothing to give clicks and
// fails. Items with a behaviour of their own in a dispenser (arrows, buckets and so
// on) are not built, so those fly out too. Runs: owner of the chunk.
func (s *Host) Dispense(r *world.Region, pos cube.Pos, block uint32) {
	c := s.chestAt(r, pos)
	if c == nil || c.machine == nil {
		return
	}
	if c.machine.crafter {
		c.craft(r, pos, block)
		return
	}
	slot := c.randomFullSlot()
	center := blockCenter(pos)
	if slot < 0 {
		playSound(r, pos, soundEvent{name: packet.SoundEventBlockClickFail, pos: center, extra: -1}, nil)
		return
	}
	face, front := s.frontOf(block, pos)
	if !s.dispenseAllowed(r, pos, c, slot, face) {
		playSound(r, pos, soundEvent{name: packet.SoundEventBlockClickFail, pos: center, extra: -1}, nil)
		return
	}
	c.transferRefused = false
	if c.machine.dropper {
		if to, ok := s.machineTargetAt(r, front); ok {
			if it := c.items[slot]; c.giveOne(r, to, it) {
				it.Count--
				c.Inventory(r).SetItem(slot, it)
			} else if c.transferRefused {
				playSound(r, pos, soundEvent{name: packet.SoundEventBlockClickFail, pos: center, extra: -1}, nil)
			}
			return
		}
		if s.dropIntoComposter(r, c, slot, front, face) {
			return
		}
	}
	dir := faceVec(face)
	d := dispense{r: r, c: c, slot: slot, pos: pos, front: front, face: face, dir: dir, at: center.Add(dir.Mul(ejectReach))}
	if !c.machine.dropper && s.dispenseSpecial(d) {
		return
	}
	it := c.items[slot]
	one := it
	one.Count = 1
	d.takeOne()
	if one.Name == nameTNT && !c.machine.dropper && s.rules().TNTExplodes {
		s.dispenseTNT(r, front)
	} else {
		s.eject(r, one, pos, dir, d.at)
	}
	d.smoke()
	d.click()
}

// dispense is one firing of a dispenser or dropper c at pos: the slot it fires from,
// the block in front, which way it faces and where items come out.
type dispense struct {
	r     *world.Region
	c     *Chest
	slot  int
	pos   cube.Pos
	front cube.Pos
	face  cube.Face
	dir   mgl32.Vec3
	at    mgl32.Vec3
}

// shotStart is where a projectile the dispenser shoots starts: at, shotDrop lower.
func (d dispense) shotStart() mgl32.Vec3 {
	at := d.at
	at[1] -= shotDrop
	return at
}

// takeOne takes one item from the slot fired.
func (d dispense) takeOne() {
	it := d.c.items[d.slot]
	it.Count--
	d.c.Inventory(d.r).SetItem(d.slot, it)
}

// mouth is where BDS dispenses from: at, but ejectLow above the bottom of the block when the
// dispenser faces a side.
func (d dispense) mouth() mgl32.Vec3 {
	at := d.at
	if d.dir[1] == 0 {
		at[1] = float32(d.pos[1]) + ejectLow
	}
	return at
}

// smoke shows the dispense smoke on the side fired from.
func (d dispense) smoke() {
	levelEvent(d.r, d.pos, d.mouth(), packet.LevelEventParticlesShoot, int32(d.dir[0])+3*int32(d.dir[2])+4)
}

// click plays the dispense click.
func (d dispense) click() {
	playSound(d.r, d.pos, soundEvent{name: packet.SoundEventBlockClick, pos: blockCenter(d.pos), extra: -1}, nil)
}

// dispenseSpecial runs what a dispenser does with an item that has a behaviour of its
// own: buckets, carts, bone meal, armour (block_dispense_armour.go), fireworks and projectiles. False if the item has none
// here, so it is thrown out.
func (s *Host) dispenseSpecial(d dispense) bool {
	r, c, it := d.r, d.c, d.c.items[d.slot]
	click := false
	switch {
	case c.useBucket(r, d.front, d.slot, d.at, d.pos, d.dir):
	case IsCartItem(it.Name) && s.dispenseCart(r, d.front, d.dir, it.Name):
		d.takeOne()
		click = true
	case it.Name == itemname.BoneMeal:
		s.dispenseBoneMeal(r, c, d.slot, d.front, d.at)
	case s.dispenseShears(d):
	case s.bottleHive(d):
	case s.dispenseArmour(d):
	case s.dispenseFirework(r, d.pos, d.face, d.at, it):
		d.takeOne()
	case dispensedProjectile(it.Name) != "":
		if !s.dispenseProjectile(r, d.pos, d.shotStart(), d.dir, it) {
			// Refused (or no definition): it stays, and nothing more happens.
			return true
		}
		d.takeOne()
	default:
		return false
	}
	d.smoke()
	if click {
		d.click()
	}
	return true
}

// randomFullSlot is a random slot of the machine holding something, each as likely, or
// -1 if all are empty.
func (c *Chest) randomFullSlot() int {
	slot, seen := -1, 0
	for i := range c.machine.size {
		if c.items[i].Empty() {
			continue
		}
		seen++
		if rand.IntN(seen) == 0 { //nolint:gosec // gameplay randomness
			slot = i
		}
	}
	return slot
}

// dropIntoComposter is BDS's dropper facing a composter: it drops nothing, and facing down puts
// one item in if the composter takes it. False if the block in front is no composter, so the
// item is thrown out as usual.
func (s *Host) dropIntoComposter(r *world.Region, c *Chest, slot int, front cube.Pos, face cube.Face) bool {
	if s.farm == nil {
		return false
	}
	b, ok := r.Block(front, 0)
	if !ok || !s.farm.IsComposter(b) {
		return false
	}
	it := c.items[slot]
	if face == cube.FaceDown && s.farm.Compost(r, front, it.Name, 1) == 1 {
		it.Count--
		c.Inventory(r).SetItem(slot, it)
	}
	return true
}

// eject throws stack out of the machine at pos, as BDS's dispenser throws an item.
func (s *Host) eject(r *world.Region, stack ItemStack, pos cube.Pos, dir, at mgl32.Vec3) {
	if dir[1] == 0 {
		at[1] = float32(pos[1]) + ejectLow
	}
	eject := &s.redstone.Get().Dispenser
	speed := eject.Speed + rand.Float32()*eject.SpeedExtra //nolint:gosec // gameplay randomness
	vel := mgl32.Vec3{dir[0] * speed, ejectUp, dir[2] * speed}
	if dir[1] > 0 {
		vel[1] = speed
	}
	for n := range 3 {
		vel[n] += float32(rand.NormFloat64()) * eject.Spread //nolint:gosec // gameplay randomness
	}
	switch {
	case dir[1] == 0:
		at[1] += ejectDropSide
	case dir[1] < 0:
		at[1] = float32(pos[1]) + ejectDownY
	default:
		at[1] += ejectDropVertical
	}
	s.spawnItemFor(r, stack, at, vel, chestPickupDelay, 0)
}

// useBucket is BDS's bucket in a dispenser: a filled one pours at front and an empty one
// takes the source there. The other bucket then goes in the dispenser, or out as an item
// if it is full. False if it did neither, and the bucket is thrown out like any item.
func (c *Chest) useBucket(r *world.Region, front cube.Pos, slot int, at mgl32.Vec3, pos cube.Pos, dir mgl32.Vec3) bool {
	s := c.s
	it := c.items[slot]
	var next string
	extra := int32(machineBucketPour)
	switch it.Name {
	case itemname.Bucket:
		fill, ok := s.takeLiquid(r, front)
		if !ok {
			return false
		}
		next, extra = fill.item, -1
	case itemname.PowderSnowBucket:
		if !s.machinePowderSnow(r, front) {
			return false
		}
		next = itemname.Bucket
	default:
		liq, ok := bucketLiquids[it.Name]
		if !ok || !s.machinePour(r, front, liq) {
			return false
		}
		next = itemname.Bucket
	}
	playSound(r, pos, soundEvent{name: packet.SoundEventBlockClick, pos: at, extra: extra}, nil)
	it.Count--
	c.Inventory(r).SetItem(slot, it)
	if rest := c.Inventory(r).AddItem(ItemStack{Name: next, Count: 1, netID: s.stackIDs.Add(1)}); !rest.Empty() {
		s.eject(r, rest, pos, dir, at)
	}
	return true
}

// machinePour is BDS's pouring with nobody holding the bucket: the liquid goes in at pos,
// which a solid block refuses unless it holds water and water is poured. Not read: the
// nether's rule for water, and items a replaced block drops.
func (s *Host) machinePour(r *world.Region, pos cube.Pos, liq bucketLiquid) bool {
	blocks := s.reg.Blocks
	block, ok := blocks.Block(liq.block)
	if !ok {
		return false
	}
	main, ok := r.Block(pos, 0)
	if !ok {
		return false
	}
	second, ok := r.Block(pos, 1)
	if !ok {
		return false
	}
	props := blocks.Properties(main)
	water := liq.kind == liquid.Water
	if second != blocks.Air() && blocks.Properties(second).Material != registry.MaterialWater {
		return false
	}
	if props.SolidMaterial && (!water || !props.CanContainLiquid) {
		return false
	}
	layer := uint8(0)
	if water && main != blocks.Air() && props.CanContainLiquid {
		layer = 1
	}
	if !r.SetBlock(pos, layer, block) {
		return false
	}
	r.UpdateNeighbours(pos)
	r.ScheduleTick(pos, block, liquid.TickDelay(liq.kind, false), 0)
	return true
}

// machinePowderSnow is BDS's powder snow bucket in a dispenser, which takes the same path as
// a water bucket: powder snow goes in at pos if the block there may be built over, as when a
// player pours it (placePowderSnow). False if it may not go there.
func (s *Host) machinePowderSnow(r *world.Region, pos cube.Pos) bool {
	blocks := s.reg.Blocks
	snow, ok := blocks.Block(blockname.PowderSnow)
	if !ok {
		return false
	}
	target, ok := r.Block(pos, 0)
	return ok && s.game.replaceableIn(s, r, pos, target, snow) && s.placePowderSnow(r, pos, target, snow)
}

// machineTarget is the container a dropper or crafter gives its items to instead of throwing
// them out: the block's in front of it, or that of a cart or boat there. The zero value is none.
type machineTarget struct {
	// chest is a chest, furnace, hopper or other container with slots, pot a decorated pot; one
	// of them is set.
	chest *Chest
	pot   *DecoratedPot
	// at is the block in front.
	at cube.Pos
}

// machineTargetAt is the container a machine facing the block at at gives to, matching BDS:
// the first cart or boat with slots counts when the block itself is no container.
func (s *Host) machineTargetAt(r *world.Region, at cube.Pos) (t machineTarget, ok bool) {
	t.at = at
	if to := s.chestAt(r, at); to != nil && !to.ender {
		t.chest = to
		return t, true
	}
	if t.pot, ok = DecoratedPotAt(r, at); ok {
		return t, true
	}
	// BDS looks around the block's lowest corner, not its middle.
	lo := blockVec(at).Sub(mgl32.Vec3{0.5, 0.5, 0.5})
	ok = s.cartsIn(r, lo, nil, func(to *Chest) bool { t.chest = to; return true })
	return t, ok
}

// giveOne puts one of s into the container, false if it has no room. A hopper that is not
// waiting then waits, as after its first item from another hopper.
func (c *Chest) giveOne(r *world.Region, to machineTarget, s ItemStack) bool {
	if to.pot != nil {
		return to.pot.hopperPut(r, to.at, c.holder(), s)
	}
	if !c.putOne(r, to.chest, s) {
		return false
	}
	if m := to.chest.machine; m != nil && m.hopper && to.chest.cooldown <= 0 {
		to.chest.cooldown = c.s.redstone.Get().Hopper.FirstItemCooldown
	}
	return true
}

// faceVec is a face as a direction.
func faceVec(f cube.Face) mgl32.Vec3 {
	switch f {
	case cube.FaceDown:
		return mgl32.Vec3{0, -1, 0}
	case cube.FaceUp:
		return mgl32.Vec3{0, 1, 0}
	case cube.FaceNorth:
		return mgl32.Vec3{0, 0, -1}
	case cube.FaceSouth:
		return mgl32.Vec3{0, 0, 1}
	case cube.FaceWest:
		return mgl32.Vec3{-1, 0, 0}
	}
	return mgl32.Vec3{1, 0, 0}
}
