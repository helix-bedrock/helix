package player

import (
	"maps"
	"math/rand/v2"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/block/circuit"
	"github.com/helix-bedrock/helix/game/container"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/internal/nbtnum"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"
)

// Chest rules from BDS 1.26.60.
const (
	// chestSize is one chest's slots; a double chest is two, the lead's first.
	chestSize = 27
	// chestEventOpen is the BlockEvent saying how a chest's lid stands.
	chestEventOpen = 1
	// chestEventResend is how often, in ticks, an open chest says so again.
	chestEventResend = 80
	// chestLidSpeed is how far the lid moves per tick, 0 to 1.
	chestLidSpeed = 0.1
	// chestLidCloseSound is where a closing lid makes its sound.
	chestLidCloseSound = 0.5
	// chestViewRange is how far a player may be from an open chest.
	chestViewRange = 12
	// Thrown items land inside the block's middle, moving a little and upward.
	chestThrowInset  = 0.1
	chestThrowSpan   = 0.8
	chestThrowSpeed  = 0.05
	chestThrowUp     = 0.2
	chestPickupDelay = 10
)

// Kinds of chest. Only chests of one kind pair.
const (
	chestNone int8 = iota - 1
	chestPlain
	chestTrapped
	chestCopper
	chestEnder
	chestMachine
	chestShulker
)

// Chest is a chest's block entity: its items, who has it open and which chest it
// is paired with. A double chest is two of these, the lead holding the first half.
// An ender chest is one too, with the same lid and rules, but it never pairs and its
// viewers each see their own items, which are kept on the player. Runs: owner of its
// chunk.
type Chest struct {
	s     *Host
	pos   cube.Pos
	ender bool
	// cart is the minecart holding these slots, if no block does; boat the chest boat.
	cart *Minecart
	boat *Boat
	// shulker says this is a shulker box: a chest that never pairs, whose lid opens
	// towards facing and whose items leave with the dropped box.
	shulker bool
	facing  uint8
	// machine says this is a hopper, dispenser or dropper rather than a chest: the
	// same slots and window, without a lid or a partner.
	machine *machineSpec
	// furnace is a furnace's, blast furnace's or smoker's own part.
	furnace *Furnace
	// brewing is a brewing stand's own part.
	brewing *BrewingStand
	// hopper is when a hopper moves items next.
	hopper container.Hopper
	// fromCart is if a hopper's last move took an item from a chest cart or chest boat.
	fromCart bool
	// transferRefused is set when a listener cancels a move out of these slots
	// (ContainerTransferEvent), for a dropper, which then keeps the item.
	transferRefused bool
	// crafter is a crafter's turned off slots, and crafting how long it still shows that it
	// crafted.
	crafter  container.Crafter
	crafting int32
	items    [chestSize]ItemStack
	// cold means the items are on disk only, coldSlots what is kept of each for
	// comparators, idle the cooling rounds since the chest was last used
	// (container_coldchest.go).
	cold      bool
	idle      uint8
	coldSlots [chestSize]coldSlot
	// warming is a read of the items on a worker under way (warmLater), coldGen counts
	// the times the chest went cold so a read from an earlier time is not applied, and
	// waiters run once the items are back.
	warming bool
	warmAt  int64 // the world tick the read was asked at
	coldGen uint32
	waiters []func(*world.Region)
	// boxHeld is where a cold box placed from an item finds its items: the item's stored
	// contents, never read until something uses them (player_held_chest.go).
	boxHeld *item.Contents
	// saved keeps the other fields of the saved chest (CustomName, LootTable...),
	// written back as they were.
	saved map[string]any
	// lead says this half comes first; a chest with no partner is its own lead.
	lead bool
	// paired means partner is the other half. pending means partner was loaded
	// from the save and is not linked yet, unpaired that it was paired once.
	paired, pending, unpaired bool
	partner                   cube.Pos
	findable                  bool
	// changed means the client must be told at the next tick.
	changed bool
	// viewers have this chest open, on the lead only.
	viewers []*Player
	// ageing is set while a copper chest's block changes its oxidation stage or wax, so
	// the chest and what is in it stay.
	ageing bool
	// mobViewers counts the mobs holding this chest open, on the lead only.
	mobViewers int32
	// open is the lid's goal, lid how far it stands, resend the ticks since the
	// last BlockEvent.
	open   bool
	lid    float32
	resend int32
	// pushed is a shulker box's list of the entities near its lid, kept between ticks.
	pushed []*world.Entity
	// inv wraps this chest's slots; whole wraps both halves of a double chest, on the
	// lead, made for wholeOf.
	inv, whole *Inventory
	wholeOf    *Chest
	// chunk is the chunk the chest is in, to save it when a slot changes.
	chunk world.ChunkHandle
}

