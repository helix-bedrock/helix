package player

import (
	"fmt"
	"slices"
	"strings"

	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/nbtkey"
)

// The container IDs a stack request names a player's slots by.
const (
	containerArmor         = protocol.ContainerArmor
	containerCombined      = protocol.ContainerCombinedHotBarAndInventory
	containerHotbar        = protocol.ContainerHotBar
	containerInventory     = protocol.ContainerInventory
	containerOffhand       = protocol.ContainerOffhand
	containerCursor        = protocol.ContainerCursor
	containerCreatedOutput = protocol.ContainerCreatedOutput
	containerLevelEntity   = protocol.ContainerLevelEntity
)

// Item locks, as BDS keeps them in an item's "minecraft:item_lock" tag: locked in its slot,
// or kept in the player's inventory.
const (
	itemLockInSlot      = 1
	itemLockInInventory = 2
)

// assignmentsKept is how many past requests' slots a request may name by
// request ID (the client does so for requests not yet answered).
const assignmentsKept = 32

// offhandSlot is the number a request names the offhand's one slot by.
const offhandSlot = 1

// slotRef is a slot a request names, resolved to the server's slot.
type slotRef struct {
	container byte
	slot      byte
	stack     *ItemStack
	// kind tells the slot's rules apart. It comes from what the slot is, not from the
	// container the client named: every plain slot of an open container is a
	// containerLevelEntity one, whichever of its names was used.
	kind byte
	// dynamic is a storage item's slot's dynamic container ID plus one, 0 for others.
	dynamic int32
}

// requestState is a player's stack request state: the copy a request
// works on, and the network IDs earlier requests left in each slot.
type requestState struct {
	work        playerItems
	assignments [assignmentsKept]struct {
		id    int32
		slots map[[2]byte]int32
	}
	next int
	// legacy are the slots' names from legacy transactions.
	legacy legacySlots
	// current is the running request's ID.
	current int32
	// drops are what the running request dropped, spawned only if all of it
	// passes.
	drops []pendingDrop
	// chest is the running request's copy of the open chest's items.
	chest []ItemStack
	// craft is what the running request's craft still has to do.
	craft craftState
	// filter is the running request's strings, such as an anvil's new name.
	filter []string
	// refresh means a listener changed what a request did, so the player must be
	// sent its items after the response.
	refresh bool
	// storage are the running request's copies of storage items' slots.
	storage []storageWork
	// viewed are the slots passed requests changed in inventories with a view, sent
	// again after the response: the client keeps what it moved as it saw it.
	viewed []viewedSlot
	// beacon is the running request's beacon payment.
	beacon beaconPayment
}

// viewedSlot is a slot of an inventory with a view.
type viewedSlot struct {
	inv  *Inventory
	slot int
}

// pendingDrop is an item a request took out to drop.
type pendingDrop struct {
	stack    ItemStack
	randomly bool
	// from is the slot it was in, for a drop that is refused.
	from slotRef
}

// handleItemStackRequest answers the client's inventory requests as BDS's
// server-authoritative inventory does: each request is checked action by
// action against the server's items on a copy, and only a request that
// passes as a whole changes them. The response tells the client what its
// slots hold now; a refused request changes nothing and the client puts
// its items back.
func handleItemStackRequest(p *Player, pk *packet.ItemStackRequest) {
	resp := &packet.ItemStackResponse{Responses: make([]protocol.ItemStackResponse, 0, len(pk.Requests))}
	for _, req := range pk.Requests {
		r := p.stackRequest(req)
		if r.Status != protocol.ItemStackResponseStatusOK {
			p.s.log.Debug("item stack request refused", "name", p.name, "status", r.Status, "request", describeStackRequest(req), "server", p.describeServerSlots(req))
			// Helix's own rule, beyond BDS: a refused request resends every slot as the
			// server has it. A client that missed a change names its stacks by old IDs and
			// would have every move of them refused until something resent the slot; now
			// the next try works. Nothing the client sent is kept, so nothing can be duped.
			p.requests.refresh = true
		}
		resp.Responses = append(resp.Responses, r)
	}
	p.send(resp)
	p.syncStorage()
	st := &p.requests
	if st.refresh {
		st.refresh = false
		p.refreshItems()
	} else {
		for _, v := range st.viewed {
			v.inv.sendSlot(p, v.slot, false)
		}
	}
	st.viewed = st.viewed[:0]
	p.flush()
}

