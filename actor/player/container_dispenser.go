package player

import (
	"math/rand/v2"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/actor/mob/wither"
	"github.com/helix-bedrock/helix/block/liquid"
	"github.com/helix-bedrock/helix/game/gameevent"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// Where a dispenser and a dropper put what leaves them, and how fast.
const (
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
)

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
	if !c.machine.dropper {
		c.unpackLoot(nil) // BDS rolls a dispenser's loot as it fires, a dropper's not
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

// swapOne takes one item from the slot fired and puts into in the dispenser for it; what does
// not fit is thrown out.
func (d dispense) swapOne(into ItemStack) {
	s := d.c.s
	d.takeOne()
	if rest := d.c.Inventory(d.r).AddItem(s.freshStack(into)); !rest.Empty() {
		s.eject(d.r, rest, d.pos, d.dir, d.at)
	}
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
// own: buckets, carts, bone meal, wither skulls, armour (block_dispense_armour.go), fireworks and projectiles. False if the item has none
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
	case s.dispenseBottle(d):
	case s.dispenseWitherSkull(d):
	case s.dispenseArmour(d):
	case s.dispenseFirework(r, d.pos, d.face, d.at, it):
		d.takeOne()
	case shoots(it.Name):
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
	if rest := c.Inventory(r).AddItem(ItemStack{Name: next, Count: 1, NetID: s.stackIDs.Add(1)}); !rest.Empty() {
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
	r.ScheduleTick(pos, block, liquid.TickDelay(liq.kind, r.Dimension().ID()), 0)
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
	// chest is a chest, furnace, hopper or other container, slots a block with slots of its
	// own; one of them is set.
	chest *Chest
	slots slotBlock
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
	if t.slots = slotBlockAt(r, at); t.slots != nil {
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
	if to.slots != nil {
		return c.s.putInSlots(r, to.at, to.slots, c.holder(), s)
	}
	if !c.putOne(r, to.chest, s) {
		return false
	}
	if m := to.chest.machine; m != nil && m.hopper {
		to.chest.hopper.WaitIfReady(c.s.redstone.Get().Hopper.FirstItemCooldown)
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

// dispensedSkullYaw is how far a wither skull a dispenser puts down is turned, in degrees: always the
// same, whichever way the dispenser faces.
const dispensedSkullYaw = 270

// dispenseWitherSkull is BDS's dispense of a wither skeleton skull: when the block in front is air and
// one of the places of a wither's body ([wither.Body]), the skull goes there, standing on the floor,
// and builds the wither it may complete; the click plays and the place shows there. False leaves the
// skull to the other dispenses.
func (s *Host) dispenseWitherSkull(d dispense) bool {
	r := d.r
	if d.c.items[d.slot].Name != blockname.WitherSkeletonSkull {
		return false
	}
	name := s.blockNames(r)
	if name(d.front) != blockname.Air || !wither.Body(name, isSoulGround, d.front) {
		return false
	}
	skull, ok := s.reg.Blocks.Block(blockname.WitherSkeletonSkull)
	if !ok {
		return false
	}
	skull = s.withState(skull, statename.FacingDirection, int32(cube.FaceUp))
	if !r.SetBlock(d.front, 0, skull) {
		return false
	}
	r.UpdateNeighbours(d.front)
	e := &skullEntity{s: s, skullType: skullTypes[blockname.WitherSkeletonSkull], rotation: dispensedSkullYaw}
	if r.SetBlockEntity(d.front, e) {
		r.SendBlockEntity(d.front)
	}
	d.takeOne()
	s.buildWither(r, d.front)
	playSound(r, d.front, soundEvent{name: packet.SoundEventBlockClick, pos: blockCenter(d.front), extra: -1}, nil)
	s.postBlockGameEvent(r, gameevent.BlockPlace, d.front, nil, skull, true)
	return true
}