// BindBlockEntity keeps the chunk the chest is in.
func (c *Chest) BindBlockEntity(h world.ChunkHandle) { c.chunk = h }

// chestHolder holds one chest's own slots.
type chestHolder struct{ *Chest }

// Viewers are the players with the chest open; the lead keeps them.
func (c chestHolder) Viewers() []*Player { return c.viewers }

// Changed saves the chest. A cart's or boat's slots are saved with it.
func (c chestHolder) Changed(int) {
	switch {
	case c.cart != nil && c.cart.entity != nil:
		c.cart.entity.ItemsMoved()
	case c.boat != nil && c.boat.entity != nil:
		c.boat.entity.ItemsMoved()
	default:
		c.chunk.Changed()
	}
}

// Inventory returns the chest's slots: both halves of a double chest from either half,
// the lead's first. Nil for an ender chest, whose slots are each player's
// ([Player.EnderChest]). Runs: owner of the chunk.
func (c *Chest) Inventory(r *world.Region) *Inventory {
	if c.ender {
		return nil
	}
	lead, follower := c.halves(r)
	lead.used()
	if follower == nil {
		return lead.ownInventory()
	}
	follower.used()
	if lead.whole == nil || lead.wholeOf != follower {
		lead.whole = container.New(inventoryConfig{
			Server: slotServer{c.s}, Kind: ContainerChest, Slots: [2][]ItemStack{lead.items[:], follower.items[:]},
			Holder: doubleHolder{lead: lead, follower: follower},
		})
		lead.wholeOf = follower
	}
	return lead.whole
}

// ownInventory is this half's slots alone.
func (c *Chest) ownInventory() *Inventory {
	if c.inv == nil {
		c.inv = container.New(inventoryConfig{Server: slotServer{c.s}, Kind: c.Kind(), Slots: [2][]ItemStack{c.items[:c.halfSize()]}, Holder: chestHolder{c}})
	}
	return c.inv
}

// Kind returns what the chest is: a chest, ender chest, shulker box, hopper, dispenser,
// dropper or crafter, or a cart's slots.
func (c *Chest) Kind() ContainerKind {
	switch {
	case c.ender:
		return ContainerEnderChest
	case c.shulker:
		return ContainerShulkerBox
	case c.cart != nil && c.machine != nil && c.machine.hopper:
		return ContainerHopperMinecart
	case c.cart != nil:
		return ContainerChestMinecart
	case c.boat != nil:
		return ContainerChestBoat
	case c.machine == nil:
		return ContainerChest
	case c.machine.hopper:
		return ContainerHopper
	case c.machine.dropper:
		return ContainerDropper
	case c.machine.crafter:
		return ContainerCrafter
	case c.machine.furnace != nil:
		return c.machine.furnace.Kind
	case c.machine.brewing:
		return ContainerBrewingStand
	case c.machine.barrel:
		return ContainerBarrel
	}
	return ContainerDispenser
}

// chestAt returns the chest at pos if there is one in this region.
func (s *Host) chestAt(r *world.Region, pos cube.Pos) *Chest {
	be, ok := r.BlockEntity(pos)
	if !ok {
		return nil
	}
	c, _ := be.(*Chest)
	return c
}