// stackRequest runs one request: its actions on a copy of the player's items, the checks
// on the result, then, if all pass, the copy becomes the player's items.
func (p *Player) stackRequest(req protocol.ItemStackRequest) protocol.ItemStackResponse {
	p.startRequest(req)
	touched, status := p.runActions(req.Actions)
	if status == protocol.ItemStackResponseStatusOK {
		status = p.checkRequest()
	}
	if status != protocol.ItemStackResponseStatusOK {
		return protocol.ItemStackResponse{Status: status, RequestID: req.RequestID}
	}
	p.commitRequest()
	return p.stackResponse(req.RequestID, touched)
}

// startRequest readies the request state for req: a fresh copy of the player's items and
// nothing dropped, crafted or stored yet.
func (p *Player) startRequest(req protocol.ItemStackRequest) {
	st := &p.requests
	st.work = p.inventory
	st.work.open = p.loadChestWork()
	st.current = req.RequestID
	st.drops = st.drops[:0]
	st.craft = craftState{}
	st.filter = req.FilterStrings
	st.storage = st.storage[:0]
	st.beacon = beaconPayment{}
}

// runActions checks and applies each action on the copy in order and returns the slots
// they touched, stopping at the first that fails.
func (p *Player) runActions(actions []protocol.StackRequestAction) ([]slotRef, uint8) {
	var touched []slotRef
	for _, a := range actions {
		if status := p.preCraftAction(a); status != protocol.ItemStackResponseStatusOK {
			return nil, status
		}
		status, refs := p.stackAction(a)
		if status != protocol.ItemStackResponseStatusOK {
			return nil, status
		}
		touched = append(touched, refs...)
	}
	return touched, protocol.ItemStackResponseStatusOK
}

// checkRequest runs the checks on the whole request once its actions are applied: the
// craft is finished, storage items and shulker boxes hold only what they may, and the
// container listeners agree. Listeners work on the copy, so refusing here changes
// nothing.
func (p *Player) checkRequest() uint8 {
	if status := p.finishCraft(); status != protocol.ItemStackResponseStatusOK {
		return status
	}
	if !p.beaconPaid() {
		return protocol.ItemStackResponseStatusError
	}
	if !p.commitStorage() || p.shulkerInShulker() || p.shulkerTooFull() || !p.fireChestItems() || !p.horseSlotsTake() {
		return protocol.ItemStackResponseStatusCannotPlaceItem
	}
	return protocol.ItemStackResponseStatusOK
}

// commitRequest makes the request's copy the player's items and runs what follows: drops,
// the craft's level and seed changes, enchanting options and equipment.
func (p *Player) commitRequest() {
	st := &p.requests
	// The created output only holds an item for the request that made it.
	st.work.ui[createdOutputSlot] = ItemStack{}
	worn := p.inventory.armor
	p.inventory = st.work
	for slot, was := range worn {
		p.playEquipSound(slot, was)
	}
	p.commitChestWork()
	p.spawnDrops()
	p.afterCraft(st.craft.after)
	p.refreshEnchantOptions()
	p.commitBeacon()
	p.sendEquipment()
}

// stackResponse is the accepted request's response: the final stack of every slot it
// touched, by container. It also keeps the network IDs it gave, for later requests
// naming them.
func (p *Player) stackResponse(id int32, touched []slotRef) protocol.ItemStackResponse {
	st := &p.requests
	resp := protocol.ItemStackResponse{Status: protocol.ItemStackResponseStatusOK, RequestID: id}
	slots := map[[2]byte]int32{}
	listed := map[[3]int32]bool{}
	for _, r := range touched {
		if r.container == containerCreatedOutput {
			continue
		}
		key := [3]int32{int32(r.container), int32(r.slot), r.dynamic}
		if listed[key] {
			continue
		}
		listed[key] = true
		s := p.slotStack(r)
		slots[[2]byte{r.container, r.slot}] = s.netID
		// A book that came from a window the client got without pages is sent again whole
		// once it is in the player's own slots, so it can be read.
		if inv, slot := p.inventoryOf(r); inv.viewed() || inv != nil && inv.kind.own() && hasPages(s.Tag) {
			st.viewed = append(st.viewed, viewedSlot{inv: inv, slot: slot})
		}
		addSlotInfo(&resp, r, s)
	}
	a := &st.assignments[st.next%assignmentsKept]
	a.id, a.slots = id, slots
	st.next++
	return resp
}

