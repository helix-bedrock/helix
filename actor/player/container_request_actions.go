package player

import (
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/protocol"
)

// transfer moves count items from src to dst (take and place), as BDS's
// transfer: never to the created output or the same slot, only as many
// as the source has, into an empty slot or onto the same item, never past
// the item's stack size.
func (p *Player) transfer(count byte, srcInfo, dstInfo protocol.StackRequestSlotInfo) (uint8, []slotRef) {
	if dstInfo.Container.ContainerID == containerCreatedOutput {
		return protocol.ItemStackResponseStatusDstContainerEqualToCreatedOutputContainer, nil
	}
	src, ok := p.validate(srcInfo, true)
	if !ok {
		return protocol.ItemStackResponseStatusFailedToValidateSrcSlot, nil
	}
	dst, ok := p.validate(dstInfo, false)
	if !ok {
		return protocol.ItemStackResponseStatusFailedToValidateDstSlot, nil
	}
	if sameSlot(src, dst) {
		return protocol.ItemStackResponseStatusDstContainerAndSlotEqualToSrcContainerAndSlot, nil
	}
	if count == 0 || count > src.stack.Count {
		return protocol.ItemStackResponseStatusError, nil
	}
	moved := *src.stack
	moved.Count = count
	if !p.mayRemove(src, *src.stack) || !p.mayPlace(dst, moved) {
		return protocol.ItemStackResponseStatusCannotPlaceItem, nil
	}
	max := moved.MaxStack(p.s.reg)
	switch {
	case dst.stack.Empty():
		if count > max {
			return protocol.ItemStackResponseStatusCannotPlaceItem, nil
		}
		if count == src.stack.Count {
			// The whole stack moves and keeps its ID.
			*dst.stack, *src.stack = *src.stack, ItemStack{}
			return protocol.ItemStackResponseStatusOK, []slotRef{src, dst}
		}
		moved.NetID = p.s.stackIDs.Add(1)
		*dst.stack = moved
	case !oneItemSlot(dst.kind) && dst.stack.StacksWith(moved) && int(dst.stack.Count)+int(count) <= int(max):
		dst.stack.Count += count
	default:
		return protocol.ItemStackResponseStatusCannotPlaceItem, nil
	}
	src.stack.Count -= count
	if src.stack.Count == 0 {
		*src.stack = ItemStack{}
	}
	return protocol.ItemStackResponseStatusOK, []slotRef{src, dst}
}

// swap exchanges two slots' stacks, as BDS's swap: both may be taken out
// and put in the other's slot.
func (p *Player) swap(srcInfo, dstInfo protocol.StackRequestSlotInfo) (uint8, []slotRef) {
	if dstInfo.Container.ContainerID == containerCreatedOutput {
		return protocol.ItemStackResponseStatusDstContainerEqualToCreatedOutputContainer, nil
	}
	src, ok := p.validate(srcInfo, true)
	if !ok {
		return protocol.ItemStackResponseStatusFailedToValidateSrcSlot, nil
	}
	dst, ok := p.validate(dstInfo, true)
	if !ok {
		return protocol.ItemStackResponseStatusFailedToValidateDstSlot, nil
	}
	if sameSlot(src, dst) {
		return protocol.ItemStackResponseStatusDstContainerAndSlotEqualToSrcContainerAndSlot, nil
	}
	a, b := *src.stack, *dst.stack
	if src.dynamic != 0 && src.dynamic == dst.dynamic {
		// Two slots of one storage item: what it holds stays the same, so its rules
		// still hold.
		*src.stack, *dst.stack = b, a
		return protocol.ItemStackResponseStatusOK, []slotRef{src, dst}
	}
	if !p.mayRemove(src, a) || !p.mayRemove(dst, b) || !p.mayPlace(dst, a) || !p.mayPlace(src, b) {
		return protocol.ItemStackResponseStatusCannotSwapItem, nil
	}
	*src.stack, *dst.stack = b, a
	return protocol.ItemStackResponseStatusOK, []slotRef{src, dst}
}

// destroy deletes items, which BDS allows only in creative.
func (p *Player) destroy(count byte, srcInfo protocol.StackRequestSlotInfo) (uint8, []slotRef) {
	src, ok := p.validate(srcInfo, true)
	if !ok {
		return protocol.ItemStackResponseStatusFailedToValidateSrcSlot, nil
	}
	if !p.creative() || !p.mayRemove(src, *src.stack) {
		return protocol.ItemStackResponseStatusCannotDestroyItem, nil
	}
	// The same check as a drop's (with the destroy action): no locked item.
	if itemLocked(*src.stack) {
		return protocol.ItemStackResponseStatusError, nil
	}
	if count == 0 || count > src.stack.Count {
		return protocol.ItemStackResponseStatusInvalidRemovedAmount, nil
	}
	src.stack.Count -= count
	if src.stack.Count == 0 {
		*src.stack = ItemStack{}
	}
	return protocol.ItemStackResponseStatusOK, []slotRef{src}
}

// craftCreative puts an item from the creative inventory in the created
// output, for creative players only; the next actions take it from there.
func (p *Player) craftCreative(a *protocol.CraftCreativeStackRequestAction) (uint8, []slotRef) {
	if !p.creative() {
		return protocol.ItemStackResponseStatusInvalidCraftRequest, nil
	}
	for _, it := range p.s.reg.Creative.Packet().Items {
		if it.CreativeItemNetworkID != a.CreativeItemNetworkID {
			continue
		}
		s := item.FromNetwork(p.s.reg, it.Item)
		if s.Empty() {
			break
		}
		s.Count = s.MaxStack(p.s.reg)
		s.NetID = p.s.stackIDs.Add(1)
		p.requests.work.ui[createdOutputSlot] = s
		return protocol.ItemStackResponseStatusOK, nil
	}
	return protocol.ItemStackResponseStatusInvalidCraftResult, nil
}

// mineBlockAction is the held tool's mine block action, sent in the player's input as it
// breaks a block. The server wears the tool itself when the block breaks, so the client's
// predicted durability changes nothing: the action only checks the client names the stack
// the server holds in that hotbar slot, and the response gives the slot as the server has it.
func (p *Player) mineBlockAction(a *protocol.MineBlockStackRequestAction) (uint8, []slotRef) {
	if a.HotbarSlot < 0 || a.HotbarSlot >= hotbarSize {
		return protocol.ItemStackResponseStatusError, nil
	}
	r, ok := p.validate(protocol.StackRequestSlotInfo{
		Container:      protocol.FullContainerName{ContainerID: containerHotbar},
		Slot:           byte(a.HotbarSlot),
		StackNetworkID: a.StackNetworkID,
	}, false)
	if !ok {
		return protocol.ItemStackResponseStatusError, nil
	}
	return protocol.ItemStackResponseStatusOK, []slotRef{r}
}

// sameSlot reports whether two slots are one, also through the hotbar and
// inventory views of the combined container.
func sameSlot(a, b slotRef) bool { return a.stack == b.stack }

// oneItemSlot reports whether a slot kind holds one item, however many of it stack elsewhere:
// armour, the item to enchant and a beacon's payment. As in BDS, nothing is added to a full one.
func oneItemSlot(kind byte) bool {
	switch kind {
	case containerArmor, protocol.ContainerEnchantingInput, protocol.ContainerBeaconPayment:
		return true
	}
	return false
}
