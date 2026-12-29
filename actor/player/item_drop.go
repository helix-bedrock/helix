package player

import (
	"math"

	"github.com/helix-bedrock/entity/behavior"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/game/direction"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// A dropped item's numbers, from BDS 1.26.60's drop.
const (
	dropHeightBelowEyes = 0.5
	dropSpeed           = 0.3
	dropSpread          = 0.02
	dropRandomSpeed     = 0.5
	dropRandomUp        = 0.2
	dropPickupDelay     = 10
	dropThrowTime       = 40
)

// worldSlotDrop is the slot of a world action that throws an item out.
const worldSlotDrop = 0

// DropWay is how a player's item goes into the world.
type DropWay uint8

// The ways a player's item goes into the world, as BDS.
const (
	// DropLooking throws it where the player looks, as a drop from the hand or a screen.
	DropLooking DropWay = iota
	// DropAnyWay throws it in any direction, as a player's death does with the inventory.
	DropAnyWay
	// DropFromHand lets it fall from the eyes with a mob's small push, as a player's death
	// does with the held item.
	DropFromHand
)

// DropItemFunc puts a stack the player gave up in the world; false if it
// could not, and the stack goes back to the player. The stack is the
// server's. way is how it goes.
type DropItemFunc func(p *Player, s ItemStack, way DropWay) bool

// dropWay is DropAnyWay when randomly is set, else DropLooking.
func dropWay(randomly bool) DropWay {
	if randomly {
		return DropAnyWay
	}
	return DropLooking
}

// PickUpFunc gives the player an item it touches, once its delays ended.
type PickUpFunc func(p *Player, i *ItemActor)

// vanillaDropItem is BDS's player drop: the swing, then the item from below
// the eyes, thrown as way says.
func vanillaDropItem(p *Player, s ItemStack, way DropWay) bool {
	if s.Empty() || p.entity == nil {
		return false
	}
	r := p.entity.Region()
	if r == nil {
		return false
	}
	i := p.thrownItem(s, way)
	if g := p.s.game; g.itemDropEv.Has() {
		e := ItemDropEvent{Player: p, Item: i}
		g.itemDropEv.fire(&e)
		if e.Cancelled() {
			return false
		}
		if i.stack.Empty() {
			return true
		}
	}
	r.Broadcast(p.eyeBlock(), &packet.Animate{
		ActionType: packet.AnimateActionSwingArm, EntityRuntimeID: p.runtimeID, SwingSource: packet.AnimateSwingSourceDropItem,
	}, p.viewer)
	p.throw(r, i, way)
	return true
}

// thrownItem is s as an item the player throws, not in the world yet.
func (p *Player) thrownItem(s ItemStack, way DropWay) *ItemActor {
	i := p.s.newItem(s, p.dropVelocity(p.entity.Rotation(), way), dropPickupDelay, dropThrowTime)
	i.thrower = behavior.ID(p.uniqueID)
	return i
}

// throw puts a thrown item in the world where the player drops items: BDS starts its bottom
// dropHeightBelowEyes below the eyes, at the eyes when it falls from the hand, and an item's
// position is ItemHalfSize above its bottom.
func (p *Player) throw(r *world.Region, i *ItemActor, way DropWay) {
	pos, rot := p.entity.Position(), p.entity.Rotation()
	pos[1] += ItemHalfSize
	if way != DropFromHand {
		pos[1] -= dropHeightBelowEyes
	}
	r.Add(i.enter(r, pos, rot))
	p.entity.ItemsMoved()
}

// dropVelocity is the velocity BDS gives a dropped item.
func (p *Player) dropVelocity(rot world.Rotation, way DropWay) mgl32.Vec3 {
	switch way {
	case DropFromHand:
		return item.ScatterSpeed(p.rng)
	case DropAnyWay:
		speed := p.rng.Float32() * dropRandomSpeed
		angle := p.rng.Float32() * 2 * math.Pi * direction.UnitsPerRadian
		return mgl32.Vec3{-direction.Sin(angle) * speed, dropRandomUp, direction.Cos(angle) * speed}
	}
	yaw := direction.Units(rot.Yaw)
	pitch := direction.Units(rot.Pitch)
	flat := direction.Cos(pitch) * dropSpeed
	angle := p.rng.Float32() * 2 * math.Pi * direction.UnitsPerRadian
	spread := p.rng.Float32() * dropSpread
	return mgl32.Vec3{
		-direction.Sin(yaw)*flat + direction.Cos(angle)*spread,
		-direction.Sin(pitch) * dropSpeed,
		direction.Cos(yaw)*flat + direction.Sin(angle)*spread,
	}
}

// dropAction is a stack request's drop: the server's stack in the slot the
// server checked, only as many as it holds. BDS clamps a count that is too
// high; Helix refuses the request, since an honest client never sends one.
func (p *Player) dropAction(a *protocol.DropStackRequestAction) (uint8, []slotRef) {
	src, ok := p.validate(a.Source, true)
	if !ok {
		return protocol.ItemStackResponseStatusFailedToValidateSrcSlot, nil
	}
	if !p.abilities.Flag(AbilityDoorsAndSwitches) || !p.mayRemove(src, *src.stack) {
		return protocol.ItemStackResponseStatusCannotDropItem, nil
	}
	// BDS 1.26.60 checks a drop's source before the drop (then with the
	// drop's action): a locked item, in its slot or in the inventory, is refused with Error.
	if itemLocked(*src.stack) {
		return protocol.ItemStackResponseStatusError, nil
	}
	if a.Count == 0 || a.Count > src.stack.Count {
		return protocol.ItemStackResponseStatusInvalidRemovedAmount, nil
	}
	dropped := *src.stack
	dropped.Count = a.Count
	src.stack.Count -= a.Count
	if src.stack.Count == 0 {
		*src.stack = ItemStack{}
	}
	st := &p.requests
	st.drops = append(st.drops, pendingDrop{stack: dropped, randomly: a.Randomly, from: src})
	return protocol.ItemStackResponseStatusOK, []slotRef{src}
}

// spawnDrops throws out what a request that passed dropped. A drop that is refused goes back
// where it came from.
func (p *Player) spawnDrops() {
	st := &p.requests
	for i := range st.drops {
		d := st.drops[i]
		st.drops[i] = pendingDrop{}
		if !p.s.game.sys.DropItem(p, d.stack, dropWay(d.randomly)) {
			// The client threw it out on its screen, so it is sent its items again.
			st.refresh = true
			if inv, slot := p.inventoryOf(d.from); d.from.container == containerCreatedOutput || !p.returnToSlot(inv, slot, d.stack) {
				p.keepItem(d.stack)
			}
		}
	}
	st.drops = st.drops[:0]
}

// dropOrGiveBack drops a stack already out of the inventory. One that cannot
// be dropped goes to the inventory, so no item is lost.
func (p *Player) dropOrGiveBack(s ItemStack, way DropWay) {
	if !p.s.game.sys.DropItem(p, s, way) {
		p.keepItem(s)
	}
}

// returnToSlot returns a stack to the slot of inv it was taken from. False, with nothing
// changed, if the slot does not have the room any more.
func (p *Player) returnToSlot(inv *Inventory, slot int, s ItemStack) bool {
	cur := inv.At(slot)
	switch {
	case cur == nil:
		return false
	case cur.Empty():
		return inv.SetItem(slot, s)
	case !cur.StacksWith(s) || int(cur.Count)+int(s.Count) > int(s.MaxStack(p.s.reg)):
		return false
	}
	s.Count += cur.Count
	return inv.SetItem(slot, s)
}

// giveOrDrop gives the player a stack and drops what does not fit.
func (p *Player) giveOrDrop(s ItemStack) {
	if rest := p.Give(s); !rest.Empty() && !p.s.game.sys.DropItem(p, rest, DropLooking) {
		p.leaveItem(rest)
	}
}

// keepItem gives the player a stack whose drop was refused. What does not fit is put in the
// world without asking anyone again: refusing a drop never destroys the item.
func (p *Player) keepItem(s ItemStack) {
	if rest := p.Give(s); !rest.Empty() {
		p.leaveItem(rest)
	}
}

// leaveItem puts a stack in the world as the player drops one, with no event, swing or
// refusal: the last way to keep an item that has no other place.
func (p *Player) leaveItem(s ItemStack) {
	if p.entity == nil {
		return
	}
	if r := p.entity.Region(); r != nil {
		p.throw(r, p.thrownItem(s, DropLooking), DropLooking)
	}
}

// handleNormalTransaction handles the legacy transaction the client drops a
// held item with (Q): one action takes items from an inventory slot, one
// throws them in the world. BDS checks the slot's old item, balances the two,
// then keeps the items the client named. Helix keeps none of them: only the
// slot and how many are read, and what is dropped comes from the server's
// stack, so its data cannot be forged. Anything else is refused and the
// client is sent the slot back.
func (p *Player) handleNormalTransaction(actions []protocol.InventoryAction) {
	slot, count, ok := p.legacyDrop(actions)
	if ok {
		ok = p.abilities.Flag(AbilityDoorsAndSwitches)
	}
	if ok {
		s := &p.inventory.main[slot]
		if ok = p.mayRemove(slotRef{kind: containerCombined, stack: s}, *s); ok {
			dropped := *s
			dropped.Count = count
			s.Count -= count
			if s.Count == 0 {
				*s = ItemStack{}
			}
			if !p.s.game.sys.DropItem(p, dropped, dropWay(legacyDropRandom(actions))) && !p.returnToSlot(p.Inventory(), slot, dropped) {
				p.keepItem(dropped)
			}
		}
	}
	for _, a := range actions {
		if a.SourceType == protocol.InventoryActionSourceContainer && a.InventorySlot < inventorySize {
			if w, set := a.WindowID.Value(); set && w == protocol.WindowIDInventory {
				p.sendSlot(int(a.InventorySlot))
			}
		}
	}
	p.sendEquipment()
	p.flush()
}

// legacyDrop checks a legacy transaction against the server's items. It
// returns the slot and how many items leave it.
func (p *Player) legacyDrop(actions []protocol.InventoryAction) (slot int, count uint8, ok bool) {
	if len(actions) != 2 {
		return 0, 0, false
	}
	var from, out *protocol.InventoryAction
	for i := range actions {
		switch a := &actions[i]; a.SourceType {
		case protocol.InventoryActionSourceContainer:
			from = a
		case protocol.InventoryActionSourceWorld:
			out = a
		}
	}
	if from == nil || out == nil || out.InventorySlot != worldSlotDrop || from.InventorySlot >= inventorySize {
		return 0, 0, false
	}
	if w, set := from.WindowID.Value(); !set || w != protocol.WindowIDInventory {
		return 0, 0, false
	}
	slot = int(from.InventorySlot)
	s := p.inventory.main[slot]
	// A locked item is never dropped, as from a stack request.
	if s.Empty() || itemLocked(s) || !p.sameAsClient(s, from.OldItem) || out.OldItem.Stack.Count != 0 || out.NewItem.Stack.Count == 0 {
		return 0, 0, false
	}
	left, thrown := from.NewItem.Stack.Count, out.NewItem.Stack.Count
	if left >= uint16(s.Count) || left+thrown != uint16(s.Count) {
		return 0, 0, false
	}
	if t, known := p.s.reg.Items.ByName(s.Name); !known || int32(t.ID) != out.NewItem.Stack.NetworkID {
		return 0, 0, false
	}
	return slot, uint8(thrown), true //nolint:gosec // less than the stack's count
}

// legacyDropRandom reads the world action's random flag.
func legacyDropRandom(actions []protocol.InventoryAction) bool {
	for _, a := range actions {
		if a.SourceType == protocol.InventoryActionSourceWorld {
			flags, _ := a.SourceFlags.Value()
			return flags&1 != 0
		}
	}
	return false
}

// sameAsClient reports whether a stack the client names is the one the server
// has: same item, aux value and count. Its data is never read: nothing takes
// it from the client.
func (p *Player) sameAsClient(s ItemStack, c protocol.ItemInstance) bool {
	t, ok := p.s.reg.Items.ByName(s.Name)
	return ok && int32(t.ID) == c.Stack.NetworkID && uint32(uint16(s.Meta)) == c.Stack.MetadataValue && uint16(s.Count) == c.Stack.Count
}

// tickPickup looks for items and experience orbs the player touches, in BDS's pick-up area:
// its box grown 1 block sideways and half a block up and down. Spectators never pick up.
// Region tick.
func (p *Player) tickPickup() {
	if p.entity == nil || p.Health() <= 0 || p.spectating() {
		return
	}
	r := p.entity.Region()
	if r == nil {
		return
	}
	lo, hi := p.bodyBox()
	reach := mgl32.Vec3{pickupSideways + ItemHalfSize, pickupVertical + ItemHalfSize, pickupSideways + ItemHalfSize}
	lo, hi = lo.Sub(reach), hi.Add(reach)
	p.touching = r.AppendEntitiesIn(p.touching[:0], lo[0], lo[2], hi[0], hi[2])
	for i, e := range p.touching {
		p.touching[i] = nil
		if !p.entity.MaySee(e) {
			continue
		}
		switch o := e.Owner().(type) {
		case *ItemActor:
			if !p.noPickup && !o.taken && o.pickupDelay == 0 && o.throwTime == 0 && o.CanSee(p) && within(e.Position(), lo, hi) {
				p.s.game.sys.PickUp(p, o)
			}
		case *XPOrb:
			if !o.taken && within(orbMiddle(e.Position()), lo, hi) {
				o.touch(r, e, p)
			}
		}
	}
}

// within reports whether at is inside the box lo to hi, its faces left out.
func within(at, lo, hi mgl32.Vec3) bool {
	for i := range at {
		if at[i] <= lo[i] || at[i] >= hi[i] {
			return false
		}
	}
	return true
}

// CanPickUp reports whether the player picks up items it touches. Runs: the player's region.
func (p *Player) CanPickUp() bool { return !p.noPickup }

// SetCanPickUp sets whether the player picks up items it touches, as it does when it joins.
// Runs: the player's region.
func (p *Player) SetCanPickUp(on bool) { p.noPickup = !on }

// How far past the player's box it picks up items and experience orbs.
const (
	pickupSideways = 1
	pickupVertical = 0.5
)

// vanillaPickUp is BDS's item touch and take: nothing without room, what
// fits goes to the offhand and the inventory, the rest stays in the world. A
// creative player's rest is thrown away.
func vanillaPickUp(p *Player, i *ItemActor) {
	if !p.creative() && !p.inventory.canAdd(p.s.reg, i.stack) && !p.offhandTakes(i.stack) {
		return
	}
	// An item no region holds is not taken, so nothing is given for it.
	if i.taken || i.entity.Region() == nil {
		return
	}
	if ev := &p.s.game.pickupEv; ev.Has() {
		e := ItemPickupEvent{Player: p, Item: i}
		ev.fire(&e)
		if e.Cancelled() || i.taken || i.entity.Region() == nil || i.stack.Empty() {
			return
		}
	}
	rest := p.Give(i.stack)
	if !rest.Empty() && !p.creative() {
		if rest.Count == i.stack.Count {
			return
		}
		i.stack.Count = rest.Count
		i.showCount()
		return
	}
	i.taken = true
	i.entity.Send(&packet.TakeItemActor{ItemEntityRuntimeID: i.entity.RuntimeID(), TakerEntityRuntimeID: p.runtimeID})
	i.entity.ItemsMoved()
	i.entity.Remove()
}

// offhandTakes reports whether the offhand can hold more of s, as BDS's
// canStackInOffhand.
func (p *Player) offhandTakes(s ItemStack) bool {
	off := p.inventory.offhand[0]
	return !off.Empty() && off.StacksWith(s) && off.Count < s.MaxStack(p.s.reg) && s.Damage() == 0
}

// Give puts a stack in the player's offhand and inventory, as BDS does when
// it picks up an item, tells the client, and returns what did not fit. Runs:
// owner of the player's entity.
func (p *Player) Give(s ItemStack) ItemStack {
	if p.entity != nil {
		p.entity.ItemsMoved()
	}
	if p.offhandTakes(s) {
		off := &p.inventory.offhand[0]
		moved := min(s.MaxStack(p.s.reg)-off.Count, s.Count)
		off.Count += moved
		s.Count -= moved
		p.sendOffhand()
	}
	if s.Count == 0 {
		p.sendEquipment()
		p.flush()
		return ItemStack{}
	}
	rest := p.inventory.add(p.s.reg, s, func() int32 { return p.s.stackIDs.Add(1) }, p.sendSlot)
	p.syncStorage()
	p.sendEquipment()
	p.flush()
	return rest
}

// sendSlot sends an inventory slot as the server has it.
func (p *Player) sendSlot(i int) {
	// A storage item put in gets its ID before the slot is sent.
	p.syncStorageIDs()
	p.Inventory().SendSlot(p, i, false)
}

// sendEquipment shows the players who see this one what it holds, if that
// changed.
func (p *Player) sendEquipment() {
	p.awardFroglights()
	if p.armorChanged() {
		p.awardNetherite()
		p.showArmor()
	}
	if p.offhandChanged() {
		p.showOffhand()
	}
	inv := &p.inventory
	held := inv.Held()
	if p.entity == nil || (held.NetID == p.shownHeld.NetID && held.Count == p.shownHeld.Count && inv.held == p.shownSlot) {
		return
	}
	p.shownHeld, p.shownSlot = held, inv.held
	r := p.entity.Region()
	if r == nil {
		return
	}
	r.Broadcast(p.eyeBlock(), &packet.MobEquipment{
		EntityRuntimeID: p.runtimeID, NewItem: held.NetworkShown(p.s.reg), InventorySlot: inv.held, HotBarSlot: inv.held, WindowID: protocol.WindowIDInventory,
	}, p.viewer)
}

// offhandChanged reports whether the offhand item differs from what those who see the
// player were last shown.
func (p *Player) offhandChanged() bool {
	off := &p.inventory.offhand[0]
	return off.NetID != p.shownOffhand.NetID || off.Count != p.shownOffhand.Count
}

// offhandEquipment is the offhand item as those who see the player get it, as BDS
// sends a change of that slot: slots 0 in the offhand window.
func (p *Player) offhandEquipment() *packet.MobEquipment {
	return &packet.MobEquipment{EntityRuntimeID: p.runtimeID, NewItem: p.inventory.offhand[0].NetworkShown(p.s.reg), WindowID: protocol.WindowIDOffHand}
}

// showOffhand shows those who see the player its offhand item. Its own client has it
// from its inventory.
func (p *Player) showOffhand() {
	p.shownOffhand = p.inventory.offhand[0]
	if p.entity != nil {
		p.entity.Send(p.offhandEquipment())
	}
}

// armorChanged reports whether what the player wears differs from what those who see
// it were last shown.
func (p *Player) armorChanged() bool {
	for i := range p.inventory.armor {
		if p.inventory.armor[i].NetID != p.shownArmor[i] {
			return true
		}
	}
	return false
}

// armorEquipment is what the player wears as those who see it get it, as BDS's mob
// sends its armour: every piece in one packet.
func (p *Player) armorEquipment() *packet.MobArmourEquipment {
	a, reg := &p.inventory.armor, p.s.reg
	return &packet.MobArmourEquipment{
		EntityRuntimeID: p.runtimeID, Helmet: a[0].NetworkShown(reg), Chestplate: a[1].NetworkShown(reg),
		Leggings: a[2].NetworkShown(reg), Boots: a[3].NetworkShown(reg), Body: a[4].NetworkShown(reg),
	}
}

// showArmor shows those who see the player what it wears. Its own client has it from
// its inventory.
func (p *Player) showArmor() {
	for i := range p.inventory.armor {
		p.shownArmor[i] = p.inventory.armor[i].NetID
	}
	if p.entity != nil {
		p.entity.Send(p.armorEquipment())
	}
}