// addSlotInfo adds the final stack s of slot r to the response, under its container.
func addSlotInfo(resp *protocol.ItemStackResponse, r slotRef, s ItemStack) {
	info := protocol.StackResponseSlotInfo{Slot: r.slot, HotbarSlot: r.slot, Count: s.Count, StackNetworkID: s.netID, CustomName: customName(s)}
	name := protocol.FullContainerName{ContainerID: r.container}
	if r.dynamic != 0 {
		name.DynamicContainerID = protocol.Option(uint32(r.dynamic - 1)) //nolint:gosec // IDs are small
	}
	i := containerIndex(resp.ContainerInfo, name)
	if i < 0 {
		resp.ContainerInfo = append(resp.ContainerInfo, protocol.StackResponseContainerInfo{Container: name})
		i = len(resp.ContainerInfo) - 1
	}
	resp.ContainerInfo[i].SlotInfo = append(resp.ContainerInfo[i].SlotInfo, info)
}

// describeStackRequest is a request's actions as text, for the debug log.
func describeStackRequest(req protocol.ItemStackRequest) string {
	out := fmt.Sprintf("id=%d", req.RequestID)
	for _, a := range req.Actions {
		out += fmt.Sprintf(" %T%+v", a, a)
	}
	return out
}

func containerIndex(l []protocol.StackResponseContainerInfo, name protocol.FullContainerName) int {
	want, _ := name.DynamicContainerID.Value()
	for i, c := range l {
		got, _ := c.Container.DynamicContainerID.Value()
		if c.Container.ContainerID == name.ContainerID && got == want {
			return i
		}
	}
	return -1
}

// customName is the name an anvil gave the item, which the response
// carries.
func customName(s ItemStack) string {
	display, _ := s.Tag[nbtkey.Display].(map[string]any)
	name, _ := display[nbtkey.Name].(string)
	return name
}

// inventoryOf returns the inventory and slot a request's slot is in.
func (p *Player) inventoryOf(r slotRef) (*Inventory, int) {
	invs := p.inventories()
	switch r.kind {
	case protocol.ContainerDynamic:
		return nil, int(r.slot)
	case containerCombined:
		return invs.main, int(r.slot)
	case containerArmor:
		return invs.armour, int(r.slot)
	case containerOffhand:
		return invs.offhand, 0
	case protocol.ContainerHorseEquip:
		k, _ := p.horseSlot(r.kind, r.slot)
		return p.window.inv, k
	case containerLevelEntity, protocol.ContainerCrafterLevelEntity, protocol.ContainerShulkerBox,
		protocol.ContainerFurnaceIngredient, protocol.ContainerBlastFurnaceIngredient, protocol.ContainerSmokerIngredient,
		protocol.ContainerFurnaceFuel, protocol.ContainerFurnaceResult, protocol.ContainerBarrel,
		protocol.ContainerBrewingStandInput, protocol.ContainerBrewingStandResult, protocol.ContainerBrewingStandFuel:
		if p.window.inv != nil {
			return p.window.inv, int(r.slot)
		}
	}
	return invs.ui, int(r.slot)
}

// slotStack returns the final stack of a touched slot.
func (p *Player) slotStack(r slotRef) ItemStack {
	if r.dynamic != 0 {
		return p.storageStack(r)
	}
	ref, ok := p.slot(&p.inventory, r.container, r.slot)
	if !ok {
		return ItemStack{}
	}
	return *ref.stack
}