// BlockEntityRemoved takes a broken chest apart from its partner and throws its
// half of the items.
func (c *Chest) BlockEntityRemoved(r *world.Region, pos cube.Pos) {
	if c.boxHeld == nil {
		c.Warm(pos) // its stored compound is still on disk until the chunk saves again
	}
	c.pos = pos
	if c.shulker {
		c.closeViewers(r)
		return
	}
	c.unpair(r)
	c.closeViewers(r)
	if c.furnace != nil {
		c.furnaceBroken(r, pos)
	}
	// A generated container broken unopened spills its loot, as BDS rolls the table
	// before dropping the contents.
	c.unpackLoot(nil)
	items := c.items[:]
	if g := c.s.game; !c.ender && g.chestSpillEv.Has() {
		e := ChestSpillEvent{Region: r, Chest: c, Pos: pos, Items: slices.Clone(items)}
		g.chestSpillEv.fire(&e)
		items = e.Items
		if e.Cancelled() {
			items = nil
		}
	}
	c.s.spillSlots(r, items, blockVec(pos), true, chestPickupDelay)
	c.items = [chestSize]ItemStack{}
}

// BlockEntityMoving closes the chest on everyone who has it open as a piston takes it:
// their windows would stand at a block that is no longer there. Its slots and pairing
// go along as they are, so a push costs no save and load however much it holds.
func (c *Chest) BlockEntityMoving(r *world.Region, from cube.Pos) {
	c.pos = from
	c.closeViewers(r)
}

// BlockEntityMoved keeps the chest's new position once it is set down. A partner left
// behind is dropped by the chest's next pair check.
func (c *Chest) BlockEntityMoved(_ *world.Region, to cube.Pos) { c.pos = to }

// spillSlots drops the slots of a broken container, each slot as one whole item, so
// a slot of 63 ends as one item of 63. Every container spills through it: chests,
// barrels, hoppers, dispensers, droppers, crafters, furnaces and carts.
//
// Lenient where the lead says so (2026-11-08): BDS 1.26.60's container drop
// throws chests, barrels, shulker boxes and hoppers in piles of 10 to
// 30 (their breaks pass 1; the furnace's passes 0), yet in game BDS ends with one
// stack and Helix's piles stayed apart, so every slot drops whole as a furnace's do.
// With scatter, as a block's drop, each slot lands at its own place inside the block
// at origin's corner with a little speed, upward; without, all land at origin, still.
func (s *Host) spillSlots(r *world.Region, items []ItemStack, origin mgl32.Vec3, scatter bool, pickupDelay int32) {
	for _, it := range items {
		if it.Empty() {
			continue
		}
		at, vel := origin, mgl32.Vec3{}
		if scatter {
			at = origin.Add(mgl32.Vec3{chestThrowOffset(r.Rand()), chestThrowOffset(r.Rand()), chestThrowOffset(r.Rand())})
			vel = mgl32.Vec3{chestThrowDrift(r.Rand()), chestThrowDrift(r.Rand()) + chestThrowUp, chestThrowDrift(r.Rand())}
		}
		s.spawnItemFor(r, it, at, vel, pickupDelay, 0)
	}
}

// chestThrowOffset is how far along an axis of its block a dropped slot lands.
func chestThrowOffset(rnd *rand.Rand) float32 {
	return rnd.Float32()*chestThrowSpan + chestThrowInset
}

// chestThrowDrift is its speed along an axis.
func chestThrowDrift(rnd *rand.Rand) float32 {
	return float32(rnd.NormFloat64()) * chestThrowSpeed
}