// stackAction checks and applies one action on the request's copy.
func (p *Player) stackAction(a protocol.StackRequestAction) (uint8, []slotRef) {
	switch a := a.(type) {
	case *protocol.TakeStackRequestAction:
		return p.transfer(a.Count, a.Source, a.Destination)
	case *protocol.PlaceStackRequestAction:
		return p.transfer(a.Count, a.Source, a.Destination)
	case *protocol.SwapStackRequestAction:
		return p.swap(a.Source, a.Destination)
	case *protocol.DestroyStackRequestAction:
		return p.destroy(a.Count, a.Source)
	case *protocol.DropStackRequestAction:
		return p.dropAction(a)
	case *protocol.CraftRecipeStackRequestAction:
		return p.craftRecipe(a)
	case *protocol.AutoCraftRecipeStackRequestAction:
		return p.craftAuto(a)
	case *protocol.ConsumeStackRequestAction:
		if status, refs, ok := p.consumeBeaconPayment(a); ok {
			return status, refs
		}
		return p.consumeAction(a)
	case *protocol.BeaconPaymentStackRequestAction:
		return p.payBeacon(a)
	case *protocol.CreateStackRequestAction:
		return p.createAction(a)
	case *protocol.CraftCreativeStackRequestAction:
		return p.craftCreative(a)
	case *protocol.CraftRecipeOptionalStackRequestAction:
		if p.window.kind == ContainerCartography {
			return p.craftCartographyName(a)
		}
		return p.craftAnvil(a)
	case *protocol.CraftGrindstoneRecipeStackRequestAction:
		return p.craftGrindstone(a)
	case *protocol.CraftLoomRecipeStackRequestAction:
		return p.craftLoom(a)
	case *protocol.MineBlockStackRequestAction:
		return p.mineBlockAction(a)
	case *protocol.CraftResultsDeprecatedStackRequestAction:
		// The client follows every craft (creative ones too) with the
		// items it expects; the server made the result itself, so the
		// list changes nothing. Without accepting it no creative item
		// could be taken.
		return protocol.ItemStackResponseStatusOK, nil
	}
	// The other screens come later.
	return protocol.ItemStackResponseStatusError, nil
}

// slot resolves a container and slot of the player's to the stack in inv.
// The hotbar, the inventory and both together are views of one container,
// as in BDS. The offhand's one slot is number 1, as BDS counts it.
func (p *Player) slot(inv *playerItems, container, slot byte) (slotRef, bool) {
	r := slotRef{container: container, slot: slot, kind: container}
	switch container {
	case containerHotbar:
		if slot >= hotbarSize {
			return r, false
		}
		r.stack, r.kind = &inv.main[slot], containerCombined
	case containerInventory:
		if slot < hotbarSize || slot >= inventorySize {
			return r, false
		}
		r.stack, r.kind = &inv.main[slot], containerCombined
	case containerCombined:
		if slot >= inventorySize {
			return r, false
		}
		r.stack = &inv.main[slot]
	case containerArmor:
		if slot >= armorSize {
			return r, false
		}
		r.stack = &inv.armor[slot]
	case containerOffhand:
		if slot != offhandSlot {
			return r, false
		}
		r.stack = &inv.offhand[0]
	case containerCursor:
		if slot != cursorSlot {
			return r, false
		}
		r.stack = &inv.ui[cursorSlot]
	case containerCreatedOutput:
		if slot != createdOutputSlot {
			return r, false
		}
		r.stack = &inv.ui[createdOutputSlot]
	case protocol.ContainerCraftingInput:
		start, size, _, ok := gridOf(p.window.uiKind())
		if !ok || int(slot) < start || int(slot) >= start+size {
			return r, false
		}
		r.stack = &inv.ui[slot]
	case protocol.ContainerSmithingTableTemplate, protocol.ContainerSmithingTableInput, protocol.ContainerSmithingTableMaterial:
		_, at := smithSlot(container)
		if p.window.uiKind() != ContainerSmithingTable || int(slot) != at {
			return r, false
		}
		r.stack = &inv.ui[slot]
	case protocol.ContainerEnchantingInput, protocol.ContainerEnchantingMaterial, protocol.ContainerAnvilInput, protocol.ContainerAnvilMaterial,
		protocol.ContainerGrindstoneInput, protocol.ContainerGrindstoneAdditional,
		protocol.ContainerLoomInput, protocol.ContainerLoomDye, protocol.ContainerLoomMaterial,
		protocol.ContainerStonecutterInput, protocol.ContainerCartographyInput, protocol.ContainerCartographyAdditional,
		protocol.ContainerTradeTwoIngredientOne, protocol.ContainerTradeTwoIngredientTwo, protocol.ContainerBeaconPayment:
		if !p.window.holds(container, slot) {
			return r, false
		}
		r.stack = &inv.ui[slot]
	case protocol.ContainerHorseEquip:
		k, ok := p.horseSlot(container, slot)
		if !ok || k >= len(inv.open) {
			return r, false
		}
		r.stack = &inv.open[k]
	case containerLevelEntity, protocol.ContainerCrafterLevelEntity, protocol.ContainerShulkerBox:
		if p.window.typedSlots() {
			// A furnace's or brewing stand's slots are named only by their own container IDs,
			// whose item rules (no item into a result, fuel only as fuel) mayPlace applies.
			return r, false
		}
		r.kind = containerLevelEntity
		if k, ok := p.horseSlot(container, slot); ok {
			if k >= len(inv.open) {
				return r, false
			}
			r.stack = &inv.open[k]
			break
		}
		if int(slot) >= len(inv.open) {
			return r, false
		}
		r.stack = &inv.open[slot]
	case protocol.ContainerBarrel:
		// A barrel's slots, named only while a barrel is the open window.
		if p.window.kind != ContainerBarrel || int(slot) >= len(inv.open) {
			return r, false
		}
		r.stack, r.kind = &inv.open[slot], containerLevelEntity
	case protocol.ContainerFurnaceIngredient, protocol.ContainerBlastFurnaceIngredient, protocol.ContainerSmokerIngredient,
		protocol.ContainerFurnaceFuel, protocol.ContainerFurnaceResult:
		if !p.furnaceSlot(container, slot) || int(slot) >= len(inv.open) {
			return r, false
		}
		r.stack = &inv.open[slot]
	case protocol.ContainerBrewingStandInput, protocol.ContainerBrewingStandResult, protocol.ContainerBrewingStandFuel:
		if !p.brewingSlot(container, slot) || int(slot) >= len(inv.open) {
			return r, false
		}
		r.stack = &inv.open[slot]
	default:
		return r, false
	}
	return r, true
}

// validate resolves a slot the client named and checks, as BDS does, that
// the stack it names by network ID is the one the server has there; a
// negative ID names the stack an earlier request left in the slot. The
// created output holds the item this request made, whatever ID the
// client gives it.
func (p *Player) validate(info protocol.StackRequestSlotInfo, needItem bool) (slotRef, bool) {
	var r slotRef
	var ok bool
	if info.Container.ContainerID == protocol.ContainerDynamic {
		r, ok = p.storageSlot(info)
	} else {
		r, ok = p.slot(&p.requests.work, info.Container.ContainerID, info.Slot)
	}
	if !ok {
		return r, false
	}
	if needItem && r.stack.Empty() {
		return r, false
	}
	if r.container == containerCreatedOutput {
		return r, true
	}
	want := info.StackNetworkID
	if !needItem && p.emptiedByCraft(r, want) {
		return r, true
	}
	if want < 0 && want == p.requests.current {
		// The running request names a slot by its own ID: the stack it left there with
		// an earlier action, as the client does when it fills a storage item and then
		// orders its slots in one request.
		return r, true
	}
	if want < 0 {
		var found bool
		if isLegacyRequest(want) {
			want, found = p.requests.legacy.resolve(want, r.kind, r.slot)
		} else {
			want, found = p.requests.assigned(want, info.Container.ContainerID, info.Slot)
		}
		if !found {
			return r, false
		}
	}
	return r, r.stack.netID == want
}

// emptiedByCraft reports whether r is a slot this request's craft emptied, named as the
// client still sees it: a table's result goes back in the slot the item was consumed
// from, and the client names that slot by the stack it held or by this request. The slot
// is empty and the server made what goes in, so the name decides nothing.
func (p *Player) emptiedByCraft(r slotRef, want int32) bool {
	if !p.requests.craft.active || !r.stack.Empty() {
		return false
	}
	if want == p.requests.current {
		return true
	}
	if r.dynamic != 0 {
		return false
	}
	before, ok := p.slot(&p.inventory, r.container, r.slot)
	return ok && !before.stack.Empty() && before.stack.netID == want
}