// TickBlockEntity is BDS's chest tick: tell clients of changes, keep the pair
// right, and move the lid with its sounds.
func (c *Chest) TickBlockEntity(r *world.Region, pos cube.Pos) {
	c.pos = pos
	if c.changed {
		c.changed = false
		r.SendBlockEntity(pos)
	}
	if c.machine != nil {
		if c.machine.hopper {
			c.tickHopper(r, pos, int(c.s.redstone.Get().Hopper.ChainDepth))
		}
		if c.machine.crafter {
			c.tickCrafter(r, pos)
		}
		if c.furnace != nil {
			c.tickFurnace(r, pos)
		}
		if c.brewing != nil {
			c.tickBrewing(r, pos)
		}
		return
	}
	if !c.shulker {
		c.tickPair(r)
	}
	if c.open {
		c.resend++
		if c.resend >= chestEventResend {
			c.resend = 0
			c.blockEvent(r)
		}
		if c.lid == 0 {
			c.lidSound(r, c.openSound())
		}
	}
	was := c.lid
	switch {
	case c.open && was < 1:
		c.lid = min(was+c.lidSpeed(), 1)
	case !c.open && was > 0:
		c.lid = was - c.lidSpeed()
		if was >= chestLidCloseSound && c.lid < chestLidCloseSound {
			c.lidSound(r, c.closeSound())
		}
		if c.lid < 0 {
			c.lid = 0
		}
	}
	if c.shulker && c.lid != 0 {
		c.shulkerPush(r, pos, was)
	}
}

// openSound is the sound of the lid starting to open.
func (c *Chest) openSound() string {
	if c.shulker {
		return packet.SoundEventShulkerBoxOpen
	}
	if c.ender {
		return packet.SoundEventEnderChestOpen
	}
	return packet.SoundEventChestOpen
}

// closeSound is the sound of the lid closing.
func (c *Chest) closeSound() string {
	if c.shulker {
		return packet.SoundEventShulkerBoxClosed
	}
	if c.ender {
		return packet.SoundEventEnderChestClosed
	}
	return packet.SoundEventChestClosed
}

// lidSound plays a lid's sound at the middle of the whole chest.
func (c *Chest) lidSound(r *world.Region, sound string) {
	at := blockVec(c.pos)
	if c.paired {
		at[0] = (at[0] + float32(c.partner[0])) / 2
		at[2] = (at[2] + float32(c.partner[2])) / 2
	}
	block, ok := r.Block(c.pos, 0)
	if !ok {
		return
	}
	playSound(r, c.pos, c.s.blockSound(sound, at.Add(mgl32.Vec3{0.5, 0.5, 0.5}), block), nil)
}

// blockEvent tells the players near how the lid stands.
func (c *Chest) blockEvent(r *world.Region) {
	if c.cart != nil || c.boat != nil {
		return
	}
	if c.machine != nil {
		return
	}
	r.Broadcast(c.pos, &packet.BlockEvent{
		Position:  blockPos(c.pos),
		EventType: chestEventOpen, EventData: int32(nbtnum.Bool(c.open)),
	}, nil)
}

// ChestSpillEvent is a chest's items about to be thrown out because its block went.
// Change Items to decide what comes out; cancelling means nothing does. Either way the
// chest's items are gone. An ender chest has none, so it never fires for one.
type ChestSpillEvent struct {
	Cancellable
	Region *world.Region
	Chest  *Chest
	Pos    cube.Pos
	Items  []ItemStack
}

// OnChestSpill listens to chests about to throw out their items.
func OnChestSpill(s *Setup, fn func(e *ChestSpillEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.chestSpillEv, fn, p, opts...)
}

// ChestAt returns the chest, ender chest, shulker box, hopper, dispenser, dropper or
// crafter at pos, nil if none is there. Runs: owner
// of the chunk.
func (s *Host) ChestAt(r *world.Region, pos cube.Pos) *Chest { return s.chestAt(r, pos) }

// WithChest runs fn on the owner of the chest at pos in the dimension, loading its
// chunk; c is nil if no chest is there. Runs: anywhere.
func (s *Host) WithChest(d *world.Dimension, pos cube.Pos, fn func(r *world.Region, c *Chest)) {
	d.RunAt(mcdb.ChunkPos{int32(pos[0] >> 4), int32(pos[2] >> 4)}, func(r *world.Region) { //nolint:gosec // chunk coordinates fit int32
		fn(r, s.chestAt(r, pos))
	})
}

// Overworld returns the overworld.
func (s *Host) Overworld() *world.Dimension { return s.overworld }