// assigned returns the network ID request id left in a slot.
func (st *requestState) assigned(id int32, container, slot byte) (int32, bool) {
	for _, a := range st.assignments {
		if a.id == id && a.slots != nil {
			netID, ok := a.slots[[2]byte{container, slot}]
			return netID, ok
		}
	}
	return 0, false
}

// sameSlot reports whether two slots are one, also through the hotbar and
// inventory views of the combined container.
func sameSlot(a, b slotRef) bool { return a.stack == b.stack }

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
	max := moved.maxStack(p.s.reg)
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
		moved.netID = p.s.stackIDs.Add(1)
		*dst.stack = moved
	case !oneItemSlot(dst.kind) && dst.stack.stacksWith(moved) && int(dst.stack.Count)+int(count) <= int(max):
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
		s := itemFromNetwork(p.s.reg, it.Item)
		if s.Empty() {
			break
		}
		s.Count = s.maxStack(p.s.reg)
		s.netID = p.s.stackIDs.Add(1)
		p.requests.work.ui[createdOutputSlot] = s
		return protocol.ItemStackResponseStatusOK, nil
	}
	return protocol.ItemStackResponseStatusInvalidCraftResult, nil
}

// creative reports whether the player is in creative, its own or the
// world's.
func (p *Player) creative() bool {
	mode := p.gameMode
	if mode == GameModeDefault {
		mode = p.s.level.GameMode
	}
	return mode == GameModeCreative
}

// spectating reports whether the player is in spectator mode.
func (p *Player) spectating() bool {
	mode := p.gameMode
	if mode == GameModeDefault {
		mode = p.s.level.GameMode
	}
	return mode == GameModeSpectator
}

// mayRemove applies BDS's rules for taking an item out of a slot: an item
// locked in its slot stays, and armour with the curse of binding stays on
// a player not in creative.
func (p *Player) mayRemove(r slotRef, s ItemStack) bool {
	if !s.Empty() && !p.mayTake(r.kind) {
		return false
	}
	if lock, _ := s.Tag[nbtkey.ItemLock].(uint8); lock == itemLockInSlot {
		return false
	}
	return r.kind != containerArmor || p.creative() || !p.s.game.itemHas(s, func(e *Enchantment) bool { return e.StaysWorn })
}

// mayPlace applies BDS's rules for putting an item in a slot: armour takes
// one wearable item in its own slot, the offhand only the items it
// accepts.
func (p *Player) mayPlace(r slotRef, s ItemStack) bool {
	if s.Empty() {
		return true
	}
	if lock, _ := s.Tag[nbtkey.ItemLock].(uint8); lock == itemLockInSlot {
		return false
	}
	// A locked item stays with the player: BDS 1.26.60's validation of every other container
	// (chests, barrels, boxes, crafting, furnaces...) refuses it.
	if itemLocked(s) && !playerOwnSlot(r.kind) {
		return false
	}
	t, _ := p.s.reg.Items.ByName(s.Name)
	switch r.kind {
	case containerArmor:
		return s.Count == 1 && t.Wearable && t.ArmorSlot == r.slot
	case containerOffhand:
		return t.Offhand
	case protocol.ContainerSmithingTableTemplate, protocol.ContainerSmithingTableInput, protocol.ContainerSmithingTableMaterial:
		slot, _ := smithSlot(r.kind)
		return p.s.Recipes().SmithingAllows(slot, p.craftItem(s))
	case protocol.ContainerFurnaceResult:
		return false
	case containerLevelEntity:
		// BDS's crafter validation: nothing goes into a slot turned off.
		return !p.crafterSlotOff(r.slot)
	case protocol.ContainerDynamic:
		return p.storageAccepts(r, s)
	case protocol.ContainerFurnaceFuel:
		return p.furnaceFuelAllowed(s)
	case protocol.ContainerFurnaceIngredient, protocol.ContainerBlastFurnaceIngredient, protocol.ContainerSmokerIngredient:
		return p.furnaceInputAllowed(s)
	case protocol.ContainerBrewingStandInput, protocol.ContainerBrewingStandResult, protocol.ContainerBrewingStandFuel:
		return p.brewingAllows(r.kind, s)
	case protocol.ContainerEnchantingInput:
		return s.Count == 1
	case protocol.ContainerBeaconPayment:
		// BeaconPaymentContainerValidation: one item, and only an iron
		// ingot, gold ingot, diamond, emerald or netherite ingot (isPaymentItem).
		return s.Count == 1 && slices.Contains(beaconPayments, s.Name)
	case protocol.ContainerEnchantingMaterial:
		material := p.s.game.rules().material
		return material == "" || s.Name == material
	case protocol.ContainerGrindstoneInput, protocol.ContainerGrindstoneAdditional:
		// Only what a grindstone can work on: an enchanted item or one with durability.
		return s.Tag[nbtkey.Ench] != nil || p.damageable(s)
	case protocol.ContainerLoomInput:
		return defaultBanner(s)
	case protocol.ContainerLoomDye:
		_, ok := p.s.banners().Dyes[s.Name]
		return ok
	case protocol.ContainerLoomMaterial:
		_, ok := p.s.banners().PatternItems[s.Name]
		return ok
	case protocol.ContainerCartographyInput, protocol.ContainerCartographyAdditional:
		return cartographyTakes(s.Name)
	}
	return true
}

// oneItemSlot reports whether a slot kind holds one item, however many of it stack elsewhere:
// armour, the item to enchant and a beacon's payment. As in BDS, nothing is added to a full one.
func oneItemSlot(kind byte) bool {
	switch kind {
	case containerArmor, protocol.ContainerEnchantingInput, protocol.ContainerBeaconPayment:
		return true
	}
	return false
}

// playerOwnSlot reports whether a slot kind is one of the player's own: the inventory, armour,
// offhand and cursor.
func playerOwnSlot(kind byte) bool {
	switch kind {
	case containerCombined, containerArmor, containerOffhand, containerCursor:
		return true
	}
	return false
}

// hasEnchant reports whether the item has an enchantment, read from the
// "ench" list BDS saves.
func hasEnchant(s ItemStack, id int16) bool {
	for _, e := range compounds(s.Tag[nbtkey.Ench]) {
		if v, _ := e[nbtkey.ID].(int16); v == id {
			return true
		}
	}
	return false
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

// requestSlots is every slot a request's moving actions name, as the client sent them.
func requestSlots(req protocol.ItemStackRequest) []protocol.StackRequestSlotInfo {
	var out []protocol.StackRequestSlotInfo
	for _, a := range req.Actions {
		switch a := a.(type) {
		case *protocol.TakeStackRequestAction:
			out = append(out, a.Source, a.Destination)
		case *protocol.PlaceStackRequestAction:
			out = append(out, a.Source, a.Destination)
		case *protocol.SwapStackRequestAction:
			out = append(out, a.Source, a.Destination)
		case *protocol.DropStackRequestAction:
			out = append(out, a.Source)
		case *protocol.DestroyStackRequestAction:
			out = append(out, a.Source)
		case *protocol.ConsumeStackRequestAction:
			out = append(out, a.Source)
		}
	}
	return out
}

// describeServerSlots is what the server holds in each slot a refused request names,
// next to the network ID the client gave, for the debug log: a refusal from a client
// and server that disagree on a slot shows which slot and since when.
func (p *Player) describeServerSlots(req protocol.ItemStackRequest) string {
	var b strings.Builder
	for _, info := range requestSlots(req) {
		fmt.Fprintf(&b, " [container=%d slot=%d client=%d", info.Container.ContainerID, info.Slot, info.StackNetworkID)
		if info.Container.ContainerID == protocol.ContainerDynamic {
			b.WriteString(" server=storage]")
			continue
		}
		ref, ok := p.slot(&p.inventory, info.Container.ContainerID, info.Slot)
		if !ok {
			b.WriteString(" server=no such slot]")
			continue
		}
		s := *ref.stack
		fmt.Fprintf(&b, " server=%s x%d id=%d]", s.Name, s.Count, s.netID)
	}
	return b.String()
}