// Registry is the server's frozen registry: blocks, items, biomes, entity types. Runs:
// anywhere.
func (s *Host) Registry() *registry.Registry { return s.reg }

// Nether returns the Nether, nil when the server has none.
func (s *Host) Nether() *world.Dimension { return s.nether }

// End returns the End, nil when the server has none.
func (s *Host) End() *world.Dimension { return s.end }

// Pos returns where the chest is.
func (c *Chest) Pos() cube.Pos { return c.pos }

// Ender reports whether this is an ender chest. Its items are each player's: see
// Player.EnderChest.
func (c *Chest) Ender() bool { return c.ender }

// Name returns the chest's custom name, empty if it has none.
func (c *Chest) Name() string {
	name, _ := c.saved[nbtkey.CustomName].(string)
	return name
}

// SetName sets the custom name of the whole chest; empty removes it. Anyone with it
// open has the window opened again, because a client reads the name only on opening.
func (c *Chest) SetName(r *world.Region, name string) {
	lead, follower := c.halves(r)
	for _, half := range [...]*Chest{lead, follower} {
		if half == nil {
			continue
		}
		if half.saved == nil {
			half.saved = map[string]any{}
		}
		if name == "" {
			delete(half.saved, nbtkey.CustomName)
		} else {
			half.saved[nbtkey.CustomName] = name
		}
		half.changed = false
		r.SendBlockEntity(half.pos)
		r.SaveBlockEntity(half.pos)
	}
	for _, v := range lead.viewers {
		if v.entity != nil && v.entity.Region() == r {
			v.reopenChest(r, c)
		}
	}
}

// ComparatorSignal is what a comparator reads from the chest: how full it and its
// other half are. An ender chest's items belong to players, so it reads as empty.
func (c *Chest) ComparatorSignal(r *world.Region, _ cube.Pos) int32 {
	if c.machine != nil && c.machine.crafter {
		return c.crafter.Signal(c.items[:])
	}
	c.unpackHalves(r, nil)
	if lead, follower := c.halves(r); lead.cold || follower != nil && follower.cold {
		return coldSignal(lead, follower)
	}
	var sum circuit.ContainerSum
	inv := c.Inventory(r)
	for slot := range inv.Size() {
		it := inv.At(slot)
		maxStack := 0
		if t, ok := c.s.reg.Items.ByName(it.Name); ok {
			maxStack = int(t.MaxStack)
		}
		sum.Add(int(it.Count), maxStack)
	}
	return sum.Signal(inv.Size())
}

// Barrels: a 27 slot container with no lid to block, saved as "Barrel" with its Items like a
// chest. Placing faces it by BDS's look_facing rule (helix-data's placement table). While
// anyone has it open it shows open_bit, set with the barrel's open sound at the block's middle
// when the first viewer opens it and back with the close sound when the last one leaves; hoppers
// and comparators see it as any container.
//
// Not checked against BDS 1.26.60's BarrelBlockActor: the open_bit and the
// sounds follow what the game is known to do; the sound position and whether BDS also sends a
// BlockEvent were not read.

// Barrel numbers and names.
const (
	barrelSize = 27
)

// barrelOpen sets a barrel's open_bit, with its sound, when it opens or closes.
func (c *Chest) barrelOpen(r *world.Region, open bool) {
	if c.machine == nil || !c.machine.barrel {
		return
	}
	blocks := c.s.reg.Blocks
	b, ok := r.Block(c.pos, 0)
	if !ok || blocks.Name(b) != blockname.Barrel {
		return
	}
	states := maps.Clone(blocks.States(b))
	states[statename.OpenBit] = nbtnum.Bool(open)
	id, ok := blocks.StateID(blockname.Barrel, states)
	if !ok {
		return
	}
	if id != b {
		r.SetBlock(c.pos, 0, id)
	}
	sound := packet.SoundEventBarrelClose
	if open {
		sound = packet.SoundEventBarrelOpen
	}
	playSound(r, c.pos, c.s.blockSound(sound, blockCenter(c.pos), id), nil)
}
